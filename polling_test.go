package main

import (
	"testing"
	"time"
)

func TestADSBDefault(t *testing.T) {
	t.Setenv("ADSB_LOL_API_KEY", "")
	s := server{}
	if s.adsbDefault() != 180 {
		t.Fatal("anonymous default")
	}
	t.Setenv("ADSB_LOL_API_KEY", "env-key")
	if s.adsbDefault() != 12 {
		t.Fatal("keyed default")
	}
	s.adsbKey = "saved-key"
	if s.effectiveADSBKey() != "saved-key" {
		t.Fatal("key precedence")
	}
}

func TestIndependentPolling(t *testing.T) {
	start := time.Now()
	t.Setenv("ADSBEXCHANGE_API_KEY", "")
	s := server{polling: intervals{10, 15, 30, 30, 0, 0, 0, nil}, sky: newOpenSky(skyCredentials{"test", "secret"})}
	check := func(seconds int, want sourceMask) {
		t.Helper()
		if got := s.dueSources(start.Add(time.Duration(seconds)*time.Second), true); got != want {
			t.Fatalf("at %ds got %d want %d", seconds, got, want)
		}
	}
	check(0, adsbSource|airplanesSource|skySource)
	check(10, 0) // A batch still in progress must not overlap itself.
	s.busy = 0
	check(10, adsbSource)
	check(15, airplanesSource)
	s.busy = 0
	s.polling.ADSB = 40
	s.sky.status.Next = start.Add(45 * time.Second)
	check(20, 0)
	check(30, airplanesSource)
	s.busy = 0
	check(45, airplanesSource|skySource)
	check(50, adsbSource)
}

func TestPollingBounds(t *testing.T) {
	t.Setenv("ADSBEXCHANGE_API_KEY", "")
	for _, p := range []intervals{{9, 12, 24, 30, 0, 0, 0, nil}, {12, 9, 24, 30, 0, 0, 0, nil}, {12, 12, 23, 30, 0, 0, 0, nil}, {12, 3601, 25, 30, 0, 0, 0, nil}, {12, 12, 24, 9, 0, 0, 0, nil}, {12, 12, 24, 30, 9, 0, 0, nil}, {12, 12, 24, 30, 20, 9, 0, nil}, {12, 12, 24, 30, 20, 30, 2, nil}, {}} {
		if p.valid() {
			t.Fatal(p)
		}
	}
	for _, p := range []intervals{{10, 10, 24, 10, 0, 0, 0, nil}, {3600, 3600, 3600, 3600, 3600, 3600, 1, nil}} {
		if !p.valid() {
			t.Fatal(p)
		}
	}
	s := server{polling: intervals{12, 12, 24, 30, 0, 0, 0, nil}}
	if s.dueSources(time.Now(), false) != adsbSource {
		t.Fatal("disabled source scheduled")
	}
}
