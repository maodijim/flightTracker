package main

import (
	"context"
	"github.com/jackc/pgx/v5/pgxpool"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
)

func TestWebSchedule(t *testing.T) {
	v := checkInput{Number: "DL335", Flight: "DAL335", Date: "2026-12-18"}
	hits := []webHit{{Title: "DL335 2026-12-18 SFO-DTW", URL: "https://a.test"}, {Title: "DL335 2026-12-18 ATL-SLC", URL: "https://b.test"}}
	if matchHits(hits, v).Source != "" {
		t.Fatal("conflicting routes")
	}
	hits[1].Title = "DL335 2026-12-17 SFO-DTW"
	if matchHits(hits, v).Source != "" {
		t.Fatal("wrong date")
	}
}
func TestWebCache(t *testing.T) {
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
	_, err = db.Exec(ctx, `DISCARD TEMP;CREATE TEMP TABLE web_search(token text, cap int, used int, day date);INSERT INTO web_search VALUES('test',1,0,NULL);CREATE TEMP TABLE route_checks(leg text PRIMARY KEY,result jsonb,manual bool,checked timestamptz DEFAULT now())`)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Exec(ctx, "DISCARD TEMP")
	var n atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		w.Write([]byte(`{"web":{"results":[{"title":"DL335 2026-12-18 SFO-DTW","url":"https://one.test"},{"title":"DL 335 December 18, 2026 SFO → DTW","url":"https://two.test"}]}}`))
	}))
	defer api.Close()
	s := server{db: db}
	v := checkInput{Number: "DL335", Flight: "DAL335", Date: "2026-12-18"}
	for _, leg := range []string{"a", "a", "b"} {
		got, e := s.webRoute(ctx, api.URL, leg, v)
		if e != nil || (got.Source != "") == (leg == "b") {
			t.Fatal(leg, got, e)
		}
	}
	if n.Load() != 1 {
		t.Fatal(n.Load())
	}
}
