package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestRestoreRoundTrip(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("requires PostGIS")
	}
	ctx := t.Context()
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	ns := fmt.Sprintf("restore_test_%d", time.Now().UnixNano())
	cfg.ConnConfig.RuntimeParams["search_path"] = ns + ",public"
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	exec := func(sql string) {
		t.Helper()
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	exec("CREATE SCHEMA " + ns)
	defer exec("DROP SCHEMA " + ns + " CASCADE")
	exec(schema)
	exec(`INSERT INTO tracker_config(id,settings) VALUES(true,'{"Areas":[{"Radius":5}],"Flights":[]}');
 INSERT INTO events(observed,payload) VALUES(now(),'{}');
 INSERT INTO positions VALUES('a',now(),'POINT(1 2)','{}');
 INSERT INTO daily_traces(hex,day,summaries,payload) VALUES('a',current_date,'[]','\x00ff')`)
	s := &server{db: db}
	export := func() []byte {
		w := httptest.NewRecorder()
		s.backup(w, httptest.NewRequest("POST", "/", nil))
		return w.Body.Bytes()
	}
	data := export()
	restore := func(mode string, want int) restoreCounts {
		t.Helper()
		r := httptest.NewRequest("POST", "/?include=settings&include=positions&include=events&include=daily_traces&include=metadata&mode="+mode, bytes.NewReader(data))
		r.Header.Set("Content-Type", "application/zip")
		w := httptest.NewRecorder()
		s.restoreBackup(w, r)
		if w.Code != want {
			t.Fatalf("status %d: %s", w.Code, w.Body)
		}
		var counts restoreCounts
		if want == 200 {
			if err := json.Unmarshal(w.Body.Bytes(), &counts); err != nil {
				t.Fatal(err)
			}
		}
		return counts
	}
	exec(`DELETE FROM events; DELETE FROM positions; DELETE FROM daily_traces; UPDATE tracker_config SET adsb_key='keep'`)
	if got := restore("merge", 200); got.Imported != 6 || s.config.Areas[0].Radius != 5 {
		t.Fatal(got)
	}
	if got := restore("merge", 200); got.Skipped != 3 {
		t.Fatal(got)
	}
	if got := restore("replace", 200); got.Imported != 6 {
		t.Fatal(got)
	}
	exec(`UPDATE tracker_config SET settings='{}'`)
	data = export()
	exec(`INSERT INTO events(observed,payload) VALUES(now(),'{}')`)
	restore("replace", 422)
	var ok bool
	if err := db.QueryRow(ctx, `SELECT adsb_key='keep' AND (SELECT count(*) FROM events)=2 FROM tracker_config`).Scan(&ok); err != nil || !ok {
		t.Fatal("rollback or credential preservation failed", err)
	}
}
