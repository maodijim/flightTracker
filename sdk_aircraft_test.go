package main

import (
	"testing"
	"time"

	fr "github.com/JeanExtreme002/FlightRadarAPI/go/flightradarapi"
)

func TestSDKAircraftMonitor(t *testing.T) {
	now := time.Now()
	key := "@AC1720"
	last := now.Add(-3 * time.Minute)
	f := fr24Fallback{}
	batch := f.pick(now, []string{key}, map[string]time.Time{key: last}, sdkPolling{Mode: "fallback", Interval: 65, Delay: 120})
	if batch[key] != last {
		t.Fatal("aircraft excluded from fallback")
	}
	lat, lon, at := 36.9, -123.9, now.Unix()
	row := fr.Flight{Entity: fr.Entity{Latitude: &lat, Longitude: &lon}, Time: &at, ICAO24Bit: "AC1720", Registration: "N8785L", Callsign: "SWA123"}
	other := row
	other.ICAO24Bit = "AC1721"
	if p := sdkAircraftFix([]*fr.Flight{&other}, "ac1720", "N8785L", now); p.Hex != "" {
		t.Fatal("accepted a different aircraft")
	}
	if p := sdkAircraftFix([]*fr.Flight{&other, &row}, "ac1720", "N8785L", now); p.Flight != "SWA123" || p.Hex != "ac1720" {
		t.Fatalf("unexpected fix: %+v", p)
	}
}
