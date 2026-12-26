package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

type weatherPolicy struct {
	SurfaceMinutes, SampleBudget, RadarMinutes, DelayMS, TileBudget, METARMinute, CacheMinutes int
	Areas, Aircraft                                                                            bool
	AreaNM, AircraftNM, Zoom, MaxTiles                                                         int
}

var defaultWeather = weatherPolicy{10, 8000, 5, 1000, 5000, 30, 5, true, true, 50, 30, 7, 30}

func (p weatherPolicy) valid() bool {
	for _, r := range [][3]int{{p.SurfaceMinutes, 5, 60}, {p.SampleBudget, 1, 10000}, {p.RadarMinutes, 5, 30}, {p.DelayMS, 500, 5000}, {p.TileBudget, 1, 50000}, {p.METARMinute, 1, 100}, {p.CacheMinutes, 1, 60}, {p.AreaNM, 1, 250}, {p.AircraftNM, 1, 250}, {p.Zoom, 4, 7}, {p.MaxTiles, 1, 100}} {
		if r[0] < r[1] || r[0] > r[2] {
			return false
		}
	}
	return true
}

type weatherGuard struct {
	sync.RWMutex
	policy    weatherPolicy
	providers map[string]*weatherLane
}
type weatherLane struct {
	gate          chan struct{}
	next, blocked time.Time
	failures      int
	cache         map[string]weatherEntry
}
type weatherEntry struct {
	data   []byte
	until  time.Time
	status int
}

func (s *server) weatherConfig() weatherPolicy {
	s.weather.RLock()
	defer s.weather.RUnlock()
	return s.weather.policy
}
func (s *server) initWeather(ctx context.Context) error {
	g := &s.weather
	if err := s.db.QueryRow(ctx, `SELECT coalesce(weather_limits,$1::jsonb) FROM tracker_config WHERE id`, defaultWeather).Scan(&g.policy); err != nil {
		return err
	}
	g.providers = map[string]*weatherLane{}
	for _, name := range []string{"samples", "tiles", "metar"} {
		g.providers[name] = &weatherLane{gate: make(chan struct{}, 1), cache: map[string]weatherEntry{}}
	}
	weatherClient = &http.Client{Transport: weatherTransport{s}, Timeout: 90 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return nil
}
func (s *server) weatherLimits(w http.ResponseWriter, r *http.Request) {
	if r.Method == "PUT" {
		var p weatherPolicy
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&p) != nil || !p.valid() {
			http.Error(w, "Invalid weather limits", 400)
			return
		}
		s.weather.Lock()
		_, err := s.db.Exec(r.Context(), `UPDATE tracker_config SET weather_limits=$1 WHERE id`, p)
		if err == nil {
			s.weather.policy = p
		}
		s.weather.Unlock()
		if err != nil {
			fail(w, err)
			return
		}
	}
	var usage map[string]int
	if err := s.db.QueryRow(r.Context(), `SELECT coalesce(jsonb_object_agg(provider,used),'{}') FROM weather_usage WHERE day=(now() at time zone 'UTC')::date`).Scan(&usage); err != nil {
		fail(w, err)
		return
	}
	reply(w, map[string]any{"policy": s.weatherConfig(), "usage": usage})
}

// The single weather client routes live and background requests through the same lanes.
type weatherTransport struct{ s *server }

