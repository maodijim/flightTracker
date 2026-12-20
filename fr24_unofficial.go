package main

import (
	"context"
	"log"
	"os"
	"strings"
	"time"

	fr "github.com/JeanExtreme002/FlightRadarAPI/go/flightradarapi"
	"golang.org/x/sync/errgroup"
)

const sdkName = "FR24 unofficial"

type sdkPolling struct {
	Area       int    `json:"area"`
	AreaWindow int    `json:"areaWindow"`
	Coverage   int    `json:"coverage"`
	Resample   int    `json:"resample"`
	Strategy   string `json:"strategy"`
	Mode       string `json:"mode"`
	Interval   int    `json:"interval"`
	Delay      int    `json:"delay"`
	Spacing    int    `json:"spacing"`
	Cooldown   int    `json:"cooldown"`
	Timeout    int    `json:"timeout"`
}

func (p intervals) sdkSettings() sdkPolling {
	settings := sdkPolling{Interval: 60, Delay: 120, Spacing: 15, Cooldown: 600, Timeout: 10}
	if p.SDK != nil {
		settings = *p.SDK
	}
	if settings.Mode == "" {
		settings.Mode = "fallback"
	}
	if settings.Strategy == "" {
		settings.Strategy = "smart"
	}
	if settings.AreaWindow == 0 {
		settings.AreaWindow = 15
	}
	if settings.Coverage == 0 {
		settings.Coverage = 60
	}
	if settings.Resample == 0 {
		settings.Resample = 10
	}
	return settings
}

func (p sdkPolling) valid() bool {
	if p.Mode != "" && p.Mode != "fallback" && p.Mode != "tracking" && p.Mode != "disabled" && !p.areasEnabled() {
		return false
	}
	if p.Area != 0 && (p.Area < 10 || p.Area > 3600) || p.AreaWindow < 0 || p.AreaWindow > 60 || p.Coverage < 0 || p.Coverage > 100 || p.Resample < 0 || p.Resample > 60 || p.Strategy != "" && p.Strategy != "smart" && p.Strategy != "standard" {
		return false
	}
	return (p.Interval == 0 || p.Interval >= 10 && p.Interval <= 3600) && p.Delay >= 60 && p.Delay <= 86400 && p.Spacing >= 10 && p.Spacing <= 3600 && p.Cooldown >= 60 && p.Cooldown <= 86400 && p.Timeout >= 1 && p.Timeout <= 60
}

func sdkBlocked() bool {
	v := os.Getenv("FR24_FALLBACK")
	return v == "0" || strings.EqualFold(v, "false")
}

type fr24Fallback struct {
	areaStart       time.Time
	areaBusy        bool
	started, failed time.Time
	busy            bool
	tried           map[string]time.Time
}

func (f *fr24Fallback) status(p sdkPolling, now time.Time) string {
	switch {
	case sdkBlocked():
		return "Disabled by server"
	case p.Interval == 0 || p.Mode == "disabled":
		return "Disabled"
	case f.busy || f.areaBusy:
		return "Collecting…"
	case now.Sub(f.failed) < time.Duration(p.Cooldown)*time.Second:
		return "Error cooldown"
	case now.Sub(f.started) > time.Duration(max(p.Interval, p.Spacing))*time.Second && now.Sub(f.areaStart) > p.areaInterval():
		return "Standby"
	default:
		return "Online"
	}
}

// Called under s.mu on each tick. Leave s.seen to primary sources:
// unofficial fixes must not postpone other providers' delayed lookups.
func (s *server) scheduleFR24Fallback(now time.Time) {
	p := s.polling.sdkSettings()
	if sdkBlocked() {
		return
	}
	batch := s.fallback.pick(now, s.config.Flights, s.seen, p)
	if s.fallback.areaDue(now, p) {
		c := s.config.resolved()
		targets := s.focusTargets(now)
		if len(c.Areas)+len(targets) > 0 {
			s.fallback.areaBusy = true
			s.fallback.areaStart = now
			go s.runSDKAreas(c, targets, p)
		}
	}
	if len(batch) > 0 {
		s.fallback.busy = true
		go s.runFR24Batch(batch, p)
	}
}

func (f *fr24Fallback) pick(now time.Time, flights []string, seen map[string]time.Time, p sdkPolling) map[string]time.Time {
	if p.Interval == 0 || p.Mode == "disabled" || p.Mode == "area" || f.busy || now.Sub(f.started) < time.Duration(p.Spacing)*time.Second || now.Sub(f.failed) < time.Duration(p.Cooldown)*time.Second {
		return nil
	}
	if f.tried == nil {
		f.tried = make(map[string]time.Time)
	}
	for k, t := range f.tried {
		if now.Sub(t) >= time.Duration(p.Interval)*time.Second {
			delete(f.tried, k)
		}
	}
	var batch map[string]time.Time
	for _, key := range flights {
		if at := seen[key]; !at.IsZero() && (p.Mode == "tracking" || p.Mode == "all" || now.Sub(at) >= time.Duration(p.Delay)*time.Second) && f.tried[key].IsZero() {
			f.tried[key] = now
			f.started = now
			if batch == nil {
				batch = make(map[string]time.Time)
			}
			batch[key] = at
		}
	}
	return batch
}

