package main

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"slices"
	"time"
)

const focusRadius = 30

type focusLease struct {
	Flight, Hex string
	Until       time.Time
}

func (c Config) allowsFocus(key, hex string) bool {
	if slices.Contains(c.Flights, key) {
		return !slices.Contains(c.Paused, key)
	}
	return key == aircraftKey(hex)
}

// A tab renews its focus while visible. Abandoned tabs expire automatically.
func (s *server) focus(w http.ResponseWriter, r *http.Request) {
	var input struct{ Tab, Flight, Hex string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 512)).Decode(&input) != nil || len(input.Tab) < 8 || len(input.Tab) > 64 {
		http.Error(w, "Invalid tab", 400)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for tab, f := range s.focused {
		if !now.Before(f.Until) || tab == input.Tab {
			delete(s.focused, tab)
		}
	}
	if input.Flight != "" {
		if !s.config.allowsFocus(input.Flight, input.Hex) || !hexPattern.MatchString(input.Hex) || len(s.focused) >= 64 ||
			(aircraftHex(input.Flight) != "" && aircraftHex(input.Flight) != input.Hex) {
			http.Error(w, "Invalid focus", 400)
			return
		}
		if s.focused == nil {
			s.focused = make(map[string]focusLease)
		}
		s.focused[input.Tab] = focusLease{input.Flight, input.Hex, now.Add(35 * time.Second)}
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) focusTargets(now time.Time) map[string]string {
	targets := map[string]string{}
	for _, f := range s.focused {
		if now.Before(f.Until) && s.config.allowsFocus(f.Flight, f.Hex) {
			targets[f.Flight] = f.Hex
		}
	}
	return targets
}

func coversFocus(areas []Area, p Plane) bool {
	for _, a := range areas {
		if a.Radius < focusRadius {
			continue
		}
		a.Radius -= focusRadius
		if insideArea(a, p) {
			return true
		}
	}
	return false
}

// Resolve centers from the latest server observations, never client coordinates.
func (s *server) includeFocus(c Config, targets map[string]string) Config {
	if len(targets) == 0 {
		return c
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	ids := make([]string, 0, len(targets))
	for _, hex := range targets {
		ids = append(ids, hex)
	}
	rows, err := s.db.Query(ctx, `SELECT DISTINCT ON(hex) aircraft FROM positions WHERE hex=ANY($1::text[]) AND observed>now()-interval '60 seconds' ORDER BY hex,observed DESC`, ids)
	if err != nil {
		return c
	}
	defer rows.Close()
	focused := []Area{}
	for rows.Next() {
		var p Plane
		if rows.Scan(&p) != nil || (targets[p.Flight] != p.Hex && targets[aircraftKey(p.Hex)] != p.Hex) || coversFocus(c.Areas, p) || math.Abs(p.Lat) > 85 {
			continue
		}
		if matchesTarget(c.Paused, p) && !matchesTarget(c.activeFlights(), p) {
			continue
		}
		focused = append(focused, Area{Lat: p.Lat, Lon: p.Lon, Radius: focusRadius})
	}
	if len(focused) > 0 {
		c.Areas = append(focused, c.Areas...)
	}
	return c
}
