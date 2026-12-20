package main

import (
	"context"
	"errors"
	"math"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

var providerNames = [...]string{"adsb.lol", "Airplanes.live", "OpenSky", exchangeName, fiName, fr24Name}

type sourcePolicy struct {
	provider   string
	AreaWindow int    `json:"areaWindow"`
	Coverage   int    `json:"coverage"`
	Resample   int    `json:"resample"`
	PaidBackup bool   `json:"paidBackup"`
	Strategy   string `json:"strategy"`
	Window     int    `json:"window"`
	Mode       string `json:"mode"`
	Area       int    `json:"area"`
	Delay      int    `json:"delay"`
	Daily      int    `json:"daily"`
	Monthly    int    `json:"monthly"`
}
type policies map[string]sourcePolicy

func (ps policies) valid() bool {
	for name, p := range ps {
		if p.AreaWindow < 0 || p.AreaWindow > 60 || p.Coverage < 0 || p.Coverage > 100 || p.Resample < 0 || p.Resample > 60 {
			return false
		}
		if !slices.Contains([]string{"", "smart", "standard", "alternating"}, p.Strategy) || p.Window < 0 || p.Window > 60 {
			return false
		}
		minSeconds := 10
		if name == "OpenSky" {
			minSeconds = 24
		}
		if !slices.Contains(providerNames[:], name) || !slices.Contains([]string{"all", "tracking", "area", "fallback", "disabled"}, p.Mode) || p.Area != 0 && (p.Area < minSeconds || p.Area > 3600) || p.Delay < 60 || p.Delay > 86400 || p.Daily < 0 || p.Monthly < 0 || p.Daily > 100000000 || p.Monthly > 100000000 {
			return false
		}
	}
	return true
}
func (s *server) policy(i int) (rule sourcePolicy) {
	defer func() {
		rule.provider = providerNames[i]
		if rule.AreaWindow == 0 {
			rule.AreaWindow = rule.Window
		}
		if rule.Coverage == 0 {
			rule.Coverage = 60
		}
		if rule.Resample == 0 {
			rule.Resample = 10
		}
	}()
	if p, ok := s.rules[providerNames[i]]; ok {
		if p.Strategy == "" || i == 2 && p.Strategy == "alternating" {
			p.Strategy = "smart"
		}
		if p.Window == 0 {
			p.Window = 15
		}
		return p
	}
	p := sourcePolicy{Mode: "all", Delay: 120, Strategy: "smart", Window: 15}
	if i == 5 && s.polling.FR24Areas == 0 {
		p.Mode = "tracking"
	}
	return p
}

type schedule struct {
	flights         [6][]string
	tracking, areas sourceMask
	rules           [6]sourcePolicy
	seen            map[string]time.Time
	now             time.Time
}

func (s *server) plan(now time.Time, immediate bool) schedule {
	plan := schedule{now: now, seen: make(map[string]time.Time)}
	for _, f := range s.config.activeFlights() {
		if !s.fallback.tracks[f].confirmedGround() {
			plan.seen[f] = s.seen[f]
		}
	}
	for i := range providerNames {
		rule := s.policy(i)
		plan.rules[i] = rule
		if rule.Mode == "disabled" {
			continue
		}
		bit := sourceMask(1 << i)
		if rule.Mode != "area" && (immediate && rule.Mode != "fallback" || !immediate && (s.lastStart[i].Equal(now) || len(s.dueFlights[i]) > 0)) {
			plan.tracking |= bit
		}
		if !immediate && s.areaStart[i].Equal(now) {
			plan.areas |= bit
		}
		if i != 2 && rule.Strategy == "alternating" && plan.areas&plan.tracking&bit != 0 {
			if s.nextTrack&bit != 0 {
				plan.areas &^= bit
			} else {
				plan.tracking &^= bit
			}
			s.nextTrack ^= bit
		}
		if !immediate && plan.tracking&bit != 0 && len(s.dueFlights[i]) > 0 {
			plan.flights[i] = s.dueFlights[i]
			if s.approachDue[i] == nil {
				s.approachDue[i] = make(map[string]time.Time)
			}
			for _, flight := range plan.flights[i] {
				s.approachDue[i][flight] = now
			}
		}
	}
	return plan
}
func (p schedule) query(i int, c Config) Config {
	if p.areas&(1<<i) == 0 {
		c.Areas = nil
	}
	if p.tracking&(1<<i) == 0 {
		c.Flights = nil
	} else if p.flights[i] != nil {
		c.Flights = p.flights[i]
	} else if r := p.rules[i]; r.Mode == "fallback" {
		var missing []string
		for _, f := range c.Flights {
			if at, ok := p.seen[f]; ok && !at.IsZero() && p.now.Sub(at) >= time.Duration(r.Delay)*time.Second {
				missing = append(missing, f)
			}
		}
		c.Flights = missing
	}
	return c
}

// Only eliminate contained circles. Expanding a query can increase metered results.
func compactAreas(areas []Area) []Area {
	var out []Area
outer:
	for i, a := range areas {
		for j, b := range areas {
			if b.Radius == a.Radius && j < i && a.Lat == b.Lat && a.Lon == b.Lon {
				continue outer
			}
			if b.Radius <= a.Radius {
				continue
			}
			b.Radius -= a.Radius
			if insideArea(b, Plane{Lat: a.Lat, Lon: a.Lon}) {
				continue outer
			}
		}
		out = append(out, a)
	}
	return out
}

type usage struct {
	Today int `json:"today"`
	Month int `json:"month"`
}

// Merge overlapping circles only for unmetered-by-result point APIs. Keep
// the original circles for filtering, so the extra coverage is never stored.
func mergedAreas(areas []Area) []Area {
	out := slices.Clone(areas)
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			a, b := out[i], out[j]
			if math.Abs(a.Lon-b.Lon) > 180 {
				continue
			}
			sum := a
			sum.Radius += b.Radius
			if !insideArea(sum, Plane{Lat: b.Lat, Lon: b.Lon}) {
				continue
			}
			center := Area{Lat: (a.Lat + b.Lat) / 2, Lon: (a.Lon + b.Lon) / 2}
			radius := 0
			for _, edge := range []Area{a, b} {
				const rad = math.Pi / 180
				x, y := math.Sin((edge.Lat-center.Lat)*rad/2), math.Sin((edge.Lon-center.Lon)*rad/2)
				distance := 2 * 6371000 * math.Asin(math.Sqrt(x*x+math.Cos(edge.Lat*rad)*math.Cos(center.Lat*rad)*y*y)) / 1852
				radius = max(radius, edge.Radius+int(math.Ceil(distance+0.001)))
			}
			if radius > 250 || radius*radius > 2*(a.Radius*a.Radius+b.Radius*b.Radius) {
				continue
			}
			center.Radius = radius
			out[i] = center
			out = slices.Delete(out, j, j+1)
			j = i
		}
	}
	return out
}

