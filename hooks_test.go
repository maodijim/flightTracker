package main

import (
	"context"
	"encoding/json"
	"github.com/jackc/pgx/v5/pgxpool"
	"net/http"
	"os"
	"testing"
	"time"
)

type fakeHookTransport func(*http.Request) (*http.Response, error)

func (f fakeHookTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestRecoveredHooks(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip()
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
	_, err = db.Exec(ctx, `DISCARD TEMP;CREATE EXTENSION IF NOT EXISTS postgis;CREATE TEMP TABLE positions(hex text,observed timestamptz,point geography(Point,4326),aircraft jsonb,PRIMARY KEY(hex,observed));CREATE TEMP TABLE events(id bigserial primary key,observed timestamptz,payload jsonb);CREATE TEMP TABLE tracker_config(settings jsonb);INSERT INTO tracker_config VALUES('{"Flights":["DAL335"],"Areas":[]}');CREATE TEMP TABLE alert_hooks(channel text primary key,secret text,chat text);CREATE TEMP TABLE alert_queue(event_id bigint,channel text,due timestamptz default now(),attempts int default 0);INSERT INTO alert_hooks VALUES('telegram','123:abc','-123'),('slack','https://hooks.slack.com/services/a/b/c',''),('discord','https://discord.com/api/webhooks/123/xyz','')`)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Exec(ctx, "DISCARD TEMP")
	now := time.Now()
	for _, v := range []struct {
		offset int
		ground bool
		flight string
		want   int64
	}{{0, false, "DAL335", 0}, {600, true, "", 3}, {620, true, "DAL335", 0}, {640, false, "DAL335", 3}, {960, true, "DAL111", 0}, {970, false, "DAL111", 0}, {3000, true, "DAL111", 0}} {
		p := Plane{Hex: "abcdef", Flight: v.flight, At: now.Add(time.Duration(v.offset) * time.Second), Ground: &v.ground}
		res, e := db.Exec(ctx, enqueueBatch, []Plane{p})
		if e != nil || res.RowsAffected() != v.want {
			t.Fatal(v, res, e)
		}
	}
	var n int
	if err = db.QueryRow(ctx, `SELECT count(*) FROM events WHERE (payload->>'Recovered')::bool`).Scan(&n); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	old := hookClient
	defer func() { hookClient = old }()
	seen := map[string]int{}
	hookClient = &http.Client{Transport: fakeHookTransport(func(r *http.Request) (*http.Response, error) {
		var body map[string]any
		if json.NewDecoder(r.Body).Decode(&body) != nil || body["text"] == nil && body["content"] == nil {
			t.Error("invalid body")
		}
		seen[r.URL.Host]++
		return &http.Response{StatusCode: 200, Body: http.NoBody}, nil
	})}
	s := server{db: db}
	for range 6 {
		if err = s.deliverNext(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if len(seen) != 3 {
		t.Fatal(seen)
	}
}
