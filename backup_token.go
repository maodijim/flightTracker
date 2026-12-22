package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Environment overrides never replace the database's generated fallback.
// The CLI is read-only and must not rotate the key or run schema migrations.
func backupToken(ctx context.Context, db *pgxpool.Pool, initialize bool) (string, error) {
	if token := os.Getenv("BACKUP_ADMIN_TOKEN"); token != "" {
		if len(token) < 32 || !validKey.MatchString(token) {
			return "", errors.New("BACKUP_ADMIN_TOKEN must contain 32–1000 printable ASCII characters without spaces")
		}
		return token, nil
	}
	var token string
	read := func() error {
		return db.QueryRow(ctx, `SELECT token FROM backup_admin WHERE id`).Scan(&token)
	}
	err := read()
	if initialize && errors.Is(err, pgx.ErrNoRows) {
		var key [32]byte
		rand.Read(key[:])
		// Concurrent starts must all read the same winning insert.
		if _, err = db.Exec(ctx, `INSERT INTO backup_admin(id,token) VALUES(true,$1) ON CONFLICT DO NOTHING`, hex.EncodeToString(key[:])); err != nil {
			return "", err
		}
		err = read()
	}
	return token, err
}
