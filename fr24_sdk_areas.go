package main

import (
	"context"
	"log"
	"strings"
	"time"

	fr "github.com/JeanExtreme002/FlightRadarAPI/go/flightradarapi"
)

func (p sdkPolling) areasEnabled() bool { return p.Mode == "area" || p.Mode == "all" }

func (p sdkPolling) areaInterval() time.Duration {
	seconds := p.Area
	if seconds == 0 {
		seconds = p.Interval
	}
	return time.Duration(seconds) * time.Second
}

func (f *fr24Fallback) areaDue(now time.Time, p sdkPolling) bool {
	return p.Interval > 0 && p.areasEnabled() && !f.areaBusy && now.Sub(f.areaStart) >= p.areaInterval() && now.Sub(f.failed) >= time.Duration(p.Cooldown)*time.Second
}

func (s *server) sdkAreasCurrent(settings sdkPolling, revision uint64) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.polling.sdkSettings() == settings && s.config.Revision == revision
}

func (s *server) runSDKAreas(c Config, targets map[string]string, p sdkPolling) {
	c = s.includeFocus(c, targets)
	c.Flights = nil
	c.Areas = compactAreas(c.Areas)
	ctx, cancel := context.WithTimeout(context.WithValue(context.Background(), meterKey{}, s), time.Minute)
	defer cancel()
	rule := sourcePolicy{provider: sdkName, Strategy: p.Strategy, AreaWindow: p.AreaWindow, Coverage: p.Coverage, Resample: p.Resample}
	rows, err := s.smart.run(ctx, rule, c, func(ctx context.Context, q Config) ([]Plane, error) {
		client, err := newSDKClient()
		if err != nil {
			return nil, err
		}
		return fetchSDKAreas(ctx, q.Areas, func(bounds string) ([]*fr.Flight, error) {
			if !s.sdkAreasCurrent(p, c.Revision) {
				return nil, errSkipped
			}
			req, stop := context.WithTimeout(ctx, time.Duration(p.Timeout)*time.Second)
			defer stop()
			if err := reserve(req, sdkName); err != nil {
				return nil, err
			}
			return client.GetFlights(req, fr.FlightSearch{Bounds: bounds})
		})
	})
	if len(rows) > 0 && s.sdkAreasCurrent(p, c.Revision) {
		s.writeMu.Lock()
		writeCtx, stop := context.WithTimeout(context.Background(), 5*time.Second)
		_, writeErr := s.db.Exec(writeCtx, enqueueBatch, rows)
		stop()
		s.writeMu.Unlock()
		if writeErr != nil {
			err = writeErr
		} else {
			s.rememberSDK(rows)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fallback.areaBusy = false
	if err != nil && err != errSkipped {
		s.fallback.failed = time.Now()
		log.Print("FR24 SDK areas: ", err)
	}
}

// Merged requests can cover gaps between circles. Only retain positions
// inside the original areas and report coverage after all split boxes succeed.
func fetchSDKAreas(ctx context.Context, areas []Area, fetch func(string) ([]*fr.Flight, error)) ([]Plane, error) {
	all := map[string]Plane{}
	var fetchErr error
outer:
	for _, a := range mergedAreas(areas) {
		var observed []Plane
		for _, box := range skyBoxes(a) {
			q := box.params
			rows, err := fetch(strings.Join([]string{q.Get("lamax"), q.Get("lamin"), q.Get("lomin"), q.Get("lomax")}, ","))
			if err != nil {
				fetchErr = err
				break outer
			}
			now := time.Now()
			for _, row := range rows {
				p := sdkPlane(row, now)
				if p.Hex == "" || !insideArea(a, p) {
					continue
				}
				for _, original := range areas {
					if insideArea(original, p) {
						merge(all, p)
						observed = append(observed, p)
						break
					}
				}
			}
		}
		recordArea(ctx, a, observed)
	}
	result := make([]Plane, 0, len(all))
	for _, p := range all {
		result = append(result, p)
	}
	return result, fetchErr
}
