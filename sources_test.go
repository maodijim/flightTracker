package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestDecodeAndMerge(t *testing.T) {
	now := time.Unix(1750000000, 0)
	a, err := decode(strings.NewReader(`{"now":1750000000000,"ac":[
 {"hex":"ABCD12","flight":" cpa100 ","lat":0,"lon":10,"alt_baro":"ground","seen_pos":3},
 {"hex":"123456","lat":5,"lon":10,"seen_pos":61}, {"hex":"111111"}]}`), "adsb.lol", now)
	if err != nil || len(a) != 1 || !*a[0].Ground || a[0].Hex != "abcd12" {
		t.Fatal(a, err)
	}
	b, err := decode(strings.NewReader(`{"now":1750000000,"ac":[{"hex":"abcd12","lat":1,"lon":10,"alt_baro":0}]}`), "Airplanes.live", now)
	if err != nil || len(b) != 1 || *b[0].Ground {
		t.Fatal(b, err)
	}
	for _, pair := range [][]Plane{{a[0], b[0]}, {b[0], a[0]}} {
		all := map[string]Plane{}
		merge(all, pair[0])
		merge(all, pair[1])
		p := all["abcd12"]
		if len(all) != 1 || p.Lat != 1 || p.Flight != "CPA100" || p.Source != "adsb.lol + Airplanes.live" {
			t.Fatal(all)
		}
	}
}

func TestProviderKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "example" || r.URL.Path != "/callsign/CPA100" {
			http.Error(w, "invalid", 403)
			return
		}
		w.Write([]byte(`{"ac":[]}`))
	}))
	defer srv.Close()
	for _, key := range []string{"example", ""} {
		_, err := (provider{"Airplanes.live", srv.URL + "/", key}).fetch("callsign/CPA100")
		if (err != nil) != (key == "") {
			t.Fatal(key, err)
		}
	}
}

func TestEvents(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set TEST_DATABASE_URL to test PostGIS")
	}
	ctx := context.Background()
	db, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(ctx)
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `CREATE EXTENSION IF NOT EXISTS postgis; SET LOCAL search_path=pg_temp,public; CREATE TEMP TABLE positions(hex text,observed timestamptz,point geography(Point,4326),aircraft jsonb,PRIMARY KEY(hex,observed)); CREATE TEMP TABLE events(observed timestamptz,payload jsonb)`); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, v := range []struct {
		offset int
		ground bool
		count  int64
	}{{0, true, 0}, {12, false, 1}, {12, false, 0}, {24, false, 0}, {36, true, 1}, {150, false, 0}} {
		p := Plane{Hex: "abcdef", Ground: &v.ground, At: now.Add(time.Duration(v.offset) * time.Second)}
		res, err := tx.Exec(ctx, saveBatch, []Plane{p})
		if err != nil || res.RowsAffected() != v.count {
			t.Fatal(v, res, err)
		}
	}
}