func (e weatherEntry) response(r *http.Request) *http.Response {
	return &http.Response{Request: r, StatusCode: e.status, Status: fmt.Sprintf("%d %s", e.status, http.StatusText(e.status)), Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(e.data))}
}
func (wt weatherTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	s := wt.s
	ctx := r.Context()
	key := r.URL.String()
	name := "tiles"
	cost := 1
	switch r.URL.Hostname() {
	case "api.open-meteo.com":
		name = "samples"
		cost = 1 + strings.Count(r.URL.Query().Get("latitude"), ",")
	case "aviationweather.gov":
		name = "metar"
	case "api.rainviewer.com":
		cost = 0
	case "tilecache.rainviewer.com":
	default:
		return nil, fmt.Errorf("unknown weather provider")
	}
	lane := s.weather.providers[name]
	select {
	case lane.gate <- struct{}{}:
		defer func() { <-lane.gate }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	now := time.Now()
	if e, ok := lane.cache[key]; ok && now.Before(e.until) {
		return e.response(r), nil
	}
	denied := weatherEntry{status: 429}
	if now.Before(lane.blocked) {
		return denied.response(r), nil
	}
	p := s.weatherConfig()
	budget := p.TileBudget
	ttl := 2 * time.Hour
	delay := time.Duration(p.DelayMS) * time.Millisecond
	switch name {
	case "samples":
		budget = p.SampleBudget
		ttl = 5 * time.Minute
		delay = time.Duration(cost) * time.Second * 3600 / 5000
	case "metar":
		budget = 0
		ttl = time.Duration(p.CacheMinutes) * time.Minute
		delay = time.Minute / time.Duration(p.METARMinute)
	case "tiles":
		if cost == 0 {
			ttl = time.Duration(p.RadarMinutes) * time.Minute
		}
	}
	if wait := time.Until(lane.next); wait > 0 {
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if budget > 0 && cost > 0 {
		if cost > budget {
			return denied.response(r), nil
		}
		var used int
		err := s.db.QueryRow(ctx, `INSERT INTO weather_usage AS u VALUES($1,(now() at time zone 'UTC')::date,$2)
   ON CONFLICT(provider) DO UPDATE SET day=excluded.day,used=CASE WHEN u.day=excluded.day THEN u.used+excluded.used ELSE excluded.used END
   WHERE u.day<>excluded.day OR u.used+excluded.used<=$3 RETURNING used`, name, cost, budget).Scan(&used)
		if err != nil {
			return denied.response(r), nil
		}
		if used*10 >= budget*8 {
			delay *= 2
		}
	}
	lane.next = time.Now().Add(delay)
	call, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	res, err := http.DefaultTransport.RoundTrip(r.Clone(call))
	if err != nil {
		if ctx.Err() == nil {
			lane.backoff("")
		}
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode == 429 || res.StatusCode >= 500 {
		lane.backoff(res.Header.Get("Retry-After"))
		return denied.response(r), nil
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	entry := weatherEntry{b, time.Now().Add(ttl), res.StatusCode}
	if res.StatusCode == 200 || res.StatusCode == 204 {
		lane.failures = 0
		for k, v := range lane.cache {
			if time.Now().After(v.until) {
				delete(lane.cache, k)
			}
		}
		if len(lane.cache) >= 256 {
			for k := range lane.cache {
				delete(lane.cache, k)
				break
			}
		}
		lane.cache[key] = entry
	}
	return entry.response(r), nil
}
func (l *weatherLane) backoff(header string) {
	l.failures = min(l.failures+1, 7)
	l.blocked = time.Now().Add(time.Duration(1<<l.failures) * 15 * time.Second)
	until, err := http.ParseTime(header)
	if err != nil {
		if secs, e := strconv.ParseInt(header, 10, 32); e == nil {
			until = time.Now().Add(time.Duration(secs) * time.Second)
		}
	}
	if until.After(l.blocked) {
		l.blocked = until
	}
}

func (s *server) liveSurface(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	lat := strings.Split(q.Get("latitude"), ",")
	lon := strings.Split(q.Get("longitude"), ",")
	if len(lat) != len(lon) || len(lat) > 9 {
		http.Error(w, "Invalid grid", 400)
		return
	}
	points := make([]weatherPoint, len(lat))
	for i := range points {
		a, e := strconv.ParseFloat(lat[i], 64)
		b, f := strconv.ParseFloat(lon[i], 64)
		if e != nil || f != nil || math.IsNaN(a) || math.IsNaN(b) || math.Abs(a) > 90 || math.Abs(b) > 180 {
			http.Error(w, "Invalid coordinates", 400)
			return
		}
		points[i] = weatherPoint{a, b}
	}
	data, err := fetchSurface(r.Context(), points)
	if err != nil {
		http.Error(w, "Weather unavailable", 503)
		return
	}
	reply(w, data)
}

var radarFrameID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

func (s *server) liveRadar(w http.ResponseWriter, r *http.Request) {
	url := "https://api.rainviewer.com/public/weather-maps.json"
	mime := "application/json"
	if id := r.PathValue("frame"); id != "" {
		z, e := strconv.Atoi(r.PathValue("z"))
		x, f := strconv.Atoi(r.PathValue("x"))
		y, g := strconv.Atoi(r.PathValue("y"))
		if !radarFrameID.MatchString(id) || e != nil || f != nil || g != nil || z < 0 || z > 7 || x < 0 || y < 0 || x >= 1<<z || y >= 1<<z {
			http.NotFound(w, r)
			return
		}
		url = fmt.Sprintf("https://tilecache.rainviewer.com/v2/radar/%s/256/%d/%d/%d/2/1_1.png", id, z, x, y)
		mime = "image/png"
	}
	data, err := radarDownload(r.Context(), url)
	if err != nil {
		http.Error(w, "Radar unavailable", 503)
		return
	}
	if mime == "image/png" {
		w.Header().Set("Cache-Control", "private, max-age=3600")
	}
	w.Header().Set("Content-Type", mime)
	w.Write(data)
}
