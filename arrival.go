package main

import (
	"context"
	"math"
	"slices"
	"strings"
	"time"

	fr "github.com/JeanExtreme002/FlightRadarAPI/go/flightradarapi"
)

const recoveryLimit = 30 * time.Minute

// Only measured positions enter this cache. Arrival estimates are display-only.
type approach struct {
	last       Plane
	airport    *station
	final      bool
	descending bool
	strong     bool
}

func classifyApproach(prev, p Plane) approach {
	a := approach{last: p}
	if p.Alt == nil || p.Ground != nil && *p.Ground {
		return a
	}
	if prev.Hex == p.Hex && prev.Alt != nil && p.At.After(prev.At) && p.At.Sub(prev.At) <= 5*time.Minute {
		if *p.Alt > *prev.Alt+75 {
			return a // climb or go-around
		}
		a.descending = *prev.Alt > *p.Alt+25
	}
	if p.Speed == nil || p.Track == nil || *p.Speed < 60 || *p.Speed > 320 || *p.Alt > 26000 {
		return a
	}
	// Approximate distance and heading over the last 40 NM. Prefer airports
	// ahead of the aircraft; a callsign alone cannot establish a destination.
	const rad = math.Pi / 180
	best := math.Inf(1)
	for code, airport := range stations() {
		if airport.IATA != "" && code != airport.IATA || math.Abs(airport.Lat-p.Lat) > 0.68 {
			continue
		}
		height := *p.Alt - airport.Elevation
		if height < -200 || height > 10000 {
			continue
		}
		x := math.Remainder(airport.Lon-p.Lon, 360) * math.Cos(p.Lat*rad) * 60
		y := (airport.Lat - p.Lat) * 60
		nm := math.Hypot(x, y)
		angle := math.Abs(math.Remainder(math.Atan2(x, y)/rad-*p.Track, 360))
		if nm > 40 || angle > 40 && nm > 2 || nm+angle/4 >= best {
			continue
		}
		best = nm + angle/4
		a.airport = airport
		a.final = nm <= 15 && height <= 3000 && *p.Speed <= 220
		closing := prev.Hex == p.Hex && prev.Speed != nil && p.At.After(prev.At) && p.At.Sub(prev.At) <= 3*time.Minute &&
			*prev.Speed >= *p.Speed+5 && !insideArea(Area{Lat: airport.Lat, Lon: airport.Lon, Radius: int(math.Ceil(nm))}, prev)
		a.strong = a.final && height <= 2000 && *p.Speed <= 180 && angle <= 20 && (a.descending || closing || nm <= 4)
	}
	return a
}

func (a approach) status(now time.Time, enabled bool) string {
	age := now.Sub(a.last.At)
	if !a.final || age < time.Minute {
		return ""
	}
	if a.strong && age >= 24*time.Hour {
		return "Waiting for next flight"
	}
	if a.strong && age >= time.Hour {
		return "Likely parked"
	}
	if a.strong && age >= 10*time.Minute {
		return "Likely landed"
	}
	if enabled && age < recoveryLimit {
		return "Checking for landing"
	}
	return ""
}

// Called with s.mu held, or before the collector starts.
func (s *server) observeFlight(p Plane) {
	for _, key := range []string{p.Flight, aircraftKey(p.Hex)} {
		s.observeTarget(key, p)
	}
}

func (s *server) observeTarget(key string, p Plane) {
	at, ok := s.seen[key]
	if !ok || !p.At.After(at) {
		return
	}
	if s.fallback.tracks == nil {
		s.fallback.tracks = make(map[string]approach)
	}
	prev := s.fallback.tracks[key].last
	if prev.Hex == p.Hex && p.Reg == "" && p.At.Sub(prev.At) < recoveryLimit {
		p.Reg = prev.Reg
	}
	s.fallback.tracks[key] = classifyApproach(prev, p)
	if s.fallback.missingReg[key] && sdkRegistration.MatchString(strings.ToUpper(strings.TrimSpace(p.Reg))) {
		delete(s.fallback.missingReg, key)
	}
	s.seen[key] = p.At
}

func (s *server) restorePosition(p Plane) {
	if p.At.IsZero() || p.At.After(time.Now()) {
		return
	}
	// Replace the startup timestamp only for flights with retained positions.
	for _, key := range []string{p.Flight, aircraftKey(p.Hex)} {
		if _, tracked := s.seen[key]; tracked && s.fallback.tracks[key].last.At.IsZero() {
			s.seen[key] = time.Time{}
		}
	}
	s.observeFlight(p)
}

func (s *server) restoreApproaches(ctx context.Context) error {
	rows, err := s.db.Query(ctx, `SELECT p.aircraft FROM unnest($1::text[]) AS f(flight)
	 CROSS JOIN LATERAL (SELECT aircraft, observed FROM positions WHERE (aircraft->>'Flight'=f.flight OR hex=lower(substring(f.flight from '^@(.+)$')))
	 AND observed>now()-(SELECT positions FROM retention)*interval '24 hours' ORDER BY observed DESC LIMIT 2) p ORDER BY p.observed`, s.config.activeFlights())
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var p Plane
		if err := rows.Scan(&p); err != nil {
			return err
		}
		s.restorePosition(p)
	}
	return rows.Err()
}

func (a approach) confirmedGround() bool {
	return a.last.Ground != nil && *a.last.Ground
}

