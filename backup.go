package main

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
)

// Explicit projections keep new credential columns out of browser downloads.
var backupFiles = []struct{ name, columns string }{
	{"tracker_config", "id,settings,source_rules,polling,adsb_auto"},
	{"retention", "id,positions,events,archives"},
	{"request_usage", "provider,day,today,month_count"},
	{"web_search", "id,cap,used,day"},
	{"route_checks", "leg,result,manual,checked"},
	{"aircraft_metadata", "mode_s,registration,manufacturer,type,icao_type,operator,country,operator_code,updated_at"},
	{"events", "id,observed,payload"},
	{"positions", "hex,observed,point,aircraft"},
	{"weather_history", "observed,samples"},
	{"radar_tiles", "observed,zoom,x,y,png"},
	{"daily_traces", "id,hex,day,summaries,payload,imported_at"},
}

func writeBackup(dst io.Writer, copyCSV func(io.Writer, string) error, secrets ...[]byte) error {
	z := zip.NewWriter(dst)
	if len(secrets) > 0 && len(secrets[0]) > 0 {
		entry, err := z.Create(credentialEntry)
		if err != nil {
			return err
		}
		if _, err = entry.Write(secrets[0]); err != nil {
			return err
		}
	}
	for _, file := range backupFiles {
		entry, err := z.Create(file.name + ".csv")
		if err != nil {
			return err
		}
		if _, err := io.WriteString(entry, file.columns+"\n"); err != nil {
			return err
		}
		if err := copyCSV(entry, "SELECT "+file.columns+" FROM "+file.name); err != nil {
			return fmt.Errorf("%s: %w", file.name, err)
		}
	}
	return z.Close()
}

var backupSlot = make(chan struct{}, 1)

type backupJob struct {
	window         backupWindow
	credentials    bool
	result         atomic.Pointer[backupResult]
	estimate       atomic.Int64
	token          string
	total, written atomic.Int64
}

type backupResult struct {
	URL   string `json:"url,omitempty"`
	Name  string `json:"name,omitempty"`
	Error int    `json:"error,omitempty"`
}

var activeBackup atomic.Pointer[backupJob]

