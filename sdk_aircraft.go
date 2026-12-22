package main

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	fr "github.com/JeanExtreme002/FlightRadarAPI/go/flightradarapi"
)

func (s *server) lookupSDKAircraft(ctx context.Context, hex string, last time.Time) (Plane, error) {
	key := aircraftKey(hex)
	s.mu.RLock()
	prev := s.fallback.tracks[key].last
	s.mu.RUnlock()
	reg := strings.ToUpper(strings.TrimSpace(prev.Reg))
	if prev.Hex != hex || !sdkRegistration.MatchString(reg) {
		raw, err := s.lookupMetadata(ctx, aircraftRegistryURL, hex, hex, "")
		if err != nil {
			return Plane{}, err
		}
		var record struct{ Registration string }
		if json.Unmarshal(raw, &record) == nil {
			reg = strings.ToUpper(strings.TrimSpace(record.Registration))
		} else {
			reg = ""
		}
	}
	s.mu.Lock()
	if !sdkRegistration.MatchString(reg) {
		if _, active := s.seen[key]; active && !sdkRegistration.MatchString(s.fallback.tracks[key].last.Reg) {
			if s.fallback.missingReg == nil {
				s.fallback.missingReg = make(map[string]bool)
			}
			s.fallback.missingReg[key] = true
		}
		s.mu.Unlock()
		return Plane{}, nil
	}
	delete(s.fallback.missingReg, key)
	s.mu.Unlock()
	if !s.fallbackCurrent(key, last) {
		return Plane{}, nil
	}
	client, err := newSDKClient()
	if err != nil {
		return Plane{}, err
	}
	if err := reserve(ctx, sdkName); err != nil {
		return Plane{}, err
	}
	rows, err := client.GetFlights(ctx, fr.FlightSearch{Registration: reg})
	if err != nil {
		return Plane{}, err
	}
	return sdkAircraftFix(rows, hex, reg, time.Now()), nil
}

func sdkAircraftFix(rows []*fr.Flight, hex, reg string, now time.Time) Plane {
	var best Plane
	for _, row := range rows {
		if row == nil || !strings.EqualFold(strings.TrimSpace(row.Registration), reg) {
			continue
		}
		if p := sdkPlane(row, now); p.Hex == hex && p.At.After(best.At) {
			best = p
		}
	}
	return best
}
