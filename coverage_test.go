package main

import (
	"testing"
	"time"
)

func TestCoverageSampling(t *testing.T) {
	var h areaHistory
	now := time.Now()
	a := Area{Radius: 10}
	r := new(server).policy(4)
	due := func() bool { return h.due(now, r, time.Second) }
	old := now.Add(-2 * time.Minute)
	var rows []Plane
	for _, id := range []string{"abc001", "abc002", "abc003", "abc004", "abc005"} {
		rows = append(rows, Plane{Hex: id, At: old})
	}
	h.observe(old, a, r.provider, rows)
	rows[0].At = now
	rows[1].At = now
	h.observe(now, a, "other", append(rows, rows[0], Plane{Hex: "def000", At: now, Lat: 10}))
	if !due() {
		t.Fatal("two of five should trigger backup")
	}
	r.provider = fr24Name
	if due() {
		t.Fatal("paid sampling without opt-in")
	}
	r.PaidBackup = true
	if !due() {
		t.Fatal("paid sampling opt-in ignored")
	}
	r.provider = fiName
	rows[2].At = now
	h.observe(now, a, "other", rows)
	if due() {
		t.Fatal("60 percent should suppress backup")
	}
	h.sampled[fiName] = now.Add(-11 * time.Minute)
	if !due() {
		t.Fatal("periodic sampling missed")
	}
	h.observe(now, a, fiName, rows)
	if due() {
		t.Fatal("duplicate provider sample")
	}
	now = now.Add(16 * time.Second)
	if !due() {
		t.Fatal("area window expired")
	}
}
