package main

import "testing"

func TestBackupWindow(t *testing.T) {
	const start = "2026-12-26T09:00:00+08:00"
	const end = "2026-12-27T00:00:00Z"
	for _, pair := range [][2]string{{start, ""}, {"", end}, {end, start}, {end, end}, {"invalid", end}} {
		if _, ok := parseBackupWindow(pair[0], pair[1]); ok {
			t.Fatalf("accepted %v", pair)
		}
	}
	full, ok := parseBackupWindow("", "")
	if !ok || full.filter("positions") != "" {
		t.Fatal("expected unrestricted backup")
	}
	v, ok := parseBackupWindow(start, end)
	if !ok || v.filter("tracker_config") != "" || v.filter("daily_traces") != " WHERE day BETWEEN '2026-12-26' AND '2026-12-26'" {
		t.Fatal("incorrect archive or configuration bounds")
	}
	for _, table := range []string{"positions", "events", "weather_history", "radar_tiles"} {
		if got := v.filter(table); got != " WHERE observed >= '2026-12-26T01:00:00Z' AND observed < '2026-12-27T00:00:00Z'" {
			t.Errorf("%s: %s", table, got)
		}
	}
}
