package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestFocusLease(t *testing.T) {
	s := server{config: Config{Flights: []string{"EVA802"}}}
	send := func(flight string) int {
		w := httptest.NewRecorder()
		s.focus(w, httptest.NewRequest("POST", "/api/focus", strings.NewReader(`{"Tab":"test-tab","Hex":"abc123","Flight":"`+flight+`"}`)))
		return w.Code
	}
	if send("CPA100") != 400 || send("EVA802") != 204 || s.focusTargets(time.Now())["EVA802"] != "abc123" {
		t.Fatal("invalid focus registration")
	}
	if len(s.focusTargets(time.Now().Add(time.Minute))) != 0 || send("") != 204 || len(s.focused) != 0 {
		t.Fatal("focus not released")
	}
	if !coversFocus([]Area{{Lat: 1, Lon: 1, Radius: 35}}, Plane{Lat: 1, Lon: 1}) || coversFocus([]Area{{Lat: 1, Lon: 1, Radius: 35}}, Plane{Lat: 1.4, Lon: 1}) {
		t.Fatal("coverage mismatch")
	}
}

func TestFocusArea(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set TEST_DATABASE_URL")
	}
	ctx := context.Background()
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 1
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(ctx, `DISCARD TEMP`); err != nil {
		t.Fatal(err)
	}
	defer db.Exec(ctx, `DISCARD TEMP`)
	_, err = db.Exec(ctx, `CREATE EXTENSION IF NOT EXISTS postgis; CREATE TEMP TABLE positions(hex text,observed timestamptz,point geography(Point,4326),aircraft jsonb,PRIMARY KEY(hex,observed)); CREATE TEMP TABLE events(id bigserial,observed timestamptz,payload jsonb)`)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	c := Config{Areas: []Area{{Lat: 22, Lon: 113, Radius: 35}}, Flights: []string{"EVA802"}}
	s := server{config: c, db: db, focused: map[string]focusLease{"test-tab": {"EVA802", "abc123", now.Add(time.Minute)}}}
	rows := []Plane{{Hex: "abc123", Flight: "EVA802", Lat: 35, Lon: 120, At: now}, {Hex: "abc456", Lat: 35.1, Lon: 120, At: now}, {Hex: "abc789", Lat: 36, Lon: 120, At: now}}
	if _, err = db.Exec(ctx, saveBatch, rows); err != nil {
		t.Fatal(err)
	}
	expanded := s.includeFocus(c, s.focusTargets(now))
	if len(expanded.Areas) != 2 || expanded.Areas[0].Lat != 35 || len(s.config.Areas) != 1 {
		t.Fatal(expanded)
	}
	for tab, want := range map[string]int{"test-tab": 2, "other-tab": 1} {
		w := httptest.NewRecorder()
		s.state(w, httptest.NewRequest("GET", "/api/state?tab="+tab, nil))
		var result struct{ Planes []Plane }
		if json.Unmarshal(w.Body.Bytes(), &result) != nil || len(result.Planes) != want {
			t.Fatal(w.Body.String())
		}
	}
}
