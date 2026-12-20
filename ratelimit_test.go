package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestRateLimit(t *testing.T) {
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "demo" {
			t.Error("key missing")
		}
		if calls.Add(1) == 1 {
			w.Write([]byte(`{"ac":[{"flight":"CPA100","hex":"abc123","lat":1,"lon":2}]}`))
			return
		}
		w.Header().Set("Retry-After", "120")
		w.WriteHeader(429)
	}))
	defer upstream.Close()
	source := provider{"adsb.lol", upstream.URL + "/", "demo"}
	t.Setenv("ADSBEXCHANGE_API_KEY", "")
	s := server{polling: intervals{12, 12, 24, 30, 0, 0, 0, nil}}
	config := Config{Areas: []Area{{Lat: 1, Lon: 2, Radius: 10}}, Flights: []string{"SWA4936", "EVA802"}}
	rows, err := source.collect(context.Background(), config, &s.pacers[0])
	if len(rows) != 1 || err == nil || time.Until(s.pacers[0].cooldown()) < 119*time.Second {
		t.Fatal(rows, err)
	}
	source.collect(context.Background(), Config{Flights: config.Flights}, &s.pacers[0])
	if calls.Load() != 2 {
		t.Fatal("lookup ignored cooldown")
	}
	if s.dueSources(time.Now(), true) != airplanesSource {
		t.Fatal("provider cooldown isolation")
	}
	if s.dueSources(s.pacers[0].cooldown(), true) != adsbSource {
		t.Fatal("did not resume")
	}
}
