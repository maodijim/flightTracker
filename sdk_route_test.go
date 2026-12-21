package main

import (
	"testing"
	"time"

	fr "github.com/JeanExtreme002/FlightRadarAPI/go/flightradarapi"
)

func TestSDKLegAirports(t *testing.T) {
	a := &fr.Flight{ID: "43117abd", Callsign: "UAL301", Number: "UA301", OriginAirportIATA: "KOA", DestinationAirportIATA: "SFO"}
	leg := sdkAirports(a)
	if leg == nil || leg.ID != a.ID || leg.Origin.ICAO != "PHKO" || leg.Destination.ICAO != "KSFO" || leg.Destination.Position == nil {
		t.Fatal(leg)
	}
	a.OriginAirportIATA = ""
	if leg = sdkAirports(a); leg == nil || leg.Origin.Position != nil || leg.Destination.IATA != "SFO" {
		t.Fatal(leg)
	}
	a.ID = ""
	if sdkAirports(a) != nil {
		t.Fatal("missing leg ID")
	}
}

func TestSDKRouteLimits(t *testing.T) {
	t.Setenv("FR24_FALLBACK", "true")
	s := &server{}
	now := time.Now()
	if _, ok := s.beginSDKRoute("UAL301", now); !ok {
		t.Fatal("initial lookup blocked")
	}
	s.fallback.busy = false
	if _, ok := s.beginSDKRoute("UAL302", now); ok {
		t.Fatal("spacing ignored")
	}
	s.fallback.failed = now
	if _, ok := s.beginSDKRoute("UAL301", now.Add(time.Minute)); ok {
		t.Fatal("cooldown ignored")
	}
	t.Setenv("FR24_FALLBACK", "false")
	if _, ok := s.beginSDKRoute("UAL301", now.Add(time.Hour)); ok {
		t.Fatal("server switch ignored")
	}
}
