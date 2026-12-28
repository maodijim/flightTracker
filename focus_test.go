package main

import (
	"context"
	"encoding/json"
	"net/http"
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
	if send("@ABC456") != 400 || send("@ABC123") != 204 || s.focusTargets(time.Now())["@ABC123"] != "abc123" || len(s.config.Flights) != 1 {
		t.Fatal("invalid temporary focus")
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
	if _, err = db.Exec(ctx, `CREATE TEMP TABLE request_usage(provider text PRIMARY KEY,day date,today int,month_count int)`); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `CREATE TEMP TABLE aircraft_metadata(mode_s text PRIMARY KEY,registration text,manufacturer text,type text,icao_type text,operator text,country text,operator_code text,updated_at timestamptz default now())`); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `CREATE TEMP TABLE retention AS SELECT 7 AS positions,7 AS events,0 AS archives,7 AS weather,7 AS radar;
		CREATE TEMP TABLE weather_history(observed timestamptz);
		CREATE TEMP TABLE radar_tiles(observed timestamptz);
		CREATE TEMP TABLE daily_traces(imported_at timestamptz)`); err != nil {
		t.Fatal(err)
	}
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
	old := Plane{Hex: "abcdef", Flight: "DAL335", At: now.Add(-48 * time.Hour), Lat: 37.6, Lon: -122.4}
	if _, err = db.Exec(ctx, saveBatch, []Plane{old}); err != nil {
		t.Fatal(err)
	}
	s.config.Flights = []string{"DAL335"}
	w := httptest.NewRecorder()
	s.state(w, httptest.NewRequest("GET", "/api/state", nil))
	var state struct {
		LastKnown map[string]Plane
		Planes    []Plane
	}
	if json.Unmarshal(w.Body.Bytes(), &state) != nil || state.LastKnown["DAL335"].Hex != old.Hex || len(state.Planes) != 0 {
		t.Fatal(w.Body.String())
	}
	mux := http.NewServeMux()
	registry := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"response":{"aircraft":{"mode_s":"ABCDEF","manufacturer":"Boeing","icao_type":"B739","registered_owner":"Delta Air Lines"}}}`))
	}))
	defer registry.Close()
	mux.HandleFunc("GET /api/aircraft/{hex}", s.metadataHandler(registry.URL+"/"))
	for i := 0; i < 3; i++ {
		if i == 1 {
			registry.Close()
		}
		if i == 2 {
			if _, err = db.Exec(ctx, `UPDATE aircraft_metadata SET updated_at=now()-interval '31 days'`); err != nil {
				t.Fatal(err)
			}
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/aircraft/abcdef", nil))
		var m map[string]any
		if json.Unmarshal(w.Body.Bytes(), &m) != nil || m["manufacturer"] != "Boeing" {
			t.Fatal(w.Body.String())
		}
	}
	mux.HandleFunc("GET /api/history", s.recordings)
	mux.HandleFunc("GET /api/history/{hex}", s.history)
	for path, count := range map[string]int{"?q=boeing": 1, "?q=delta": 1, "?q=B739": 1, "?q=dal335": 1, "?q=abcdef": 1, "/abcdef": 0, "/abcdef?days=7": 1} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/history"+path, nil))
		var rows []Plane
		if json.Unmarshal(w.Body.Bytes(), &rows) != nil || len(rows) != count {
			t.Fatal(path, w.Body.String())
		}
	}
	if _, err = db.Exec(ctx, `INSERT INTO daily_traces VALUES(now()-interval '30 days'); UPDATE retention SET positions=1;`+cleanupSQL); err != nil {
		t.Fatal(err)
	}
	var n, m int
	if err = db.QueryRow(ctx, `SELECT (SELECT count(*) FROM positions WHERE hex='abcdef'),(SELECT count(*) FROM daily_traces)`).Scan(&n, &m); err != nil || n != 0 || m != 1 {
		t.Fatal(err, n, m)
	}
	if _, err = db.Exec(ctx, `UPDATE retention SET archives=10;`+cleanupSQL); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRow(ctx, `SELECT count(*) FROM daily_traces`).Scan(&m); err != nil || m != 0 {
		t.Fatal(err, m)
	}
}
