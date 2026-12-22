package main

import (
	"archive/zip"
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

// PGlite's socket bridge loses protocol synchronization on COPY FROM STDIN.
// Send text parameters in bounded batches, letting PostgreSQL infer their types.
func (job *restoreJob) loadBackupRows(ctx context.Context, tx pgx.Tx, entry *zip.File, stage, columns string, pglite bool) (int64, error) {
	if pglite {
		count, _, err := job.insertBackupRows(ctx, tx, entry, stage, columns, false, false)
		return count, err
	}
	r, err := job.open(entry)
	if err != nil {
		return 0, err
	}
	defer r.Close()
	tag, err := tx.Conn().PgConn().CopyFrom(ctx, r, "COPY "+stage+" FROM STDIN WITH (FORMAT csv, HEADER MATCH)")
	return tag.RowsAffected(), err
}

func (job *restoreJob) insertBackupRows(ctx context.Context, tx pgx.Tx, entry *zip.File, table, columns string, localIDs, merge bool) (int64, int64, error) {
	r, err := job.open(entry)
	if err != nil {
		return 0, 0, err
	}
	defer r.Close()
	fields := strings.Split(columns, ",")
	reader := csv.NewReader(r)
	reader.ReuseRecord = true
	header, err := reader.Read()
	if err != nil || !slices.Equal(header, fields) {
		return 0, 0, fmt.Errorf("invalid header in %s", entry.Name)
	}
	startColumn := 0
	if localIDs && fields[0] == "id" {
		startColumn = 1
		columns = strings.TrimPrefix(columns, "id,")
	}
	var count, inserted int64
	for {
		var sql strings.Builder
		sql.WriteString("INSERT INTO " + table + " (" + columns + ") VALUES ")
		var params [][]byte
		start := reader.InputOffset()
		for row := 0; row < 256 && reader.InputOffset()-start < 512<<10; row++ {
			values, err := reader.Read()
			if err == io.EOF {
				break
			}
			if err != nil {
				return 0, 0, fmt.Errorf("%s: %w", entry.Name, err)
			}
			if row > 0 {
				sql.WriteByte(',')
			}
			sql.WriteByte('(')
			count++
			for i, value := range values[startColumn:] {
				if i > 0 {
					sql.WriteByte(',')
				}
				param := []byte(value)
				if value == "" && (fields[i+startColumn] == "day" || fields[i+startColumn] == "adsb_auto" || fields[i+startColumn] == "checked") {
					param = nil
				}
				params = append(params, param)
				sql.WriteByte('$')
				sql.WriteString(strconv.Itoa(len(params)))
			}
			sql.WriteByte(')')
		}
		if len(params) == 0 {
			return count, inserted, nil
		}
		if merge {
			sql.WriteString(" ON CONFLICT DO NOTHING")
		}
		tag, err := tx.Conn().PgConn().ExecParams(ctx, sql.String(), params, nil, nil, nil).Close()
		if err != nil {
			return 0, 0, fmt.Errorf("%s at batch ending on row %d: %w", entry.Name, count, err)
		}
		inserted += tag.RowsAffected()
	}
}
