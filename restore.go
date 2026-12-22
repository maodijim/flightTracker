package main

import (
	"archive/zip"
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
)

var restoreSlot = make(chan struct{}, 1)

func (s *server) restoreBackup(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	mode := q.Get("mode")
	selected := map[string]bool{}
	for _, group := range q["include"] {
		switch group {
		case "positions", "events", "daily_traces", "metadata", "settings":
			selected[group] = true
		default:
			http.Error(w, "Unknown selection", 400)
			return
		}
	}
	if len(selected) == 0 || (mode != "merge" && mode != "replace") || r.Header.Get("Content-Type") != "application/zip" {
		http.Error(w, "Invalid restore request", 400)
		return
	}
	select {
	case restoreSlot <- struct{}{}:
		defer func() { <-restoreSlot }()
	default:
		http.Error(w, "Restore in progress", 409)
		return
	}
	deadline := time.Now().Add(time.Hour)
	controller := http.NewResponseController(w)
	_ = controller.SetReadDeadline(deadline)
	_ = controller.SetWriteDeadline(deadline)
	ctx, cancel := context.WithDeadline(r.Context(), deadline)
	defer cancel()
	f, err := os.CreateTemp("", "flighttracker-*.zip")
	if err != nil {
		http.Error(w, "Temporary storage unavailable", 500)
		return
	}
	defer os.Remove(f.Name())
	defer f.Close()
	n, err := io.Copy(f, http.MaxBytesReader(w, r.Body, 4<<30))
	if err != nil {
		http.Error(w, "Upload failed (4 GiB limit)", 400)
		return
	}
	z, err := zip.NewReader(f, n)
	if err != nil || len(z.File) != len(backupFiles) {
		http.Error(w, "Invalid backup", 400)
		return
	}
	files := map[string]*zip.File{}
	remaining := uint64(32 << 30)
	for _, entry := range z.File {
		if entry.UncompressedSize64 > remaining || files[entry.Name] != nil {
			http.Error(w, "Invalid backup", 400)
			return
		}
		remaining -= entry.UncompressedSize64
		files[entry.Name] = entry
	}
	result, err := s.restoreData(ctx, files, selected, mode == "replace")
	if err != nil {
		log.Printf("restore failed: %v", err)
		http.Error(w, "Cannot restore backup", 422)
		return
	}
	reply(w, result)
}

type restoreCounts struct{ Imported, Skipped int64 }

func (s *server) restoreData(ctx context.Context, files map[string]*zip.File, selected map[string]bool, replace bool) (restoreCounts, error) {
	var result restoreCounts
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return result, err
	}
	defer tx.Rollback(ctx)
	// Only identifiers from the export allowlist are interpolated into SQL.
	for _, file := range backupFiles {
		name, cols := file.name, file.columns
		entry := files[name+".csv"]
		if entry == nil {
			return result, errors.New("missing backup file")
		}
		group := name
		switch name {
		case "tracker_config", "retention", "web_search":
			group = "settings"
		case "aircraft_metadata", "route_checks":
			group = "metadata"
		}
		if !selected[group] {
			continue
		}
		stage := "restore_" + name
		if _, err = tx.Exec(ctx, "CREATE TEMP TABLE "+stage+" ON COMMIT DROP AS SELECT "+cols+" FROM "+name+" WITH NO DATA"); err != nil {
			return result, err
		}
		reader, err := entry.Open()
		if err != nil {
			return result, err
		}
		tag, err := tx.Conn().PgConn().CopyFrom(ctx, reader, "COPY "+stage+" FROM STDIN WITH (FORMAT csv, HEADER MATCH)")
		reader.Close()
		if err != nil {
			return result, err
		}
		if group == "settings" {
			if tag.RowsAffected() != 1 {
				return result, errors.New("invalid settings count")
			}
			continue
		}
		if replace || name == "events" {
			if _, err = tx.Exec(ctx, "LOCK TABLE "+name+" IN SHARE ROW EXCLUSIVE MODE"); err != nil {
				return result, err
			}
		}
		if replace {
			if _, err = tx.Exec(ctx, "DELETE FROM "+name); err != nil {
				return result, err
			}
		}
		// Generate local IDs so unrelated backups cannot collide with local sequences.
		cols = strings.TrimPrefix(cols, "id,")
		query := "INSERT INTO " + name + " (" + cols + ") SELECT " + cols + " FROM " + stage + " b"
		if name == "events" && !replace {
			query += " WHERE NOT EXISTS (SELECT 1 FROM events e WHERE e.observed=b.observed AND e.payload=b.payload)"
		}
		if !replace {
			query += " ON CONFLICT DO NOTHING"
		}
		inserted, err := tx.Exec(ctx, query)
		if err != nil {
			return result, err
		}
		result.Imported += inserted.RowsAffected()
		result.Skipped += tag.RowsAffected() - inserted.RowsAffected()
	}
	if !selected["settings"] {
		return result, tx.Commit(ctx)
	}
	var c Config
	var p intervals
	var rules policies
	var auto bool
	err = tx.QueryRow(ctx, `SELECT settings,polling,source_rules,adsb_auto FROM restore_tracker_config WHERE id`).Scan(&c, &p, &rules, &auto)
	if p.Exchange == 0 {
		p.Exchange = 30
	}
	if err != nil || c.validate() != nil || !p.valid() || !rules.valid() {
		return result, errors.New("invalid tracking settings")
	}
	for _, query := range []string{
		`UPDATE retention SET positions=b.positions,events=b.events,archives=b.archives FROM restore_retention b WHERE b.id`,
		`UPDATE web_search SET cap=b.cap FROM restore_web_search b WHERE b.id AND b.cap>=0`,
	} {
		tag, err := tx.Exec(ctx, query)
		if err != nil || tag.RowsAffected() != 1 {
			return result, errors.New("invalid retention or search settings")
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	c.Revision = s.config.Revision + 1
	if _, err = tx.Exec(ctx, `UPDATE tracker_config SET settings=$1,polling=$2,source_rules=$3,adsb_auto=$4 WHERE id`, c, p, rules, auto); err != nil {
		return result, err
	}
	if err = tx.Commit(ctx); err != nil {
		return result, err
	}
	if auto {
		p.ADSB = s.adsbDefault()
	}
	s.polling, s.rules, s.adsbAuto = p, rules, auto
	s.applyTracking(c, newFlights(s.config, c))
	result.Imported += 3
	return result, nil
}
