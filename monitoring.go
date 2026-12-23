package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
)

type Area struct {
	Lat, Lon float64
	Radius   int
	Airport  string
}
type Config struct {
	Areas    []Area
	Flights  []string
	Paused   []string `json:",omitempty"`
	Revision uint64
}

// Upgrade the original single-area JSON when loading an existing database.
func readConfig(raw []byte) (Config, error) {
	var stored struct {
		Config
		Area
		Flight string
	}
	if err := json.Unmarshal(raw, &stored); err != nil {
		return Config{}, err
	}
	c := stored.Config
	if c.Areas == nil {
		c.Areas = []Area{stored.Area}
	}
	if c.Flights == nil {
		c.Flights = []string{}
		if stored.Flight != "" {
			c.Flights = append(c.Flights, stored.Flight)
		}
	}
	return c, nil
}

func (c Config) resolved() Config {
	c.Areas = slices.Clone(c.Areas)
	index := stations()
	for i, a := range c.Areas {
		if s := index[a.Airport]; s != nil {
			c.Areas[i].Lat, c.Areas[i].Lon = s.Lat, s.Lon
		}
	}
	return c
}

func (c *Config) validate() error {
	if len(c.Areas) < 1 || len(c.Areas) > 4 || len(c.Flights) > 5 || c.Flights == nil {
		return errors.New("需要 1–4 个区域，最多追踪 5 个呼号")
	}
	index := stations()
	for i := range c.Areas {
		a := &c.Areas[i]
		a.Airport = strings.ToUpper(strings.TrimSpace(a.Airport))
		if a.Airport != "" {
			s := index[a.Airport]
			if s == nil {
				return errors.New("未找到机场，请检查 IATA 三字码或 ICAO 四字码")
			}
			a.Lat, a.Lon = s.Lat, s.Lon
		}
		if a.Lat < -85 || a.Lat > 85 || a.Lon < -180 || a.Lon > 180 || a.Radius < 1 || a.Radius > 250 {
			return errors.New("请检查坐标、范围和呼号")
		}
		for _, b := range c.Areas[:i] {
			if a.Lat == b.Lat && a.Lon == b.Lon {
				return errors.New("该监测区域已存在")
			}
		}
	}
	for i, v := range c.Flights {
		v = strings.ToUpper(strings.TrimSpace(v))
		if (!flightPattern.MatchString(v) && aircraftHex(v) == "") || slices.Contains(c.Flights[:i], v) {
			return errors.New("请检查坐标、范围和呼号")
		}
		c.Flights[i] = v
	}
	for i, f := range c.Paused {
		if !slices.Contains(c.Flights, f) || slices.Contains(c.Paused[:i], f) {
			return errors.New("请检查坐标、范围和呼号")
		}
	}
	return nil
}

// @ distinguishes a persistent ICAO address from a hex-looking callsign.
func aircraftHex(key string) string {
	if len(key) == 7 && key[0] == '@' {
		if hex := strings.ToLower(key[1:]); hexPattern.MatchString(hex) {
			return hex
		}
	}
	return ""
}

func aircraftKey(hex string) string { return "@" + strings.ToUpper(hex) }

func matchesTarget(keys []string, p Plane) bool {
	return slices.Contains(keys, p.Flight) || slices.Contains(keys, aircraftKey(p.Hex))
}

func (c Config) activeFlights() []string {
	if len(c.Paused) == 0 {
		return c.Flights
	}
	return slices.DeleteFunc(slices.Clone(c.Flights), func(f string) bool {
		return slices.Contains(c.Paused, f)
	})
}

func newFlights(before, after Config) []string {
	var added []string
	previous := before.activeFlights()
	for _, flight := range after.activeFlights() {
		if !slices.Contains(previous, flight) {
			added = append(added, flight)
		}
	}
	return added
}

// Scheduled batches and first lookups share the same per-provider request spacing.
type requestPacer struct {
	serial     sync.Mutex
	guestUntil time.Time // adsb.lol only; guarded by serial
	mu         sync.Mutex
	next       time.Time
	until      time.Time
	backoff    time.Duration
}

func (p *requestPacer) cooldown() time.Time {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.until
}