func (s *server) runFR24Batch(batch map[string]time.Time, settings sdkPolling) {
	var group errgroup.Group
	group.SetLimit(4)
	for flight, last := range batch {
		group.Go(func() error { return s.runFR24Fallback(flight, last, settings) })
	}
	err := group.Wait()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fallback.busy = false
	if err != nil {
		s.fallback.failed = time.Now()
		log.Print("FR24 fallback: ", err)
	}
}

func (s *server) fallbackCurrent(flight string, last time.Time) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p := s.polling.sdkSettings()
	at, tracked := s.seen[flight]
	return tracked && p.Interval != 0 && (p.Mode == "all" || p.Mode == "tracking" || p.Mode == "fallback" && at.Equal(last) && time.Since(at) >= time.Duration(p.Delay)*time.Second)
}

func (s *server) runFR24Fallback(flight string, last time.Time, settings sdkPolling) error {
	if !s.fallbackCurrent(flight, last) {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.WithValue(context.Background(), meterKey{}, s), time.Duration(settings.Timeout)*time.Second)
	defer cancel()
	p, err := lookupFR24Fallback(ctx, flight)
	if err != nil || p.Hex == "" {
		return err
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if !s.fallbackCurrent(flight, last) {
		return nil
	}
	_, err = s.db.Exec(ctx, enqueueBatch, []Plane{p})
	return err
}

func newSDKClient() (*fr.Client, error) {
	client := fr.New()
	if err := client.SetFlightTrackerConfig(nil, map[string]string{"estimated": "0", "faa": "0", "satellite": "0", "flarm": "0", "vehicles": "0", "gnd": "0"}); err != nil {
		return nil, err
	}
	return client, nil
}

func lookupFR24Fallback(ctx context.Context, flight string) (Plane, error) {
	client, err := newSDKClient()
	if err != nil {
		return Plane{}, err
	}
	if err := reserve(ctx, sdkName); err != nil {
		return Plane{}, err
	}
	hits, err := client.Search(ctx, flight, 10)
	if err != nil {
		return Plane{}, err
	}
	reg := ""
	for _, hit := range hits["live"] {
		row, _ := hit.(map[string]any)
		detail, _ := row["detail"].(map[string]any)
		if detail["callsign"] != flight {
			continue
		}
		if reg != "" {
			return Plane{}, nil
		}
		reg, _ = detail["reg"].(string)
		if strings.TrimSpace(reg) == "" {
			return Plane{}, nil
		}
	}
	if reg == "" {
		return Plane{}, nil
	}
	if err := reserve(ctx, sdkName); err != nil {
		return Plane{}, err
	}
	rows, err := client.GetFlights(ctx, fr.FlightSearch{Registration: reg})
	if err != nil || len(rows) != 1 {
		return Plane{}, err
	}
	return fallbackPlane(rows[0], flight, reg, time.Now()), nil
}

func fallbackPlane(a *fr.Flight, flight, reg string, now time.Time) Plane {
	if a == nil || a.Callsign != flight || a.Registration != reg {
		return Plane{}
	}
	return sdkPlane(a, now)
}

func sdkPlane(a *fr.Flight, now time.Time) Plane {
	if a == nil || a.Time == nil || a.Latitude == nil || a.Longitude == nil {
		return Plane{}
	}
	at := time.Unix(*a.Time, 0).UTC()
	hex := strings.ToLower(a.ICAO24Bit)
	lat, lon := *a.Latitude, *a.Longitude
	if !hexPattern.MatchString(hex) || now.Sub(at) > time.Minute || at.Sub(now) > 30*time.Second || lat < -90 || lat > 90 || lon < -180 || lon > 180 || (lat == 0 && lon == 0) {
		return Plane{}
	}
	// The SDK cannot attest to the receiver type. Never infer ground state.
	flight := strings.ToUpper(strings.TrimSpace(a.Callsign))
	if !flightPattern.MatchString(flight) {
		flight = ""
	}
	return Plane{Hex: hex, Flight: flight, Reg: a.Registration, Model: a.AircraftCode, Source: sdkName, Lat: lat, Lon: lon, At: at, Alt: a.Altitude, Speed: a.GroundSpeed, Track: a.Heading}
}
