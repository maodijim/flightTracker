package main

import (
	"context"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	fr "github.com/JeanExtreme002/FlightRadarAPI/go/flightradarapi"
)

type sdkLeg struct {
	ID string
	flightRoute
}

func sdkAirports(a *fr.Flight) *sdkLeg {
	index := stations()
	lookup := func(code string) airport {
		st := index[strings.ToUpper(strings.TrimSpace(code))]
		if st == nil || st.IATA == "" {
			return airport{}
		}
		return airport{Name: st.Name, IATA: st.IATA, ICAO: st.ICAO, Position: &[2]float64{st.Lat, st.Lon}}
	}
	from, to := lookup(a.OriginAirportIATA), lookup(a.DestinationAirportIATA)
	if a.ID == "" || a.Callsign == "" || from.Position == nil && to.Position == nil {
		return nil
	}
	return &sdkLeg{a.ID, flightRoute{IATA: a.Number, Callsign: a.Callsign, Origin: from, Destination: to}}
}

var sdkRegistration = regexp.MustCompile(`^[A-Z0-9-]{2,12}$`)

func (s *server) beginSDKRoute(flight string, now time.Time) (sdkPolling, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, f := s.polling.sdkSettings(), &s.fallback
	if sdkBlocked() || p.Interval == 0 || p.Mode == "disabled" || p.Mode == "area" || slices.Contains(s.config.Paused, flight) ||
		f.busy || f.areaBusy || now.Sub(f.started) < time.Duration(p.Spacing)*time.Second || now.Sub(f.failed) < time.Duration(p.Cooldown)*time.Second ||
		now.Sub(f.tried[flight]) < time.Duration(p.Interval)*time.Second {
		return p, false
	}
	if f.tried == nil {
		f.tried = make(map[string]time.Time)
	}
	f.tried[flight] = now
	f.started, f.busy = now, true
	return p, true
}

// Only query a registration from a recent local fix. A detail lookup must
// never create a synthetic position or a takeoff/landing event.
func (s *server) sdkRoute(w http.ResponseWriter, r *http.Request) {
	hex, flight := r.PathValue("hex"), r.URL.Query().Get("flight")
	if !hexPattern.MatchString(hex) || !airlineCallsign.MatchString(flight) {
		http.Error(w, "Invalid flight", http.StatusBadRequest)
		return
	}
	var p Plane
	err := s.db.QueryRow(r.Context(), `SELECT aircraft FROM positions WHERE hex=$1
 AND observed>now()-interval '2 minutes' ORDER BY observed DESC LIMIT 1`, hex).Scan(&p)
	if err != nil || p.Flight != flight || !sdkRegistration.MatchString(p.Reg) {
		reply(w, nil)
		return
	}
	if p.SDK != nil {
		reply(w, p)
		return
	}
	settings, ok := s.beginSDKRoute(flight, time.Now())
	if !ok {
		reply(w, nil)
		return
	}
	defer func() {
		s.mu.Lock()
		s.fallback.busy = false
		if err != nil && r.Context().Err() == nil {
			s.fallback.failed = time.Now()
		}
		s.mu.Unlock()
	}()
	ctx, cancel := context.WithTimeout(context.WithValue(r.Context(), meterKey{}, s), time.Duration(settings.Timeout)*time.Second)
	defer cancel()
	client, err := newSDKClient()
	if err != nil || reserve(ctx, sdkName) != nil {
		reply(w, nil)
		return
	}
	rows, err := client.GetFlights(ctx, fr.FlightSearch{Registration: p.Reg})
	if err == nil && len(rows) == 1 {
		fix := fallbackPlane(rows[0], flight, p.Reg, time.Now())
		if fix.Hex == hex && fix.SDK != nil {
			reply(w, fix)
			return
		}
	}
	reply(w, nil)
}
