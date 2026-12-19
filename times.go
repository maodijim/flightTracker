package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
)

type flightTimes struct {
	Ident        string     `json:"ident_icao"`
	Registration string     `json:"registration"`
	Off          *time.Time `json:"estimated_off"`
	On           *time.Time `json:"estimated_on"`
	ActualOff    *time.Time `json:"actual_off"`
	ActualOn     *time.Time `json:"actual_on"`
	Cancelled    bool       `json:"cancelled"`
}

// Avoid assigning the next day's departure to an aircraft already in flight.
func matchTimes(rows []flightTimes, flight, reg string, ground bool, now time.Time) *flightTimes {
	var best *flightTimes
	normalize := func(s string) string { return strings.ToUpper(strings.ReplaceAll(s, "-", "")) }
	for i := range rows {
		f := &rows[i]
		if f.Ident != flight || f.Cancelled || f.ActualOn != nil || (reg != "" && f.Registration != "" && normalize(reg) != normalize(f.Registration)) {
			continue
		}
		if ground {
			if f.ActualOff != nil || f.Off == nil || f.Off.Before(now.Add(-30*time.Minute)) || f.Off.After(now.Add(4*time.Hour)) {
				continue
			}
			if best == nil || f.Off.Before(*best.Off) {
				best = f
			}
		} else if f.ActualOff != nil && !f.ActualOff.After(now) && now.Sub(*f.ActualOff) < 24*time.Hour && (best == nil || f.ActualOff.After(*best.ActualOff)) {
			best = f
		}
	}
	return best
}

func timesHandler(base, key string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if key == "" {
			http.Error(w, "AeroAPI disabled", 503)
			return
		}
		flight := r.PathValue("flight")
		var query struct {
			Reg    string
			Ground *bool
		}
		if r.Header.Get("Content-Type") != "application/json" || !airlineCallsign.MatchString(flight) || json.NewDecoder(http.MaxBytesReader(w, r.Body, 512)).Decode(&query) != nil || query.Ground == nil {
			http.Error(w, "Invalid flight", 400)
			return
		}
		req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, base+flight+"?ident_type=designator&max_pages=1", nil)
		if err != nil {
			http.Error(w, "Invalid provider", 500)
			return
		}
		req.Header.Set("x-apikey", key)
		h := http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		res, err := h.Do(req)
		if err != nil {
			http.Error(w, "AeroAPI unavailable", 502)
			return
		}
		defer res.Body.Close()
		var data struct{ Flights []flightTimes }
		if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(&data) != nil {
			http.Error(w, "AeroAPI unavailable", 502)
			return
		}
		reply(w, matchTimes(data.Flights, flight, query.Reg, *query.Ground, time.Now()))
	}
}
