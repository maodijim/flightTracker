package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type Plane struct {
	Category                        string  `json:",omitempty"`
	SDK                             *sdkLeg `json:",omitempty"`
	Hex, Flight, Reg, Model, Source string
	Lat, Lon                        float64
	Alt, Speed, Track               *float64
	Ground                          *bool
	At                              time.Time
}
type response struct {
	Now float64
	AC  []struct {
		Category            string
		Hex, Flight, R, T   string
		Lat, Lon, GS, Track *float64
		Alt                 any     `json:"alt_baro"`
		Age                 float64 `json:"seen_pos"`
	}
}

var validKey = regexp.MustCompile(`^[!-~]{1,1000}$`)
var hexPattern = regexp.MustCompile(`^~?[a-f0-9]{6}$`)
var flightPattern = regexp.MustCompile(`^[A-Z0-9]{1,8}$`)
var client = &http.Client{Timeout: 5 * time.Second}

func decode(r io.Reader, name string, now time.Time) ([]Plane, error) {
	var data response
	if err := json.NewDecoder(r).Decode(&data); err != nil {
		return nil, err
	}
	if data.AC == nil {
		return nil, fmt.Errorf("missing ac")
	}
	stamp := now
	if data.Now > 0 {
		if data.Now > 1e11 {
			data.Now /= 1000
		}
		stamp = time.UnixMilli(int64(data.Now * 1000))
	}
	var out []Plane
	for _, a := range data.AC {
		at := stamp.Add(-time.Duration(a.Age * 1e9)).UTC()
		if a.Lat == nil || a.Lon == nil || *a.Lat < -90 || *a.Lat > 90 || *a.Lon < -180 || *a.Lon > 180 || now.Sub(at) > 60*time.Second || at.Sub(now) > 30*time.Second {
			continue
		}
		p := Plane{Hex: strings.ToLower(a.Hex), Flight: strings.ToUpper(strings.TrimSpace(a.Flight)), Reg: a.R, Model: a.T, Source: name, Lat: *a.Lat, Lon: *a.Lon, Speed: a.GS, Track: a.Track, At: at}
		if a.Category == "A7" || a.Category == "B2" {
			p.Category = a.Category
		}
		if !hexPattern.MatchString(p.Hex) {
			continue
		}
		if !flightPattern.MatchString(p.Flight) {
			p.Flight = ""
		}
		switch v := a.Alt.(type) {
		case float64:
			p.Alt = &v
			p.Ground = new(bool)
		case string:
			if v == "ground" {
				p.Ground = new(bool)
				*p.Ground = true
			}
		}
		out = append(out, p)
	}
	return out, nil
}

type provider struct{ name, base, key string }

type rateLimit struct{ until time.Time }

func (e *rateLimit) Error() string { return "HTTP 429 until " + e.until.Format(time.RFC3339) }

func retryTime(value string, now time.Time) time.Time {
	if seconds, err := strconv.ParseUint(strings.TrimSpace(value), 10, 32); err == nil && seconds > 0 {
		return now.Add(time.Duration(seconds) * time.Second)
	}
	if date, err := http.ParseTime(value); err == nil && date.After(now) {
		return date
	}
	return time.Time{}
}

func (s provider) fetch(path string) ([]Plane, error) {
	return s.fetchContext(context.Background(), path)
}

func (s provider) fetchContext(ctx context.Context, path string) ([]Plane, error) {
	if s.name == exchangeName && !validKey.MatchString(s.key) {
		return nil, fmt.Errorf("ADS-B Exchange API key required")
	}
	req, err := http.NewRequestWithContext(ctx, "GET", s.base+path, nil)
	if err != nil {
		return nil, err
	}
	if s.name == fr24Name {
		if !validKey.MatchString(s.key) {
			return nil, fmt.Errorf("FR24 token required")
		}
		req.Header.Set("Authorization", "Bearer "+s.key)
		req.Header.Set("Accept-Version", "v1")
		req.Header.Set("Accept", "application/json")
	} else if s.key != "" {
		req.Header.Set("X-API-Key", s.key)
	}
	httpClient := client
	if s.name == exchangeName || s.name == fr24Name {
		httpClient = &http.Client{Timeout: client.Timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	res, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusTooManyRequests {
		return nil, &rateLimit{retryTime(res.Header.Get("Retry-After"), time.Now())}
	}
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d", res.StatusCode)
	}
	if s.name == fr24Name {
		return decodeFR24(io.LimitReader(res.Body, 10<<20), time.Now())
	}
	return decode(io.LimitReader(res.Body, 10<<20), s.name, time.Now())
}

func merge(all map[string]Plane, p Plane) {
	old, ok := all[p.Hex]
	if !ok {
		all[p.Hex] = p
		return
	}
	if p.At.Before(old.At) {
		p, old = old, p
	}
	if p.Reg == "" {
		p.Reg = old.Reg
	}
	if p.Model == "" {
		p.Model = old.Model
	}
	if p.Flight == "" {
		p.Flight = old.Flight
	}
	if p.Source != old.Source {
		var names []string
		for _, name := range []string{"adsb.lol", "Airplanes.live", "OpenSky", exchangeName, fiName, fr24Name} {
			if strings.Contains(p.Source, name) || strings.Contains(old.Source, name) {
				names = append(names, name)
			}
		}
		p.Source = strings.Join(names, " + ")
	}
	all[p.Hex] = p
}
