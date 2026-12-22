package main

import (
	"context"
	"errors"
	"sync"
	"time"
)

type targetHit struct {
	at, fix, since time.Time
	hex            string
}
type smartCache struct {
	mu      sync.Mutex
	pending map[any]chan struct{}
	flights map[string]targetHit
	areas   map[Area]*areaHistory
}
type areaKey struct{}

// Caller holds s.mu. A zero window still respects stationary aircraft backoff.
func (s *smartCache) dueFlights(now time.Time, flights []string, window time.Duration) []string {
	var due []string
	for _, f := range flights {
		h := s.flights[f]
		delay := (skyStop{since: h.since}).interval(h.fix)
		if now.Sub(h.at) >= max(delay, window) {
			due = append(due, f)
		}
	}
	return due
}

var errSkipped = errors.New("no polling targets due")

func (s *smartCache) conflict(keys []any) chan struct{} {
	for _, k := range keys {
		if ch := s.pending[k]; ch != nil {
			return ch
		}
	}
	return nil
}

// Only actual area responses can establish coverage (including merged circles).
func recordArea(ctx context.Context, a Area, rows []Plane) {
	if report, ok := ctx.Value(areaKey{}).(func(Area, []Plane)); ok {
		report(a, rows)
	}
}

func (s *smartCache) run(ctx context.Context, r sourcePolicy, c Config, fetch func(context.Context, Config) ([]Plane, error)) ([]Plane, error) {
	smart := r.Strategy == "smart" || r.Strategy == ""
	// Wait for the previous smart result before deciding whether a backup is needed.
	var keys []any
	if smart {
		for _, f := range c.Flights {
			keys = append(keys, f)
		}
		for _, a := range c.Areas {
			a.Airport = ""
			keys = append(keys, a)
		}
	}
	s.mu.Lock()
	for wait := s.conflict(keys); wait != nil; wait = s.conflict(keys) {
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-wait:
		}
		s.mu.Lock()
	}
	if s.flights == nil {
		s.pending = make(map[any]chan struct{})
		s.flights = map[string]targetHit{}
		s.areas = map[Area]*areaHistory{}
	}
	now := time.Now()
	window := time.Duration(r.Window) * time.Second
	if window == 0 {
		window = 15 * time.Second
	}
	for f, h := range s.flights {
		if now.Sub(h.at) > 15*time.Minute {
			delete(s.flights, f)
		}
	}
	for a, t := range s.areas {
		if now.Sub(t.last) > time.Hour {
			delete(s.areas, a)
		}
	}
	q := Config{Revision: c.Revision}
	if smart {
		q.Flights = s.dueFlights(now, c.Flights, window)
	} else {
		q.Flights = s.dueFlights(now, c.Flights, 0)
	}
	for _, a := range c.Areas {
		a.Airport = ""
		if !smart || s.areas[a].due(now, r, window) {
			q.Areas = append(q.Areas, a)
		}
	}
	if len(q.Flights)+len(q.Areas) == 0 {
		s.mu.Unlock()
		return nil, errSkipped
	}
	var done chan struct{}
	if smart {
		done = make(chan struct{})
		for _, k := range keys {
			s.pending[k] = done
		}
	}
	s.mu.Unlock()
	ctx = context.WithValue(ctx, areaKey{}, func(box Area, rows []Plane) {
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, a := range q.Areas {
			cover := box
			cover.Radius -= a.Radius
			if cover.Radius < 0 || !insideArea(cover, Plane{Lat: a.Lat, Lon: a.Lon}) {
				continue
			}
			if s.areas[a] == nil {
				s.areas[a] = &areaHistory{}
			}
			s.areas[a].observe(time.Now(), a, r.provider, rows)
		}
	})
	rows, err := fetch(ctx, q)
	s.mu.Lock()
	defer s.mu.Unlock()
	if smart {
		close(done)
		for _, k := range keys {
			delete(s.pending, k)
		}
	}
	for _, p := range rows {
		if p.At.IsZero() {
			continue
		}
		for _, key := range []string{p.Flight, aircraftKey(p.Hex)} {
			if key == "" || key == "@" {
				continue
			}
			h := s.flights[key]
			if p.At.Before(h.fix) {
				continue
			}
			if p.Ground == nil || !*p.Ground || p.Speed == nil || *p.Speed >= 1 {
				h.since = time.Time{}
			} else if h.since.IsZero() || h.hex != p.Hex {
				h.since = p.At
			}
			h.at, h.fix, h.hex = time.Now(), p.At, p.Hex
			s.flights[key] = h
		}
	}
	return rows, err
}