var errQuota = errors.New("request limit reached")

type meterKey struct{}

// Reserve before dispatch, including failed attempts, retries and ad hoc lookups.
func reserve(ctx context.Context, name string) error {
	s, _ := ctx.Value(meterKey{}).(*server)
	if s == nil {
		return nil
	}
	s.mu.RLock()
	p := s.rules[name]
	if name == sdkName {
		sdk := s.polling.sdkSettings()
		p.Mode, p.Daily, p.Monthly = sdk.Mode, sdk.Daily, sdk.Monthly
	}
	s.mu.RUnlock()
	if p.Mode == "disabled" {
		return errQuota
	}
	var n int
	err := s.db.QueryRow(ctx, `INSERT INTO request_usage AS u(provider,day,today,month_count)
 VALUES($1,(now() AT TIME ZONE 'UTC')::date,1,1)
 ON CONFLICT(provider) DO UPDATE SET day=excluded.day,
 today=CASE WHEN u.day=excluded.day THEN u.today+1 ELSE 1 END,
 month_count=CASE WHEN date_trunc('month',u.day::timestamp)=date_trunc('month',excluded.day::timestamp) THEN u.month_count+1 ELSE 1 END
 WHERE ($2::int=0 OR u.day<>excluded.day OR u.today<$2)
 AND ($3::int=0 OR date_trunc('month',u.day::timestamp)<>date_trunc('month',excluded.day::timestamp) OR u.month_count<$3) RETURNING today`, name, p.Daily, p.Monthly).Scan(&n)
	if errors.Is(err, pgx.ErrNoRows) {
		return errQuota
	}
	return err
}
func (s *server) usage(ctx context.Context) (map[string]usage, error) {
	rows, err := s.db.Query(ctx, `SELECT provider,CASE WHEN day=(now() AT TIME ZONE 'UTC')::date THEN today ELSE 0 END,month_count FROM request_usage WHERE day>=date_trunc('month',now() AT TIME ZONE 'UTC')::date`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := map[string]usage{}
	for rows.Next() {
		var name string
		var n usage
		if err := rows.Scan(&name, &n.Today, &n.Month); err != nil {
			return nil, err
		}
		counts[name] = n
	}
	return counts, rows.Err()
}
