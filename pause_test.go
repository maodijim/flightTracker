package main

import (
	"slices"
	"testing"
)

func TestPauseResume(t *testing.T) {
	c := Config{Flights: []string{"ABC123", "ABC456"}, Areas: []Area{{Radius: 10}}}
	p := c
	p.Paused = []string{"ABC123"}
	if err := p.validate(); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(p.activeFlights(), []string{"ABC456"}) || len(newFlights(c, p)) != 0 {
		t.Fatal("pause should only exclude ABC123")
	}
	if !slices.Equal(newFlights(p, c), p.Paused) {
		t.Fatal("resume should restart lookup for ABC123")
	}
}