func (a approach) timing(now time.Time, p sdkPolling) (time.Duration, time.Duration) {
	delay, retry := time.Duration(p.Delay)*time.Second, time.Duration(p.Interval)*time.Second
	age := now.Sub(a.last.At)
	if p.Fixed {
		return delay, retry
	}
	stationary := a.last.Ground != nil && *a.last.Ground && a.last.Speed != nil && *a.last.Speed >= 0 && *a.last.Speed < 1
	if age >= recoveryLimit || stationary {
		if a.final && a.strong || stationary {
			switch {
			case age >= 24*time.Hour:
				retry = max(retry, time.Hour)
			case age >= time.Hour:
				retry = max(retry, 30*time.Minute)
			case age >= recoveryLimit:
				retry = max(retry, 10*time.Minute)
			case age >= 5*time.Minute:
				retry = max(retry, 5*time.Minute)
			}
		}
		return delay, retry
	}
	switch {
	case a.final:
		delay = min(delay, 15*time.Second)
		switch {
		case age < 2*time.Minute:
			retry = min(retry, 15*time.Second)
		case age < 5*time.Minute:
			retry = min(retry, 30*time.Second)
		case age < 10*time.Minute:
			retry = time.Minute
		default:
			retry = 5 * time.Minute
		}
	case age >= 5*time.Minute:
		// A stale descent or taxi report should not keep fast polling alive.
	case a.last.Ground != nil && *a.last.Ground && a.last.Speed != nil && *a.last.Speed >= 1:
		delay, retry = min(delay, 30*time.Second), min(retry, 30*time.Second)
	case a.airport != nil:
		delay, retry = min(delay, 30*time.Second), min(retry, 20*time.Second)
	case a.descending && a.last.Alt != nil && *a.last.Alt <= 20000:
		delay, retry = min(delay, time.Minute), min(retry, 30*time.Second)
	}
	return delay, retry
}

func (s *server) recoveryTarget(flight string, last time.Time) approach {
	s.mu.RLock()
	defer s.mu.RUnlock()
	a := s.fallback.tracks[flight]
	p := s.polling.sdkSettings()
	if p.Fixed || !a.final || !a.last.At.Equal(last) || time.Since(last) >= recoveryLimit {
		return approach{}
	}
	return a
}

func (a approach) match(p Plane) (Plane, bool) {
	last := a.last
	if !a.final || !hexPattern.MatchString(last.Hex) || p.Hex != last.Hex || !p.At.After(last.At) || p.At.Sub(last.At) > recoveryLimit {
		return Plane{}, false
	}
	if last.Reg != "" && p.Reg != "" && !strings.EqualFold(p.Reg, last.Reg) || p.Flight != "" && p.Flight != last.Flight {
		return Plane{}, false
	}
	area := Area{Lat: a.airport.Lat, Lon: a.airport.Lon, Radius: 16}
	if p.Flight == "" {
		if p.Ground == nil || !*p.Ground {
			return Plane{}, false
		}
		area.Radius = 5
		p.Flight = last.Flight
	}
	return p, insideArea(area, p)
}

// Keep callsign coverage for go-arounds outside the temporary airport area. Keep only
// the target aircraft and results covered by the original polling request.
func (s *server) collectTracking(ctx context.Context, c Config, rule sourcePolicy, fetch func(context.Context, Config) ([]Plane, error)) ([]Plane, error) {
	s.mu.RLock()
	now := time.Now()
	targets := make(map[string]approach)
	if !s.polling.sdkSettings().Fixed {
		for flight, a := range s.fallback.tracks {
			if a.final && now.Sub(a.last.At) < recoveryLimit && hexPattern.MatchString(a.last.Hex) {
				targets[flight] = a
			}
		}
	}
	s.mu.RUnlock()
	if len(targets) == 0 {
		return fetch(ctx, c)
	}
	q := c
	q.Areas = slices.Clone(c.Areas)
	allowScan := rule.PaidBackup || rule.provider != exchangeName && rule.provider != fr24Name
	for _, f := range c.Flights {
		if a, ok := targets[f]; ok && allowScan && now.Sub(a.last.At) >= 15*time.Second {
			q.Areas = append(q.Areas, Area{Lat: a.airport.Lat, Lon: a.airport.Lon, Radius: 16})
		}
	}
	q.Areas = compactAreas(q.Areas)
	rows, err := fetch(ctx, q)
	out := make([]Plane, 0, len(rows))
	for _, p := range rows {
		matched := false
		for _, a := range targets {
			if hit, ok := a.match(p); ok {
				out = append(out, hit)
				matched = true
				break
			}
		}
		if !matched && (matchesTarget(c.Flights, p) || slices.ContainsFunc(c.Areas, func(area Area) bool { return insideArea(area, p) })) {
			out = append(out, p)
		}
	}
	return out, err
}

// The SDK has no direct ICAO query. Match the exact hex within a bounded
// airport search when registration lookup cannot find a recent position.
func (a approach) recover(now time.Time, fetch func(fr.FlightSearch) ([]*fr.Flight, error)) (Plane, error) {
	last := a.last
	if !a.final || now.Sub(last.At) >= recoveryLimit || !hexPattern.MatchString(last.Hex) {
		return Plane{}, nil
	}
	area := Area{Lat: a.airport.Lat, Lon: a.airport.Lon, Radius: 16}
	var queries []fr.FlightSearch
	if last.Reg != "" {
		queries = append(queries, fr.FlightSearch{Registration: last.Reg})
	}
	for _, box := range skyBoxes(area) {
		q := box.params
		queries = append(queries, fr.FlightSearch{Bounds: strings.Join([]string{q.Get("lamax"), q.Get("lamin"), q.Get("lomin"), q.Get("lomax")}, ",")})
	}
	for _, query := range queries {
		rows, err := fetch(query)
		if err != nil {
			return Plane{}, err
		}
		for _, row := range rows {
			p := sdkPlane(row, now)
			if row == nil || strings.TrimSpace(row.Callsign) != "" && p.Flight != last.Flight {
				continue
			}
			if matched, ok := a.match(p); ok {
				return matched, nil
			}
		}
	}
	return Plane{}, nil
}
