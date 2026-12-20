package main

import (
	"context"
	fr "github.com/JeanExtreme002/FlightRadarAPI/go/flightradarapi"
	"os"
	"strings"
	"testing"
	"time"
)

func TestSDKAreaSchedule(t *testing.T) {
	now := time.Now()
	f := fr24Fallback{areaStart: now, busy: true}
	p := intervals{}.sdkSettings()
	if f.areaDue(now.Add(time.Hour), p) {
		t.Fatal("fallback polled areas")
	}
	for _, mode := range []string{"area", "all"} {
		p.Mode = mode
		p.Area = 20
		if f.areaDue(now.Add(19*time.Second), p) || !f.areaDue(now.Add(20*time.Second), p) {
			t.Fatal(mode)
		}
		p.Area = 0
		if f.areaDue(now.Add(20*time.Second), p) || !f.areaDue(now.Add(time.Minute), p) {
			t.Fatal("base interval")
		}
	}
	p.Area = 9
	if p.valid() {
		t.Fatal("short interval")
	}
}

func TestSDKAreaFilter(t *testing.T) {
	areas := []Area{{Lat: 31, Lon: 121, Radius: 10}, {Lat: 31, Lon: 121.2, Radius: 10}}
	stamp := time.Now().Unix()
	point := func(hex string, lat, lon float64) *fr.Flight {
		return &fr.Flight{Entity: fr.Entity{Latitude: &lat, Longitude: &lon}, Time: &stamp, ICAO24Bit: hex}
	}
	calls := 0
	rows, err := fetchSDKAreas(t.Context(), areas, func(bounds string) ([]*fr.Flight, error) {
		calls++
		if len(strings.Split(bounds, ",")) != 4 {
			t.Fatal(bounds)
		}
		return []*fr.Flight{point("781EF0", 31, 121), point("781EF0", 31, 121), point("781EF1", 31.2, 121.1), point("781EF2", 31, 121.2)}, nil
	})
	if err != nil || calls != 1 || len(rows) != 2 {
		t.Fatalf("%d calls, %v %v", calls, rows, err)
	}
	for _, p := range rows {
		if p.Hex == "781ef1" {
			t.Fatal("outside circles")
		}
	}
	calls = 0
	_, err = fetchSDKAreas(t.Context(), []Area{{Lat: 10, Lon: 179.99, Radius: 10}}, func(string) ([]*fr.Flight, error) { calls++; return nil, nil })
	if err != nil || calls != 2 {
		t.Fatal("dateline split")
	}
}

func TestSDKAreaLive(t *testing.T) {
	if os.Getenv("FR24_TEST_AREA") == "" {
		t.Skip("optional live area lookup")
	}
	client, err := newSDKClient()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	rows, err := fetchSDKAreas(ctx, []Area{{Lat: 31.15, Lon: 121.7, Radius: 40}}, func(bounds string) ([]*fr.Flight, error) {
		return client.GetFlights(ctx, fr.FlightSearch{Bounds: bounds})
	})
	if err != nil || len(rows) == 0 {
		t.Fatalf("%d rows: %v", len(rows), err)
	}
	t.Log(len(rows), "aircraft")
}
