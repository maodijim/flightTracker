package main

import (
	"archive/zip"
	"context"
	"io"
	"log"
	"net/http"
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
	{"daily_traces", "id,hex,day,summaries,payload,imported_at"},
}

func writeBackup(dst io.Writer, copyCSV func(io.Writer, string) error) error {
	z := zip.NewWriter(dst)
	for _, file := range backupFiles {
		entry, err := z.Create(file.name + ".csv")
		if err != nil {
			return err
		}
		query := "COPY (SELECT " + file.columns + " FROM " + file.name + ") TO STDOUT WITH (FORMAT csv, HEADER)"
		if err := copyCSV(entry, query); err != nil {
			return err // Never finalize an incomplete archive.
		}
	}
	return z.Close()
}

func (s *server) backup(w http.ResponseWriter, r *http.Request) {
	deadline := time.Now().Add(time.Hour)
	ctx, cancel := context.WithDeadline(r.Context(), deadline)
	defer cancel()
	tx, err := s.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		http.Error(w, "Backup unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback(ctx)
	// Large history exports can exceed the normal API write timeout.
	_ = http.NewResponseController(w).SetWriteDeadline(deadline)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="flighttracker-`+time.Now().UTC().Format("20060102T150405Z")+`.zip"`)
	err = writeBackup(w, func(dst io.Writer, query string) error {
		_, err := tx.Conn().PgConn().CopyTo(ctx, dst, query)
		return err
	})
	if err != nil {
		log.Printf("backup interrupted: %v", err)
		panic(http.ErrAbortHandler) // Signal a failed download even after headers were sent.
	}
}
