package main

import (
	"context"
	"testing"
	"time"
)

func TestSmartCoverage(t *testing.T) {
	var s smartCache
	a := Area{Radius: 10}
	c := Config{Flights: []string{"ABC1"}, Areas: []Area{a}}
	calls := 0
	fetch := func(ctx context.Context, q Config) ([]Plane, error) {
		calls++
		switch calls {
		case 1:
			return nil, context.DeadlineExceeded
		case 2:
			return nil, nil
		}
		rows := []Plane{{Flight: "ABC1", Hex: "abc123", At: time.Now()}}
		recordArea(ctx, a, rows)
		return rows, nil
	}
	for range 4 {
		s.run(context.Background(), sourcePolicy{}, c, fetch)
	}
	if calls != 3 {
		t.Fatal(calls)
	}
	s.run(context.Background(), sourcePolicy{Strategy: "standard"}, c, fetch)
	if calls != 4 {
		t.Fatal(calls)
	}
	h := s.flights["ABC1"]
	h.since = h.fix.Add(-31 * time.Minute)
	h.at = h.fix.Add(-9 * time.Minute)
	s.flights["ABC1"] = h
	c.Areas = nil
	for _, strategy := range []string{"smart", "standard", "alternating"} {
		s.run(context.Background(), sourcePolicy{Strategy: strategy}, c, fetch)
	}
	if calls != 4 {
		t.Fatal("parked aircraft queried")
	}
	h.at = h.fix.Add(-10 * time.Minute)
	s.flights["ABC1"] = h
	s.run(context.Background(), sourcePolicy{}, c, fetch)
	if calls != 5 {
		t.Fatal("parked aircraft never retried")
	}
}
