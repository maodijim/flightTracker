package main

import (
	"testing"
	"time"
)

func TestRadarCoverageBoundaries(t *testing.T) {
	for _, lon := range []float64{0, 180, -180} {
		p := radarTarget{weatherPoint{0, lon}, 1}
		tiles := radarCoverage([]radarTarget{p, p}, 7)
		if len(tiles) != 4 {
			t.Fatalf("expected four unique tiles at %v, got %v", lon, tiles)
		}
		for _, tile := range tiles {
			if lon != 0 && tile.X != 0 && tile.X != 127 {
				t.Fatalf("invalid date line tile: %v", tile)
			}
		}
	}
}

func TestWeatherGuardLimits(t *testing.T) {
	p := defaultWeather
	if !p.valid() {
		t.Fatal("invalid defaults")
	}
	p.MaxTiles = 0
	if p.valid() {
		t.Fatal("accepted invalid cap")
	}
	var lane weatherLane
	minRetry := time.Now().Add(120 * time.Second)
	lane.backoff("120")
	if lane.blocked.Before(minRetry) {
		t.Fatal("ignored Retry-After")
	}
}
