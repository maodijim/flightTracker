package main

import (
	"context"
	"testing"
	"time"

	fr "github.com/JeanExtreme002/FlightRadarAPI/go/flightradarapi"
)

func TestRestoreLongSignalGap(t *testing.T) {
	now := time.Now()
	s := server{seen: map[string]time.Time{"OLD": now, "NEW": now}}
	last := now.Add(-2 * time.Hour)
	for _, at := range []time.Time{last.Add(-time.Minute), last, last.Add(-time.Minute)} {
		s.restorePosition(Plane{Flight: "OLD", At: at})
	}
	if !s.seen["OLD"].Equal(last) || !s.seen["NEW"].Equal(now) {
		t.Fatal(s.seen)
	}
	batch := s.fallback.pick(now, []string{"OLD", "NEW"}, s.seen, sdkPolling{Mode: "fallback", Delay: 120, Interval: 65})
	if len(batch) != 1 || !batch["OLD"].Equal(last) {
		t.Fatal(batch)
	}
}

func TestStationarySDKTrackingRetry(t *testing.T) {
	now := time.Now()
	ground, speed := true, 0.0
	a := classifyApproach(Plane{}, Plane{Flight: "QQE525", Ground: &ground, Speed: &speed, At: now.Add(-7 * time.Hour)})
	p := intervals{}.sdkSettings()
	p.Mode = "tracking"
	p.Interval = 65
	f := fr24Fallback{tracks: map[string]approach{"QQE525": a}, tried: map[string]time.Time{"QQE525": now}}
	for _, seconds := range []int{65, 1799, 1800} {
		batch := f.pick(now.Add(time.Duration(seconds)*time.Second), []string{"QQE525"}, map[string]time.Time{"QQE525": a.last.At}, p)
		if (len(batch) > 0) != (seconds == 1800) {
			t.Fatalf("unexpected retry at %ds", seconds)
		}
	}
}

func TestRecoveryWithoutSDK(t *testing.T) {
	t.Setenv("FR24_FALLBACK", "false")
	now := time.Now()
	a := pudongArrival(now.Add(-20 * time.Second))
	f := a.last.Flight
	s := server{config: Config{Flights: []string{f, "ABC123"}}, polling: intervals{Fi: 60, SDK: &sdkPolling{Mode: "disabled"}}, seen: map[string]time.Time{f: a.last.At}}
	s.fallback.tracks = map[string]approach{f: a}
	s.lastStart[4] = a.last.At
	if ready := s.dueSources(now, false); ready != fiSource {
		t.Fatalf("unexpected providers: %v", ready)
	}
	q := s.plan(now, false).query(4, s.config)
	if len(q.Flights) != 1 || q.Flights[0] != f {
		t.Fatal(q)
	}
	rows, err := s.collectTracking(t.Context(), q, s.policy(4), func(_ context.Context, request Config) ([]Plane, error) {
		if len(request.Areas) != 1 || request.Areas[0].Radius != 16 || len(request.Flights) != 1 || request.Flights[0] != f {
			t.Fatal(request)
		}
		ground := true
		p := Plane{At: now, Hex: a.last.Hex, Lat: a.airport.Lat, Lon: a.airport.Lon, Ground: &ground}
		other := p
		other.Hex = "abcdef"
		return []Plane{other, p}, nil
	})
	if err != nil || len(rows) != 1 || rows[0].Flight != f {
		t.Fatal(rows, err)
	}
	s.observeFlight(rows[0])
	if s.fallback.tracks[f].final {
		t.Fatal("recovery continued after ground report")
	}
}

func TestGroundSDKFallback(t *testing.T) {
	now := time.Now()
	last := now.Add(-4 * time.Minute)
	ground := true
	plane := Plane{At: last, Ground: &ground}
	for _, mode := range []string{"fallback", "tracking", "all"} {
		plane.Speed = nil
		check := func(want bool) {
			t.Helper()
			f := fr24Fallback{tracks: map[string]approach{"FDX311": {last: plane}}}
			p := sdkPolling{Mode: mode, Interval: 65, Delay: 120}
			batch := f.pick(now, []string{"FDX311"}, map[string]time.Time{"FDX311": last}, p)
			if (len(batch) > 0) != want {
				t.Fatalf("mode %s, plane %+v: want scheduled=%v", mode, plane, want)
			}
		}
		ground = true
		check(mode != "fallback")
		plane.Speed = new(float64)
		check(mode != "fallback")
		*plane.Speed = 5
		check(mode != "fallback")
		ground = false
		check(true)
		ground = true
		plane.At = now.Add(-48 * time.Hour)
		check(true)
		plane.At = last
	}
}

