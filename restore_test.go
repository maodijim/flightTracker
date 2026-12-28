package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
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
	t.Run("persistent backup token", func(t *testing.T) {
		t.Setenv("BACKUP_ADMIN_TOKEN", "")
		generated, err := backupToken(ctx, db, true)
		if err != nil || len(generated) != 64 {
			t.Fatal("token generation failed", err)
		}
		const override = "test-only-override-01234567890123456789"
		t.Setenv("BACKUP_ADMIN_TOKEN", override)
		if value, err := backupToken(ctx, db, true); err != nil || value != override {
			t.Fatal("override failed", err)
		}
		t.Setenv("BACKUP_ADMIN_TOKEN", "")
		for _, initialize := range []bool{false, true} {
			if value, err := backupToken(ctx, db, initialize); err != nil || value != generated {
				t.Fatal("generated token changed", err)
			}
		}
	})
	exec(`INSERT INTO tracker_config(id,settings) VALUES(true,'{"Areas":[{"Radius":5}],"Flights":[]}');
 INSERT INTO events(observed,payload) VALUES(now(),'{}');
 INSERT INTO positions VALUES('a',now(),'POINT(1 2)','{}');
 INSERT INTO weather_history VALUES(now(),'[1]');
 INSERT INTO radar_tiles(observed,zoom,x,y,png) VALUES(now(),7,1,2,'\x00ff');
 INSERT INTO daily_traces(hex,day,summaries,payload) VALUES('a',current_date,'[]','\x00ff')`)
	s := &server{db: db}
	t.Run("single connection available while writing pages", func(t *testing.T) {
		single := cfg.Copy()
		single.MaxConns = 1
		pool, err := pgxpool.NewWithConfig(ctx, single)
		if err != nil {
			t.Fatal(err)
		}
		defer pool.Close()
		exec(`INSERT INTO positions SELECT 'b',now()+i*interval '1 second','POINT(1 2)','{}' FROM generate_series(1,1024) i`)
		defer exec(`DELETE FROM positions WHERE hex='b'`)
		reader, writer := io.Pipe()
		defer reader.Close()
		job := new(backupJob)
		go func() {
			err := (&server{db: pool}).exportPages(ctx, writer, "SELECT hex,observed,point,aircraft FROM positions", job)
			writer.CloseWithError(err)
		}()
		if _, err := io.ReadFull(reader, make([]byte, 1)); err != nil {
			t.Fatal(err)
		}
		probe, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		if err := pool.Ping(probe); err != nil {
			t.Fatal(err)
		}
		if _, err := io.Copy(io.Discard, reader); err != nil {
			t.Fatal(err)
		}
		if job.written.Load() != 1025 {
			t.Fatal(job.written.Load())
		}
	})
	server := httptest.NewServer(http.HandlerFunc(s.backup))
	defer server.Close()
	export := func() []byte {
		res, err := server.Client().Post(server.URL, "application/x-www-form-urlencoded", nil)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != 200 || res.ContentLength != int64(len(data)) || res.Header.Get("Content-Type") != "application/zip" {
			t.Fatalf("download: %v, %v, %d bytes, %v", res.Status, res.Header, len(data), err)
		}
		return data
	}
	data := export()
	t.Run("optional encrypted credentials", func(t *testing.T) {
		const token = "test-token-012345678901234567890123456789"
		t.Setenv("BACKUP_ADMIN_TOKEN", token)
		exec(`UPDATE tracker_config SET adsb_key='test-secret'; UPDATE web_search SET token='test-search'`)
		r := httptest.NewRequest("POST", "/?credentials=1", nil)
		w := httptest.NewRecorder()
		s.backup(w, r)
		if w.Code != 403 {
			t.Fatal(w.Code)
		}
		r.Header.Set("Authorization", "Bearer "+token)
		w = httptest.NewRecorder()
		s.backup(w, r)
		if w.Code != 200 {
			t.Fatal(w.Code)
		}
		for _, item := range []struct {
			data      []byte
			encrypted bool
		}{{export(), false}, {w.Body.Bytes(), true}} {
			z, err := zip.NewReader(bytes.NewReader(item.data), int64(len(item.data)))
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, f := range z.File {
				if f.Name == credentialEntry {
					found = true
				}
				in, err := f.Open()
				if err != nil {
					t.Fatal(err)
				}
				b, err := io.ReadAll(in)
				in.Close()
				if err != nil || bytes.Contains(b, []byte("test-secret")) || bytes.Contains(b, []byte("test-search")) {
					t.Fatal(f.Name, err)
				}
			}
			if found != item.encrypted {
				t.Fatal("unexpected credential entry")
			}
		}
		exec(`UPDATE tracker_config SET adsb_key='other'`)
		r = httptest.NewRequest("POST", "/?include=credentials&mode=merge", bytes.NewReader(w.Body.Bytes()))
		r.Header.Set("Content-Type", "application/zip")
		r.Header.Set("Authorization", "Bearer "+token)
		out := httptest.NewRecorder()
		s.restoreBackup(out, r)
		if out.Code != 200 || s.adsbKey != "test-secret" {
			t.Fatal(out.Code)
		}
	})
	restore := func(mode string, want int) restoreCounts {
		t.Helper()
		r := httptest.NewRequest("POST", "/?include=settings&include=positions&include=events&include=daily_traces&include=metadata&include=weather_history&include=radar_tiles&mode="+mode, bytes.NewReader(data))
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
	exec(`DELETE FROM weather_history; DELETE FROM radar_tiles`)
	if got := restore("merge", 200); got.Imported != 8 || s.config.Areas[0].Radius != 5 {
		t.Fatal(got)
	}
	if got := restore("merge", 200); got.Skipped != 5 {
		t.Fatal(got)
	}
	if got := restore("replace", 200); got.Imported != 8 {
		t.Fatal(got)
	}
	var intact bool
	if err := db.QueryRow(ctx, `SELECT samples='[1]' AND png='\x00ff' FROM weather_history CROSS JOIN radar_tiles`).Scan(&intact); err != nil || !intact {
		t.Fatal("weather or radar payload changed", err)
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
