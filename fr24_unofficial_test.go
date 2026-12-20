package main

import (
	"context"
	fr "github.com/JeanExtreme002/FlightRadarAPI/go/flightradarapi"
	"os"
	"testing"
	"time"
)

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
	if fallbackPlane(a, "CES214", "B-919A", now).Hex != "" || fallbackPlane(a, "CES2143", "B-919A", now.Add(61*time.Second)).Hex != "" {
		t.Fatal("accepted partial match or stale fix")
	}
}
