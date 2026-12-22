package main

import "testing"

func TestMarkerSeconds(t *testing.T) {
	p := intervals{ADSB: 300, Fi: 30, OpenSky: 180}
	status := map[string]string{"adsb.lol": "Online", fiName: "Disabled"}
	if got := p.markerSeconds(status, "Online", nil, nil); got != 180 {
		t.Fatalf("shortest online interval: %d", got)
	}
	status[fiName] = "Online"
	if got := p.markerSeconds(status, "Online", nil, nil); got != 120 {
		t.Fatalf("two minute minimum: %d", got)
	}
	if got := p.markerSeconds(nil, "Offline", nil, nil); got != 120 {
		t.Fatalf("offline fallback: %d", got)
	}
}