func (p *requestPacer) fetch(ctx context.Context, source provider, path string) ([]Plane, error) {
	// Serialize first lookups with scheduled requests so a 429 gates both paths.
	p.serial.Lock()
	defer p.serial.Unlock()
	if until := p.cooldown(); until.After(time.Now()) {
		return nil, &rateLimit{until}
	}
	attempt := func() ([]Plane, error) {
		if err := p.wait(ctx); err != nil {
			return nil, err
		}
		if err := reserve(ctx, source.name); err != nil {
			return nil, err
		}
		return source.fetchContext(ctx, path)
	}
	if source.name == "adsb.lol" && time.Now().Before(p.guestUntil) {
		source.key = ""
	}
	rows, err := attempt()
	if _, limited := err.(*rateLimit); limited && source.name == "adsb.lol" && source.key != "" {
		p.guestUntil = time.Now().UTC().Truncate(24 * time.Hour).Add(24 * time.Hour)
		source.key = ""
		rows, err = attempt()
	}
	if limit, ok := err.(*rateLimit); ok {
		p.mu.Lock()
		p.backoff = min(15*time.Minute, max(time.Minute, 2*p.backoff))
		if limit.until.IsZero() {
			limit.until = time.Now().Add(p.backoff)
		}
		if source.name == "adsb.lol" && time.Now().Before(p.guestUntil) && limit.until.After(p.guestUntil) {
			limit.until = p.guestUntil
		}
		p.until = limit.until
		p.mu.Unlock()
	}
	return rows, err
}

func (p *requestPacer) wait(ctx context.Context) error {
	if delay := time.Until(p.next); delay > 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	p.next = time.Now().Add(1100 * time.Millisecond)
	return nil
}

func (source provider) collect(ctx context.Context, c Config, pacer *requestPacer) ([]Plane, error) {
	if source.name == fr24Name {
		return source.collectFR24(ctx, c, pacer)
	}
	var planes []Plane
	var failure error
	areas := c.Areas
	if source.name == fiName || source.name == "adsb.lol" || source.name == "Airplanes.live" {
		areas = mergedAreas(c.Areas)
	}
	seen := map[string]bool{}
	fetch := func(path, flight string, area ...Area) {
		if _, limited := failure.(*rateLimit); limited || errors.Is(failure, errQuota) {
			return
		}
		rows, err := pacer.fetch(ctx, source, path)
		if err != nil {
			failure = err
			return
		}
		if len(area) > 0 {
			recordArea(ctx, area[0], rows)
		}
		for _, p := range rows {
			if flight == "" && len(areas) < len(c.Areas) && !matchesTarget(c.Flights, p) && !slices.ContainsFunc(c.Areas, func(a Area) bool { return insideArea(a, p) }) {
				continue
			}
			if flight == "" || matchesTarget(strings.Split(flight, ","), p) {
				planes = append(planes, p)
				seen[p.Flight] = true
				seen[aircraftKey(p.Hex)] = true
			}
		}
	}
	for _, a := range areas {
		if source.name == exchangeName || source.name == fiName {
			prefix := ""
			if source.name == fiName {
				prefix = "v3/"
			}
			fetch(fmt.Sprintf("%slat/%.5f/lon/%.5f/dist/%d", prefix, a.Lat, a.Lon, a.Radius), "", a)
			if failure != nil {
				return planes, failure
			}
			continue
		}
		fetch(fmt.Sprintf("point/%.5f/%.5f/%d", a.Lat, a.Lon, a.Radius), "", a)
	}
	var missing []string
	for _, f := range c.Flights {
		if !seen[f] {
			if hex := aircraftHex(f); hex != "" {
				path := "hex/" + hex
				if source.name == fiName {
					path = "v2/" + path
				} else if source.name == exchangeName {
					path = "icao/" + hex
				}
				fetch(path, f)
				if failure != nil {
					return planes, failure
				}
				continue
			}
			if source.name == exchangeName {
				missing = append(missing, f)
				continue
			}
			if source.name == fiName {
				fetch("v2/callsign/"+f, f)
				if failure != nil {
					return planes, failure
				}
				continue
			}
			fetch("callsign/"+f, f)
		}
	}
	if len(missing) > 0 {
		joined := strings.Join(missing, ",")
		fetch("callsign/"+joined, joined)
	}
	if failure == nil && len(c.Areas) > 0 {
		pacer.mu.Lock()
		if !pacer.until.After(time.Now()) {
			pacer.backoff = 0
		}
		pacer.mu.Unlock()
	}
	return planes, failure
}
