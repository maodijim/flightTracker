package main

import (
	"archive/zip"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"io"
	"net/http"
	"os"
)

const credentialEntry = "credentials-v1.enc"

func credentialAccess(w http.ResponseWriter, r *http.Request) bool {
	token := os.Getenv("BACKUP_ADMIN_TOKEN")
	if len(token) < 32 || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
		http.Error(w, "Credential backup authorization required", http.StatusForbidden)
		return false
	}
	return true
}

func credentialCipher() (cipher.AEAD, error) {
	token := os.Getenv("BACKUP_ADMIN_TOKEN")
	if len(token) < 32 {
		return nil, errors.New("missing backup token")
	}
	key := sha256.Sum256([]byte("flighttracker/credentials/v1:" + token))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

type savedCredentials struct {
	ADSB, Airplanes, Exchange, FR24, Search string
	Sky                                     skyCredentials
	Hooks                                   map[string]hook
}

func sealCredentials(ctx context.Context, db interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}) ([]byte, error) {
	var c savedCredentials
	err := db.QueryRow(ctx, `SELECT adsb_key,airplanes_key,exchange_key,fr24_key,opensky_id,opensky_secret,
 (SELECT token FROM web_search WHERE id),
 (SELECT coalesce(jsonb_object_agg(channel,jsonb_build_object('Secret',secret,'Chat',chat)),'{}') FROM alert_hooks)
 FROM tracker_config WHERE id`).Scan(&c.ADSB, &c.Airplanes, &c.Exchange, &c.FR24, &c.Sky.ID, &c.Sky.Secret, &c.Search, &c.Hooks)
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	aead, err := credentialCipher()
	if err != nil {
		return nil, err
	}
	return aead.Seal(nil, nil, data, []byte(credentialEntry)), nil
}

func restoreCredentials(ctx context.Context, tx pgx.Tx, file *zip.File) (*savedCredentials, error) {
	if file == nil || file.UncompressedSize64 > 1<<20 {
		return nil, errors.New("missing or invalid credentials")
	}
	r, err := file.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	aead, err := credentialCipher()
	if err != nil {
		return nil, err
	}
	clear, err := aead.Open(nil, nil, data, []byte(credentialEntry))
	if err != nil {
		return nil, err
	}
	var c savedCredentials
	if err = json.Unmarshal(clear, &c); err != nil {
		return nil, err
	}
	if _, err = tx.Exec(ctx, `UPDATE tracker_config SET adsb_key=$1,airplanes_key=$2,exchange_key=$3,fr24_key=$4,opensky_id=$5,opensky_secret=$6 WHERE id`, c.ADSB, c.Airplanes, c.Exchange, c.FR24, c.Sky.ID, c.Sky.Secret); err != nil {
		return nil, err
	}
	if _, err = tx.Exec(ctx, `UPDATE web_search SET token=$1 WHERE id`, c.Search); err != nil {
		return nil, err
	}
	for channel, h := range c.Hooks {
		if !h.valid(channel) {
			return nil, errors.New("invalid notification channel")
		}
		if _, err = tx.Exec(ctx, `INSERT INTO alert_hooks(channel,secret,chat) VALUES($1,$2,$3) ON CONFLICT(channel) DO UPDATE SET secret=excluded.secret,chat=excluded.chat`, channel, h.Secret, h.Chat); err != nil {
			return nil, err
		}
	}
	return &c, nil
}

func (s *server) applyCredentials(c *savedCredentials) {
	if c == nil {
		return
	}
	s.adsbKey, s.savedKey, s.exchangeKey, s.fr24Key = c.ADSB, c.Airplanes, c.Exchange, c.FR24
	s.skySaved = c.Sky.valid()
	s.sky = newOpenSky(c.Sky)
	if s.adsbAuto {
		s.polling.ADSB = s.adsbDefault()
	}
}