func pudongArrival(now time.Time) approach {
	alt, track, speed, before := 1475., 343., 146., 158.
	p := Plane{Flight: "CSG2526", Hex: "781ebc", Reg: "B-222W", Lat: 30.9304, Lon: 121.8675, At: now, Alt: &alt, Speed: &speed, Track: &track}
	prev := p
	prev.At, prev.Lat, prev.Lon, prev.Speed = now.Add(-time.Minute), 30.8955, 121.8919, &before
	return classifyApproach(prev, p)
}

func TestAdaptiveArrival(t *testing.T) {
	now := time.Now()
	a := pudongArrival(now)
	if !a.final || !a.strong || a.airport.IATA != "PVG" || a.status(now.Add(time.Minute), true) != "Checking for landing" || a.status(now.Add(10*time.Minute), true) != "Likely landed" {
		t.Fatalf("unexpected approach: %+v", a)
	}
	p := intervals{}.sdkSettings()
	f := fr24Fallback{tracks: map[string]approach{"CSG2526": a}}
	for _, tc := range []struct{ seconds, want int }{{14, 0}, {15, 1}, {29, 0}, {30, 1}} {
		if len(f.pick(now.Add(time.Duration(tc.seconds)*time.Second), []string{"CSG2526"}, map[string]time.Time{"CSG2526": now}, p)) != tc.want {
			t.Fatalf("unexpected batch at %ds", tc.seconds)
		}
	}
	for minutes, seconds := range map[int]int{1: 15, 2: 30, 5: 60, 10: 300, 30: 600, 60: 1800, 360: 1800, 1439: 1800, 1440: 3600} {
		_, retry := a.timing(now.Add(time.Duration(minutes)*time.Minute), p)
		if retry != time.Duration(seconds)*time.Second {
			t.Fatalf("minute %d: %s", minutes, retry)
		}
	}
	p.Fixed = true
	if delay, retry := a.timing(now, p); delay != 2*time.Minute || retry != time.Minute {
		t.Fatal(delay, retry)
	}
	climb := a.last
	alt := 2100.
	climb.Alt, climb.At = &alt, now.Add(time.Minute)
	if classifyApproach(a.last, climb).final {
		t.Fatal("go-around still considered final")
	}
}

func TestRecoveryIdentity(t *testing.T) {
	now := time.Now()
	a := pudongArrival(now.Add(-10 * time.Minute))
	at, ground := now.Unix(), 1.
	row := fr.Flight{Entity: fr.Entity{Latitude: &a.airport.Lat, Longitude: &a.airport.Lon}, ICAO24Bit: "781EBC", OnGround: &ground, Time: &at}
	calls := 0
	fetch := func(q fr.FlightSearch) ([]*fr.Flight, error) {
		calls++
		if q.Registration == a.last.Reg {
			return nil, nil
		}
		if q.Bounds == "" {
			t.Fatal("unbounded query")
		}
		return []*fr.Flight{&row}, nil
	}
	if p, err := a.recover(now, fetch); err != nil || calls != 2 || p.Flight != a.last.Flight || p.Ground == nil || !*p.Ground {
		t.Fatal(p, err, calls)
	}
	row.Callsign = "CSG2527"
	if p, _ := a.recover(now, fetch); p.Hex != "" {
		t.Fatal("followed next flight")
	}
	row.Callsign, row.ICAO24Bit = "", "abcdef"
	if p, _ := a.recover(now, fetch); p.Hex != "" {
		t.Fatal("matched different aircraft")
	}
	calls = 0
	if _, err := a.recover(now.Add(20*time.Minute), fetch); err != nil || calls != 0 {
		t.Fatal("recovery continued after deadline")
	}
}
