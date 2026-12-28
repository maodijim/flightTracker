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

func (s *server) restoreBackup(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	mode := q.Get("mode")
	selected := map[string]bool{}
	for _, group := range q["include"] {
		switch group {
		case "positions", "events", "daily_traces", "weather_history", "radar_tiles", "metadata", "settings", "credentials":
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
	case backupSlot <- struct{}{}:
		defer func() { <-backupSlot }()
	default:
		http.Error(w, "Restore in progress", 409)
		return
	}
	if selected["credentials"] && !credentialAccess(w, r) {
		return
	}
	deadline := time.Now().Add(backupTimeout)
	controller := http.NewResponseController(w)
	_ = controller.SetReadDeadline(deadline)
	_ = controller.SetWriteDeadline(deadline)
	ctx, cancel := context.WithDeadline(r.Context(), deadline)
	defer cancel()
	f, err := createArchiveTemp("flighttracker-")
	if err != nil {
		http.Error(w, "Temporary storage unavailable", 500)
		return
	}
	defer os.Remove(f.Name())
	defer f.Close()
	dst := temporaryWriter(f)
	if err := dst.check(max(0, r.ContentLength)); err != nil {
		if !storageError(w, err) {
			http.Error(w, "Cannot check temporary space", 500)
		}
		return
	}
	n, err := io.Copy(dst, r.Body)
	if err != nil {
		if !storageError(w, err) {
			http.Error(w, "Upload failed", 400)
		}
		return
	}
	z, err := zip.NewReader(f, n)
	if err != nil || len(z.File) < len(backupFiles)-2 || len(z.File) > len(backupFiles)+1 {
		http.Error(w, "Invalid backup", 400)
		return
	}
	files := map[string]*zip.File{}
	for _, entry := range z.File {
		if files[entry.Name] != nil {
			http.Error(w, "Invalid backup", 400)
			return
		}
		files[entry.Name] = entry
	}
	// Legacy ZIPs lack both weather files. Never clear those tables on replace.
	expected := len(backupFiles)
	if files["weather_history.csv"] == nil && files["radar_tiles.csv"] == nil {
		expected -= 2
		delete(selected, "weather_history")
		delete(selected, "radar_tiles")
	}
	if files[credentialEntry] != nil {
		expected++
	}
	if len(files) != expected || len(selected) == 0 {
		http.Error(w, "Invalid backup", 400)
		return
	}
	job := &restoreJob{token: r.Header.Get("X-Restore-ID")}
	for _, file := range backupFiles {
		if entry := files[file.name+".csv"]; entry != nil && selected[restoreGroup(file.name)] {
			job.total += entry.UncompressedSize64
		}
	}
	job.phase.Store("preparing")
	activeRestore.Store(job)
	defer activeRestore.Store(nil)
	result, err := s.restoreData(ctx, files, selected, mode == "replace", job)
	if err != nil {
		log.Printf("restore failed: %v", err)
		http.Error(w, "Cannot restore backup", 422)
		return
	}
	reply(w, result)
}

type restoreCounts struct{ Imported, Skipped int64 }

func (s *server) restoreData(ctx context.Context, files map[string]*zip.File, selected map[string]bool, replace bool, job *restoreJob) (restoreCounts, error) {
	var result restoreCounts
	// Follow the same lock order as configuration updates on one-connection pools.
	if selected["settings"] || selected["credentials"] {
		s.mu.Lock()
		defer s.mu.Unlock()
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return result, err
	}
	defer tx.Rollback(ctx)
	var pglite bool
	if err := tx.QueryRow(ctx, `SELECT version() LIKE '%PGlite%'`).Scan(&pglite); err != nil {
		return result, err
	}
	// Only identifiers from the export allowlist are interpolated into SQL.
	for _, file := range backupFiles {
		name, cols := file.name, file.columns
		entry := files[name+".csv"]
		if entry == nil && (name == "weather_history" || name == "radar_tiles") && files["weather_history.csv"] == nil && files["radar_tiles.csv"] == nil {
			continue
		}
		if entry == nil {
			return result, errors.New("missing backup file")
		}
		group := restoreGroup(name)
		if !selected[group] {
			continue
		}
		job.phase.Store(group)
		if pglite && group != "settings" && name != "events" {
			if replace {
				if _, err = tx.Exec(ctx, "DELETE FROM "+name); err != nil {
					return result, err
				}
			}
			n, inserted, err := job.insertBackupRows(ctx, tx, entry, name, cols, true, !replace)
			if err != nil {
				return result, err
			}
			result.Imported += inserted
			result.Skipped += n - inserted
			continue
		}
		stage := "restore_" + name
		if _, err = tx.Exec(ctx, "CREATE TEMP TABLE "+stage+" ON COMMIT DROP AS SELECT "+cols+" FROM "+name+" WITH NO DATA"); err != nil {
			return result, err
		}
		n, err := job.loadBackupRows(ctx, tx, entry, stage, cols, pglite)
		if err != nil {
			return result, err
		}
		if group == "settings" {
			if n != 1 {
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
		tag, err := tx.Exec(ctx, query)
		if err != nil {
			return result, err
		}
		result.Imported += tag.RowsAffected()
		result.Skipped += n - tag.RowsAffected()
	}
	var creds *savedCredentials
	if selected["credentials"] {
		job.phase.Store("credentials")
		creds, err = restoreCredentials(ctx, tx, files[credentialEntry])
		if err != nil {
			return result, err
		}
		result.Imported++
	}
	job.phase.Store("finalizing")
	if !selected["settings"] {
		if err = tx.Commit(ctx); err != nil {
			return result, err
		}
		s.applyCredentials(creds)
		return result, nil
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
	c.Revision = s.config.Revision + 1
	if _, err = tx.Exec(ctx, `UPDATE tracker_config SET settings=$1,polling=$2,source_rules=$3,adsb_auto=$4 WHERE id`, c, p, rules, auto); err != nil {
		return result, err
	}
	if err = tx.Commit(ctx); err != nil {
		return result, err
	}
	s.applyCredentials(creds)
	if auto {
		p.ADSB = s.adsbDefault()
	}
	s.polling, s.rules, s.adsbAuto = p, rules, auto
	s.applyTracking(c, newFlights(s.config, c))
	result.Imported += 3
	return result, nil
}
