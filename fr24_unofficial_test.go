package main

import (
	"context"
	fr "github.com/JeanExtreme002/FlightRadarAPI/go/flightradarapi"
	"os"
	"testing"
	"time"
)

func TestSDKParkedBackoff(t *testing.T) {
	fix := time.Now()
	p := intervals{}.sdkSettings()
	p.Delay = 120
	for parked, wait := range map[int]int{0: 2, 5: 5, 30: 10} {
		s := &server{config: Config{Flights: []string{"ABC1"}}, seen: map[string]time.Time{"ABC1": fix}}
		s.smart.flights = map[string]targetHit{"ABC1": {at: fix, fix: fix, since: fix.Add(-time.Duration(parked) * time.Minute)}}
		due := fix.Add(time.Duration(wait) * time.Minute)
		if len(s.pickSDKFlights(due.Add(-time.Second), p)) != 0 || !s.fallback.started.IsZero() {
			t.Fatalf("scheduled early after %d minutes parked", parked)
		}
		if len(s.pickSDKFlights(due, p)) != 1 {
			t.Fatalf("missed lookup after %d minutes parked", parked)
		}
	}
}

func TestSDKModes(t *testing.T) {
	now := time.Now()
	p := intervals{}.sdkSettings()
	if p.Mode != "fallback" {
		t.Fatal(p)
	}
	flights := []string{"ABC1", "ABC2"}
	seen := map[string]time.Time{"ABC1": now, "ABC2": now.Add(-3 * time.Minute)}
	for mode, want := range map[string]int{"fallback": 1, "tracking": 2, "disabled": 0, "area": 0, "all": 2} {
		p.Mode = mode
		var f fr24Fallback
		if !p.valid() || len(f.pick(now, flights, seen, p)) != want {
			t.Fatal(mode)
		}
	}
	p.Mode = "invalid"
	if p.valid() {
		t.Fatal("unsupported mode")
	}
}

func TestSDKPollingSettings(t *testing.T) {
	now := time.Now()
	f := fr24Fallback{}
	p := intervals{}.sdkSettings()
	p.Interval = 0
	flights := []string{"ABC1"}
	seen := map[string]time.Time{"ABC1": now.Add(-90 * time.Second)}
	p.Delay = 60
	if !p.valid() || f.pick(now, flights, seen, p) != nil {
		t.Fatal("disabled fallback")
	}
	p.Interval = 9
	if p.valid() {
		t.Fatal("invalid interval accepted")
	}
	p.Interval = 30
	if len(f.pick(now, flights, seen, p)) != 1 || f.pick(now.Add(29*time.Second), flights, seen, p) != nil || len(f.pick(now.Add(30*time.Second), flights, seen, p)) != 1 {
		t.Fatal("custom timing ignored")
	}
}

func TestFallbackLive(t *testing.T) {
	flight := os.Getenv("FR24_TEST_CALLSIGN")
	if flight == "" {
		t.Skip("set FR24_TEST_CALLSIGN to a currently airborne callsign")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	p, err := lookupFR24Fallback(ctx, flight)
	if err != nil || p.Flight != flight {
		t.Fatalf("%+v: %v", p, err)
	}
	t.Log(p.Hex, p.Reg, p.At)
}

func TestFallbackPick(t *testing.T) {
	now := time.Now()
	var f fr24Fallback
	flights := []string{"ABC1", "ABC2", "ABC3"}
	seen := map[string]time.Time{"ABC1": now, "ABC2": now.Add(-2 * time.Minute), "ABC3": now.Add(-3 * time.Minute)}
	for _, tc := range []struct {
		sec  int
		want int
	}{{0, 2}, {1, 0}, {15, 0}, {30, 0}, {60, 2}} {
		if got := f.pick(now.Add(time.Duration(tc.sec)*time.Second), flights, seen, intervals{}.sdkSettings()); len(got) != tc.want || tc.want > 0 && (got["ABC2"] != seen["ABC2"] || got["ABC3"] != seen["ABC3"]) {
			t.Fatalf("%ds: %v", tc.sec, got)
		}
	}
}

func TestFallbackPlane(t *testing.T) {
	now := time.Now()
	stamp := now.Unix()
	lat, lon := 31., 121.
	a := &fr.Flight{Entity: fr.Entity{Latitude: &lat, Longitude: &lon}, Time: &stamp, ICAO24Bit: "781EF0", Registration: "B-919A", Callsign: "CES2143"}
	if p := fallbackPlane(a, "CES2143", "B-919A", now); p.Hex != "781ef0" || p.Ground != nil {
		t.Fatal(p)
	}
	for _, flag := range []float64{0, 1, 2} {
		a.OnGround = &flag
		p := fallbackPlane(a, "CES2143", "B-919A", now)
		if flag == 2 && p.Ground != nil || flag != 2 && (p.Ground == nil || *p.Ground != (flag == 1)) {
			t.Fatalf("incorrect ground state for %v", flag)
		}
	}
	if fallbackPlane(a, "CES214", "B-919A", now).Hex != "" || fallbackPlane(a, "CES2143", "B-919A", now.Add(61*time.Second)).Hex != "" {
		t.Fatal("accepted partial match or stale fix")
	}
}
