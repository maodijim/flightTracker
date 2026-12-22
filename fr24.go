package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"time"
)

const fr24Name = "Flightradar24"

func (s *server) fr24Token() string {
	if s.fr24Key != "" {
		return s.fr24Key
	}
	return os.Getenv("FR24_API_TOKEN")
}

func (s provider) collectFR24(ctx context.Context, c Config, pacer *requestPacer) ([]Plane, error) {
	var planes []Plane
	// Keep watchlist coverage independent of the per-box result cap.
	var callsigns, hexes []string
	for _, key := range c.Flights {
		if hex := aircraftHex(key); hex != "" {
			hexes = append(hexes, hex)
		} else {
			callsigns = append(callsigns, key)
		}
	}
	for _, group := range []struct {
		param string
		ids   []string
	}{{"callsigns", callsigns}, {"hex", hexes}} {
		if len(group.ids) == 0 {
			continue
		}
		rows, err := pacer.fetch(ctx, s, "?"+group.param+"="+url.QueryEscape(strings.Join(group.ids, ","))+"&data_sources=ADSB,MLAT&limit=15")
		if err != nil {
			return nil, err
		}
		for _, p := range rows {
			if matchesTarget(c.Flights, p) {
				planes = append(planes, p)
			}
		}
	}
	for _, area := range c.Areas {
		start := len(planes)
		for _, box := range skyBoxes(area) {
			q := box.params
			bounds := strings.Join([]string{q.Get("lamax"), q.Get("lamin"), q.Get("lomin"), q.Get("lomax")}, ",")
			rows, err := pacer.fetch(ctx, s, "?bounds="+bounds+"&data_sources=ADSB,MLAT&limit=50")
			if err != nil {
				return planes, err
			}
			for _, p := range rows {
				if insideArea(area, p) {
					planes = append(planes, p)
				}
			}
		}
		recordArea(ctx, area, planes[start:])
	}
	return planes, nil
}

func decodeFR24(r io.Reader, now time.Time) ([]Plane, error) {
	var result struct {
		Data []struct {
			Hex, Callsign, Source, Timestamp string
			Lat, Lon, Alt, GSpeed, Track     *float64
		}
	}
	if err := json.NewDecoder(r).Decode(&result); err != nil {
		return nil, err
	}
	if result.Data == nil {
		return nil, fmt.Errorf("missing FR24 data")
	}
	var planes []Plane
	for _, a := range result.Data {
		if !strings.EqualFold(a.Source, "ADSB") && !strings.EqualFold(a.Source, "MLAT") {
			continue
		}
		at, err := time.Parse(time.RFC3339, a.Timestamp)
		if err == nil && (now.Sub(at) > time.Minute || at.Sub(now) > 30*time.Second) {
			continue
		}
		if err != nil || a.Lat == nil || a.Lon == nil || *a.Lat < -90 || *a.Lat > 90 || *a.Lon < -180 || *a.Lon > 180 {
			continue
		}
		hex := strings.ToLower(strings.TrimSpace(a.Hex))
		if !hexPattern.MatchString(hex) {
			continue
		}
		flight := strings.ToUpper(strings.TrimSpace(a.Callsign))
		if !flightPattern.MatchString(flight) {
			flight = ""
		}
		p := Plane{Hex: hex, Flight: flight, Source: fr24Name, Lat: *a.Lat, Lon: *a.Lon, Alt: a.Alt, Speed: a.GSpeed, Track: a.Track, At: at.UTC()}
		// Light positions lack an explicit on-ground flag. Zero altitude alone cannot confirm a landing.
		if a.Alt != nil && *a.Alt > 0 && a.GSpeed != nil && *a.GSpeed >= 100 {
			p.Ground = new(bool)
		}
		planes = append(planes, p)
	}
	return planes, nil
}