func backupProgress(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	job := activeBackup.Load()
	if job == nil || job.token == "" || job.token != r.URL.Query().Get("download") {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if result := job.result.Load(); result != nil {
		if result.URL != "" {
			downloads.Lock()
			valid := downloads.current != nil && downloads.current.url() == result.URL
			downloads.Unlock()
			if !valid {
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		reply(w, result)
		return
	}
	reply(w, map[string]int64{"total": job.total.Load(), "written": job.written.Load(), "estimatedBytes": job.estimate.Load()})
}

type backupWindow struct{ start, end time.Time }

func parseBackupWindow(start, end string) (backupWindow, bool) {
	if start == "" && end == "" {
		return backupWindow{}, true
	}
	a, ea := time.Parse(time.RFC3339, start)
	b, eb := time.Parse(time.RFC3339, end)
	a, b = a.UTC(), b.UTC()
	return backupWindow{a, b}, ea == nil && eb == nil && a.Year() > 0 && b.Year() <= 9999 && a.Before(b)
}

func (v backupWindow) filter(table string) string {
	if v.end.IsZero() {
		return ""
	}
	// Only formatted UTC timestamps, never raw request values, enter SQL.
	switch table {
	case "positions", "events", "weather_history", "radar_tiles":
		return fmt.Sprintf(" WHERE observed >= '%s' AND observed < '%s'", v.start.Format(time.RFC3339Nano), v.end.Format(time.RFC3339Nano))
	case "daily_traces":
		return fmt.Sprintf(" WHERE day BETWEEN '%s' AND '%s'", v.start.Format(time.DateOnly), v.end.Add(-time.Nanosecond).Format(time.DateOnly))
	}
	return ""
}

func (v backupWindow) filename(at time.Time) string {
	const layout = "20060102T150405Z"
	prefix := "flighttracker-"
	if !v.end.IsZero() {
		prefix += "partial-" + v.start.Format(layout) + "-to-" + v.end.Format(layout) + "-"
	}
	return prefix + at.UTC().Format(layout) + ".zip"
}

func (s *server) backup(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	window, ok := parseBackupWindow(q.Get("start"), q.Get("end"))
	if !ok {
		http.Error(w, "Provide both RFC3339 timestamps with start before end", 400)
		return
	}
	credentials := r.URL.Query().Get("credentials") == "1"
	if credentials && !credentialAccess(w, r) {
		return
	}
	async := r.URL.Query().Get("prepare") == "async"
	token := r.URL.Query().Get("download")
	if async && (len(token) != 32 || strings.Trim(token, "0123456789abcdef") != "") {
		http.Error(w, "Invalid job identifier", 400)
		return
	}
	select {
	case backupSlot <- struct{}{}:
	default:
		http.Error(w, "Backup already in progress", http.StatusConflict)
		return
	}
	downloads.Lock()
	if old := downloads.current; old != nil {
		old.retire()
	}
	downloads.Unlock()
	job := &backupJob{token: token, credentials: credentials, window: window}
	activeBackup.Store(job)
	if async {
		go s.packBackup(job)
		w.WriteHeader(http.StatusAccepted)
		return
	}
	defer func() { <-backupSlot }()
	defer activeBackup.Store(nil)
	deadline := time.Now().Add(backupTimeout)
	_ = http.NewResponseController(w).SetWriteDeadline(deadline)
	ctx, cancel := context.WithDeadline(r.Context(), deadline)
	defer cancel()
	f, err := createArchiveTemp("flighttracker-export-")
	if err != nil {
		log.Printf("backup storage: %v", err)
		http.Error(w, "Backup temporary storage unavailable", http.StatusInsufficientStorage)
		return
	}
	defer os.Remove(f.Name())
	defer func() {
		if f != nil {
			f.Close()
		}
	}()
	started := time.Now().UTC()
	if err := s.exportSnapshot(ctx, temporaryWriter(f), job); err != nil {
		log.Printf("backup generation: %v", err)
		if storageError(w, err) {
			return
		}
		http.Error(w, "Backup failed. Check server logs and temporary disk space.", http.StatusInternalServerError)
		return
	}
	name := window.filename(started)
	if r.URL.Query().Get("prepare") == "1" {
		url, err := publishBackup(f, name)
		if err != nil {
			http.Error(w, "Cannot prepare download", 500)
			return
		}
		f = nil // The download handler now owns the open file.
		w.Header().Set("Cache-Control", "no-store")
		reply(w, map[string]string{"url": url, "name": name})
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	// Signal the native download without buffering a multi-GB ZIP in JavaScript.
	if token := r.URL.Query().Get("download"); len(token) == 32 && strings.Trim(token, "0123456789abcdef") == "" {
		http.SetCookie(w, &http.Cookie{Name: "backupReady", Value: token, Path: "/", MaxAge: 120, SameSite: http.SameSiteStrictMode})
	}
	http.ServeContent(w, r, name, started, f)
}

// A browser disconnect only stops progress polling. The worker owns the slot
// and publishes an immutable result for the browser that started this job.
func (s *server) packBackup(job *backupJob) {
	defer func() { <-backupSlot }()
	ctx, cancel := context.WithTimeout(context.Background(), backupTimeout)
	defer cancel()
	result := &backupResult{Error: 500}
	defer job.result.Store(result)
	f, err := createArchiveTemp("flighttracker-export-")
	if err != nil {
		log.Printf("backup storage: %v", err)
		result.Error = 507
		return
	}
	defer os.Remove(f.Name())
	name := job.window.filename(time.Now())
	err = s.exportSnapshot(ctx, temporaryWriter(f), job)
	if err == nil {
		result.URL, err = publishBackup(f, name)
		if err == nil {
			result.Name = name
			result.Error = 0
			return
		}
	}
	f.Close()
	log.Printf("backup generation: %v", err)
	switch {
	case errors.Is(err, errBackupSpace), errors.Is(err, syscall.ENOSPC):
		result.Error = 507
	}
}

func (s *server) exportSnapshot(ctx context.Context, dst *backupWriter, job *backupJob) error {
	var db interface {
		QueryRow(context.Context, string, ...any) pgx.Row
	} = s.db
	var tx pgx.Tx
	if s.db.Config().MaxConns > 1 {
		var err error
		tx, err = s.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
		if err != nil {
			return err
		}
		defer tx.Rollback(ctx)
		db = tx
	}
	// Include TOAST storage, exclude indexes. Compression and CSV expansion vary,
	// so budget 25% extra and continue checking actual space throughout the write.
	var sizes []string
	for _, file := range backupFiles {
		if filter := job.window.filter(file.name); filter != "" {
			sizes = append(sizes, "(SELECT coalesce(sum(pg_column_size(b)),0) FROM "+file.name+" b"+filter+")")
			continue
		}
		sizes = append(sizes, "pg_table_size('"+file.name+"')")
	}
	var size int64
	if err := db.QueryRow(ctx, "SELECT "+strings.Join(sizes, " + ")).Scan(&size); err != nil {
		return fmt.Errorf("estimate backup: %w", err)
	}
	estimate := size + size/4 + 1<<20
	job.estimate.Store(estimate)
	if err := dst.check(estimate); err != nil {
		return err
	}
	// With a single connection the initial counts are a progress estimate.
	if job.token != "" {
		var counts []string
		for _, file := range backupFiles {
			counts = append(counts, "(SELECT count(*) FROM "+file.name+job.window.filter(file.name)+")")
		}
		var total int64
		if err := db.QueryRow(ctx, "SELECT "+strings.Join(counts, " + ")).Scan(&total); err != nil {
			return fmt.Errorf("count backup rows: %w", err)
		}
		job.total.Store(total)
	}
	var secrets []byte
	if job.credentials {
		var err error
		secrets, err = sealCredentials(ctx, db)
		if err != nil {
			return err
		}
	}
	if tx == nil {
		return writeBackup(dst, func(out io.Writer, query string) error {
			return s.exportPages(ctx, out, query, job)
		}, secrets)
	}
	return writeBackup(dst, func(dst io.Writer, query string) error {
		// Bound each response for database bridges that buffer whole results.
		_, table, _ := strings.Cut(query, " FROM ")
		query += job.window.filter(table)
		if _, err := tx.Exec(ctx, "DECLARE backup_rows NO SCROLL CURSOR FOR "+query); err != nil {
			return err
		}
		batch := 1024
		if table == "daily_traces" {
			batch = 16
		}
		fetch := fmt.Sprintf("FETCH FORWARD %d FROM backup_rows", batch)
		var line bytes.Buffer
		for {
			rows, err := tx.Query(ctx, fetch, pgx.QueryExecModeExec)
			if err != nil {
				return err
			}
			count := 0
			for rows.Next() {
				line.Reset()
				writeCSVRow(&line, rows.RawValues())
				if _, err := dst.Write(line.Bytes()); err != nil {
					rows.Close()
					return err
				}
				count++
			}
			if err := rows.Err(); err != nil {
				return err
			}
			job.written.Add(int64(count))
			if count < batch {
				break
			}
		}
		_, err := tx.Exec(ctx, "CLOSE backup_rows")
		return err
	}, secrets)
}

// A single-connection pool must also serve the dashboard and collector. Read
// descending primary-key pages so new increasing IDs cannot prolong the export.
// Each page has its own snapshot; close the rows before doing ZIP compression.
func (s *server) exportPages(ctx context.Context, dst io.Writer, query string, job *backupJob) error {
	projection, table, _ := strings.Cut(strings.TrimPrefix(query, "SELECT "), " FROM ")
	key, _, _ := strings.Cut(projection, ",")
	order, before := key+" DESC", key+" < $1"
	batch := 512
	switch table {
	case "positions":
		order, before = "hex DESC, observed DESC", "(hex,observed) < ($1,$2)"
	case "radar_tiles":
		order, before = "observed DESC, zoom DESC, x DESC, y DESC", "(observed,zoom,x,y) < ($1,$2,$3,$4)"
		batch = 64
	case "daily_traces":
		batch = 8
	}
	suffix := fmt.Sprintf(" ORDER BY %s LIMIT %d", order, batch)
	var page bytes.Buffer
	var args []any
	filter := job.window.filter(table)
	join := " WHERE "
	if filter != "" {
		join = " AND "
	}
	for {
		stmt := query + filter
		if len(args) > 0 {
			stmt += join + before
		}
		rows, err := s.db.Query(ctx, stmt+suffix, append([]any{pgx.QueryExecModeSimpleProtocol}, args...)...)
		if err != nil {
			return err
		}
		page.Reset()
		count := 0
		for rows.Next() {
			values := rows.RawValues()
			writeCSVRow(&page, values)
			count++
			if count == batch {
				args = []any{string(values[0])}
				if table == "positions" {
					args = append(args, string(values[1]))
				} else if table == "radar_tiles" {
					args = append(args, string(values[1]), string(values[2]), string(values[3]))
				}
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if _, err := page.WriteTo(dst); err != nil {
			return err
		}
		job.written.Add(int64(count))
		if count < batch {
			return nil
		}
	}
}

// PostgreSQL CSV distinguishes an unquoted NULL from a quoted empty string.
func writeCSVRow(line *bytes.Buffer, values [][]byte) {
	for i, v := range values {
		if i > 0 {
			line.WriteByte(',')
		}
		if v == nil {
			continue
		}
		line.WriteByte('"')
		for {
			j := bytes.IndexByte(v, '"')
			if j < 0 {
				break
			}
			line.Write(v[:j+1])
			line.WriteByte('"')
			v = v[j+1:]
		}
		line.Write(v)
		line.WriteByte('"')
	}
	line.WriteByte('\n')
}
