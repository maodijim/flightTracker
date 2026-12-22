package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/sync/singleflight"
)

// Only associate compatible current registry data with historical observations.
const registryJoin = ` LEFT JOIN aircraft_metadata m ON m.mode_s=hex
 AND (coalesce(aircraft->>'Reg','') IN ('',m.registration) OR m.registration='')
 AND (coalesce(aircraft->>'Model','') IN ('',m.icao_type) OR m.icao_type='') `
const registryMatch = ` ($1::text='' OR hex=lower($1) OR aircraft->>'Flight'=$1 OR upper(aircraft->>'Reg')=$1
 OR upper(aircraft->>'Model')=$1 OR upper(m.registration)=$1 OR upper(m.operator_code)=$1
 OR strpos(upper(m.manufacturer || ' ' || m.type || ' (' || m.icao_type || ') ' || m.operator),$1)>0) `

const aircraftRegistryURL = "https://api.adsbdb.com/v0/aircraft/"

func (s *server) metadataHandler(base string) http.HandlerFunc {
	var requests singleflight.Group
	return func(w http.ResponseWriter, r *http.Request) {
		hex := strings.ToLower(r.PathValue("hex"))
		reg := strings.ToUpper(r.PathValue("registration"))
		lookup := hex
		if reg != "" {
			if !sdkRegistration.MatchString(reg) {
				http.Error(w, "Invalid registration", 400)
				return
			}
			lookup = reg
		} else if len(hex) != 6 || !hexPattern.MatchString(hex) {
			http.Error(w, "Invalid address", 400)
			return
		}
		v, err, _ := requests.Do(r.URL.Path, func() (any, error) {
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			return s.lookupMetadata(ctx, base, lookup, hex, reg)
		})
		if err != nil {
			fail(w, err)
			return
		}
		reply(w, v)
	}
}

func (s *server) lookupMetadata(ctx context.Context, base, lookup, hex, reg string) (json.RawMessage, error) {
	var cached json.RawMessage
	var fresh bool
	if reg == "" {
		err := s.db.QueryRow(ctx, `SELECT to_jsonb(m),updated_at>now()-interval '30 days' FROM aircraft_metadata m WHERE mode_s=$1`, hex).Scan(&cached, &fresh)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		if fresh {
			return cached, nil
		}
	}
	req, err := http.NewRequestWithContext(ctx, "GET", base+lookup, nil)
	if err != nil {
		return nil, err
	}
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		return cached, nil
	}
	defer resp.Body.Close()
	var payload struct {
		Response struct {
			Aircraft struct {
				Hex                              string `json:"mode_s"`
				Registration, Manufacturer, Type string
				Code                             string `json:"icao_type"`
				Owner                            string `json:"registered_owner"`
				Country                          string `json:"registered_owner_country_name"`
				OperatorCode                     string `json:"registered_owner_operator_flag_code"`
			}
		}
	}
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 65536)).Decode(&payload) != nil {
		return cached, nil
	}
	a := payload.Response.Aircraft
	if reg != "" {
		hex = strings.ToLower(a.Hex)
		if !strings.EqualFold(a.Registration, reg) || len(hex) != 6 || !hexPattern.MatchString(hex) {
			return nil, nil
		}
	}
	if !strings.EqualFold(a.Hex, hex) || (a.Type == "" && a.Code == "") {
		return cached, nil
	}
	var result json.RawMessage
	err = s.db.QueryRow(ctx, `INSERT INTO aircraft_metadata AS m(mode_s,registration,manufacturer,type,icao_type,operator,country,operator_code)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT(mode_s) DO UPDATE SET registration=excluded.registration,manufacturer=excluded.manufacturer,type=excluded.type,icao_type=excluded.icao_type,operator=excluded.operator,country=excluded.country,operator_code=excluded.operator_code,updated_at=now() RETURNING to_jsonb(m)`, hex, a.Registration, a.Manufacturer, a.Type, a.Code, a.Owner, a.Country, a.OperatorCode).Scan(&result)
	return result, err
}
