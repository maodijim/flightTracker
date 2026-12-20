package main

import (
	"context"
	"github.com/jackc/pgx/v5/pgxpool"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestGroundFallbackSchedule(t *testing.T) {
	now := time.Now()
	ground := true
	s := server{config: Config{Flights: []string{"PARKED", "LOST"}}, polling: intervals{ADSB: 90},
		rules: policies{"adsb.lol": {Mode: "fallback", Delay: 120}},
		seen:  map[string]time.Time{"PARKED": now.Add(-time.Hour), "LOST": now.Add(-time.Hour)}}
	s.fallback.tracks = map[string]approach{"PARKED": {last: Plane{Ground: &ground}}}
	s.dueSources(now, false)
	plan := s.plan(now, false)
	for _, flights := range [][]string{plan.flights[0], plan.query(0, s.config).Flights} {
		if len(flights) != 1 || flights[0] != "LOST" {
			t.Fatal(flights)
		}
	}
}

func TestRulesSchedule(t *testing.T) {
	now := time.Now()
	c := Config{Flights: []string{"NEW", "OLD"}, Areas: []Area{{Radius: 20}}}
	s := server{config: c, polling: intervals{Fi: 20, ADSB: 90}, rules: policies{fiName: {Mode: "all", Area: 120}, "adsb.lol": {Mode: "fallback", Delay: 120}}, seen: map[string]time.Time{"NEW": now, "OLD": now.Add(-3 * time.Minute)}}
	if got := s.dueSources(now, false); got != fiSource|adsbSource {
		t.Fatal(got)
	}
	p := s.plan(now, false)
	if q := p.query(0, c); len(q.Areas) != 0 || len(q.Flights) != 1 || q.Flights[0] != "OLD" {
		t.Fatal(q)
	}
	if q := s.plan(now, true).query(0, c); len(q.Flights) != 0 {
		t.Fatal("immediate fallback")
	}
	s.busy = 0
	later := now.Add(20 * time.Second)
	s.dueSources(later, false)
	if q := s.plan(later, false).query(4, c); len(q.Areas) != 0 || len(q.Flights) != 2 {
		t.Fatal(q)
	}
	for _, mode := range []string{"disabled", "area"} {
		s.rules[fiName] = sourcePolicy{Mode: mode}
		if q := s.plan(now, true).query(4, c); len(q.Flights)+len(q.Areas) > 0 {
			t.Fatal(q)
		}
	}
	a := []Area{{Lat: 37, Lon: -122, Radius: 30}, {Lat: 37.1, Lon: -122, Radius: 10}, {Lat: 37.5, Lon: -122, Radius: 30}, {Lat: 40, Lon: -122, Radius: 10}}
	if len(compactAreas(a)) != 3 || len(mergedAreas(compactAreas(a))) != 2 {
		t.Fatal(a)
	}
}

func TestRequestQuota(t *testing.T) {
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
	if _, err = db.Exec(ctx, `DISCARD TEMP; CREATE TEMP TABLE request_usage(provider text PRIMARY KEY,day date,today int,month_count int);CREATE TEMP TABLE tracker_config(id bool,polling jsonb,adsb_auto bool,source_rules jsonb);INSERT INTO tracker_config(id) VALUES(true)`); err != nil {
		t.Fatal(err)
	}
	defer db.Exec(ctx, `DISCARD TEMP`)
	s := server{db: db}
	w := httptest.NewRecorder()
	s.setPolling(w, httptest.NewRequest("PUT", "/api/polling", strings.NewReader(`{"adsb":180,"fi":20,"airplanes":12,"opensky":24,"exchange":30,"rules":{"adsb.fi":{"mode":"all","delay":120,"area":90,"daily":2,"monthly":3}}}`)))
	if w.Code != 200 || s.policy(4).Area != 90 {
		t.Fatal(w.Code, w.Body.String())
	}
	ctx = context.WithValue(ctx, meterKey{}, &s)
	for i := 0; i < 2; i++ {
		if err := reserve(ctx, fiName); err != nil {
			t.Fatal(err)
		}
	}
	if reserve(ctx, fiName) != errQuota {
		t.Fatal("daily limit")
	}
	s.rules[fiName] = sourcePolicy{Mode: "all", Monthly: 3}
	if reserve(ctx, fiName) != nil || reserve(ctx, fiName) != errQuota {
		t.Fatal("monthly limit")
	}
	n, err := s.usage(ctx)
	if err != nil || n[fiName] != (usage{3, 3}) {
		t.Fatal(n, err)
	}
	if _, err = db.Exec(ctx, `UPDATE request_usage SET day='2000-01-01'`); err != nil {
		t.Fatal(err)
	}
	if err := reserve(ctx, fiName); err != nil {
		t.Fatal(err)
	}
	n, err = s.usage(ctx)
	if err != nil || n[fiName] != (usage{1, 1}) {
		t.Fatal(n, err)
	}
}
