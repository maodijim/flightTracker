package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

type skyCredentials struct{ ID, Secret string }

func (c skyCredentials) valid() bool {
	return validKey.MatchString(c.ID) && validKey.MatchString(c.Secret)
}
func skyEnv() skyCredentials {
	return skyCredentials{os.Getenv("OPENSKY_CLIENT_ID"), os.Getenv("OPENSKY_CLIENT_SECRET")}
}

type skyStatus struct {
	Status    string    `json:"status"`
	Remaining *int      `json:"remaining"`
	Next      time.Time `json:"next"`
}
type openSky struct {
	creds               skyCredentials
	tokenURL, statesURL string
	// Only the periodic collector owns the token and budget day.
	token     string
	expires   time.Time
	budgetDay time.Time
	mu        sync.Mutex
	status    skyStatus
	tracked   map[string]Plane
	parked    map[string]skyStop
}

type skyStop struct{ since, last time.Time }

func (p skyStop) interval(now time.Time) time.Duration {
	if p.since.IsZero() || now.Sub(p.since) < 5*time.Minute {
		return 0
	}
	if now.Sub(p.since) < 30*time.Minute {
		return 5 * time.Minute
	}
	return 10 * time.Minute
}

// Allow a parked aircraft to survive its deliberately skipped polls.
func (s *openSky) expired(p Plane, now time.Time) bool {
	stop := s.parked[p.Flight]
	return now.Sub(p.At) > 5*time.Minute+stop.interval(p.At)
}

func newOpenSky(creds skyCredentials) *openSky {
	if !creds.valid() {
		creds = skyEnv()
	}
	if !creds.valid() {
		return nil
	}
	return &openSky{creds: creds, tokenURL: "https://auth.opensky-network.org/auth/realms/opensky-network/protocol/openid-connect/token", statesURL: "https://opensky-network.org/api/states/all", tracked: map[string]Plane{}, status: skyStatus{Status: "Pending"}}
}
func (s *openSky) snapshot() skyStatus {
	if s == nil {
		return skyStatus{Status: "Not configured"}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status
}
func (s *openSky) due() bool { return !time.Now().Before(s.snapshot().Next) }
func (s *openSky) remember(flights []string, all map[string]Plane) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.parked == nil {
		s.parked = make(map[string]skyStop)
	}
	for f, p := range s.tracked {
		if s.expired(p, time.Now()) {
			delete(s.tracked, f)
			delete(s.parked, f)
		}
	}
	for _, p := range all {
		if len(p.Hex) == 6 && slices.Contains(flights, p.Flight) && p.At.After(s.tracked[p.Flight].At) {
			stop := s.parked[p.Flight]
			if p.Ground == nil || !*p.Ground || p.Speed == nil || *p.Speed >= 1 {
				delete(s.parked, p.Flight)
			} else if stop.since.IsZero() || s.tracked[p.Flight].Hex != p.Hex {
				s.parked[p.Flight] = skyStop{since: p.At}
			}
			s.tracked[p.Flight] = p
		}
	}
}
func (s *server) changeSky(w http.ResponseWriter, r *http.Request) {
	var c skyCredentials
	if r.Method == http.MethodPut && (json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&c) != nil || !c.valid()) {
		http.Error(w, "无效参数", 400)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.db.Exec(r.Context(), `UPDATE tracker_config SET opensky_id=$1,opensky_secret=$2 WHERE id`, c.ID, c.Secret); err != nil {
		http.Error(w, "密钥更新失败", 500)
		return
	}
	s.skySaved = c.valid()
	s.sky = newOpenSky(c)
	s.lastStart[2] = time.Time{}
	reply(w, map[string]bool{"saved": s.skySaved})
}

type skyQuery struct {
	params url.Values
	cost   int
	area   *Area
}

// Split at the antimeridian so a small monitoring circle never becomes a global request.
func skyBoxes(a Area) []skyQuery {
	d := float64(a.Radius) * 1852 / 6335000
	lat := a.Lat * math.Pi / 180
	width := math.Asin(math.Min(1, math.Sin(d)/math.Cos(lat))) * 180 / math.Pi
	lo, hi := a.Lon-width, a.Lon+width
	south, north := a.Lat-d*180/math.Pi, a.Lat+d*180/math.Pi
	box := func(w, e float64) skyQuery {
		size := (north - south) * (e - w)
		cost := 1
		for _, limit := range []float64{25, 100, 400} {
			if size > limit {
				cost++
			}
		}
		params := url.Values{}
		for k, v := range map[string]float64{"lamin": south, "lamax": north, "lomin": w, "lomax": e} {
			params.Set(k, strconv.FormatFloat(v, 'f', 7, 64))
		}
		return skyQuery{params, cost, &a}
	}
	if lo < -180 {
		return []skyQuery{box(lo+360, 180), box(-180, hi)}
	}
	if hi > 180 {
		return []skyQuery{box(lo, 180), box(-180, hi-360)}
	}
	return []skyQuery{box(lo, hi)}
}
func (s *openSky) queries(c Config) []skyQuery {
	var queries []skyQuery
	for _, a := range c.Areas {
		queries = append(queries, skyBoxes(a)...)
	}
	ids := url.Values{}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, flight := range c.Flights {
		if hex := aircraftHex(flight); hex != "" {
			if !slices.Contains(ids["icao24"], hex) {
				ids.Add("icao24", hex)
			}
			continue
		}
		p, ok := s.tracked[flight]
		if !ok || s.expired(p, time.Now()) {
			continue
		}
		if !slices.Contains(ids["icao24"], p.Hex) && !slices.ContainsFunc(c.Areas, func(a Area) bool { return insideArea(a, p) }) {
			ids.Add("icao24", p.Hex)
		}
	}
	if len(ids) > 0 {
		queries = append(queries, skyQuery{ids, 1, nil})
	}
	return queries
}
func insideArea(a Area, p Plane) bool {
	const rad = math.Pi / 180
	x, y := math.Sin((a.Lat-p.Lat)*rad/2), math.Sin((a.Lon-p.Lon)*rad/2)
	return x*x+math.Cos(a.Lat*rad)*math.Cos(p.Lat*rad)*y*y <= math.Pow(math.Sin(float64(a.Radius)*1852/(2*6371000)), 2)
}

var skyHTTP = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// Keep the whole batch when any aircraft needs a lookup.
func (s *openSky) trackingDue(ids []string, now time.Time, sent bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	due := false
	for f, p := range s.tracked {
		if !slices.Contains(ids, p.Hex) {
			continue
		}
		stop := s.parked[f]
		if now.Sub(stop.last) >= stop.interval(p.At) {
			due = true
		}
		if sent && !stop.since.IsZero() {
			stop.last = now
			s.parked[f] = stop
		}
	}
	return due
}

func (s *openSky) authorize(ctx context.Context) error {
	if s.token != "" && time.Now().Before(s.expires) {
		return nil
	}
	form := url.Values{"grant_type": {"client_credentials"}, "client_id": {s.creds.ID}, "client_secret": {s.creds.Secret}}
	req, err := http.NewRequestWithContext(ctx, "POST", s.tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := skyHTTP.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("OAuth HTTP %d", res.StatusCode)
	}
	var data struct {
		Token string `json:"access_token"`
		TTL   int    `json:"expires_in"`
	}
	if json.NewDecoder(io.LimitReader(res.Body, 65536)).Decode(&data) != nil || data.Token == "" {
		return errors.New("invalid OAuth response")
	}
	if data.TTL <= 0 {
		data.TTL = 1800
	}
	s.token = data.Token
	s.expires = time.Now().Add(time.Duration(data.TTL-30) * time.Second)
	return nil
}

// Reserve one 24-second slot per credit by default (3,600 credits/day).
// Stretch the interval when the reported balance cannot last the UTC day.
func skyBudget(now time.Time, prev *int, header http.Header, code, cost int) skyStatus {
	remaining, err := strconv.Atoi(header.Get("X-Rate-Limit-Remaining"))
	var balance *int
	if err == nil && remaining >= 0 {
		balance = &remaining
	} else if prev != nil {
		n := max(0, *prev-cost)
		balance = &n
	}
	if code == 429 && err != nil {
		zero := 0
		balance = &zero
	}
	midnight := now.UTC().Truncate(24 * time.Hour).Add(24 * time.Hour)
	if code == 429 || (balance != nil && *balance == 0) {
		next := midnight.Add(time.Second)
		for _, key := range []string{"X-Rate-Limit-Retry-After-Seconds", "Retry-After"} {
			if sec, err := strconv.Atoi(header.Get(key)); err == nil && sec > 0 && sec <= 604800 {
				next = now.Add(time.Duration(sec) * time.Second)
				break
			}
			if date, err := http.ParseTime(header.Get(key)); err == nil && date.After(now) {
				next = date
				break
			}
		}
		return skyStatus{"Rate limited", balance, next}
	}
	delay := 24 * time.Second
	if balance != nil {
		delay = max(delay, midnight.Sub(now)/time.Duration(*balance))
	}
	return skyStatus{"Online", balance, minTime(now.Add(delay*time.Duration(cost)), midnight.Add(time.Second))}
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func (s *openSky) collect(parent context.Context, c Config) ([]Plane, error) {
	queries := s.queries(c)
	if len(queries) == 0 {
		return nil, nil
	}
	status := s.snapshot()
	now := time.Now()
	if now.Before(status.Next) {
		return nil, nil
	}
	day := now.UTC().Truncate(24 * time.Hour)
	if status.Status == "Rate limited" || !day.Equal(s.budgetDay) {
		status.Remaining = nil
	}
	s.budgetDay = day
	var all []Plane
	spent := 0
	for _, q := range queries {
		if status.Remaining != nil && *status.Remaining < q.cost {
			continue
		}
		if ids := q.params["icao24"]; len(ids) > 0 && !s.trackingDue(ids, time.Now(), false) && !slices.ContainsFunc(ids, func(id string) bool { return slices.Contains(c.Flights, aircraftKey(id)) }) {
			continue
		}
		if spent > 0 {
			select {
			case <-parent.Done():
				return all, parent.Err()
			case <-time.After(1100 * time.Millisecond):
			}
		}
		rows, err := s.fetchQuery(parent, c, q, status, spent)
		all = append(all, rows...)
		status = s.snapshot()
		if err != nil || status.Status == "Rate limited" {
			return all, err
		}
		spent += q.cost
	}
	if spent == 0 && status.Remaining != nil && !slices.ContainsFunc(queries, func(q skyQuery) bool { return q.cost <= *status.Remaining }) {
		s.mu.Lock()
		s.status = skyStatus{"Rate limited", status.Remaining, day.Add(24*time.Hour + time.Second)}
		s.mu.Unlock()
	}
	return all, nil
}

func (s *openSky) fetchQuery(parent context.Context, c Config, q skyQuery, status skyStatus, spent int) ([]Plane, error) {
	now := time.Now()
	ids := q.params["icao24"]
	ctx, cancel := context.WithTimeout(parent, 6*time.Second)
	defer cancel()
	status.Status = "Request failed"
	status.Next = now.Add(time.Minute)
	defer func() { s.mu.Lock(); s.status = status; s.mu.Unlock() }()
	for attempt := 0; attempt < 2; attempt++ {
		if err := s.authorize(ctx); err != nil {
			status.Status = "Auth failed"
			status.Next = now.Add(5 * time.Minute)
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, "GET", s.statesURL+"?"+q.params.Encode(), nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+s.token)
		if err := reserve(ctx, "OpenSky"); err != nil {
			status.Next = now
			return nil, err
		}
		if len(ids) > 0 {
			s.trackingDue(ids, now, true)
		}
		res, err := skyHTTP.Do(req)
		if err != nil {
			return nil, err
		}
		if res.StatusCode == 401 {
			res.Body.Close()
			s.token = ""
			continue
		}
		defer res.Body.Close()
		if res.StatusCode == 429 || res.StatusCode == 200 {
			at := time.Now()
			status = skyBudget(at, status.Remaining, res.Header, res.StatusCode, q.cost)
			if spent > 0 && status.Status == "Online" {
				status.Next = minTime(at.Add(status.Next.Sub(at)*time.Duration(spent+q.cost)/time.Duration(q.cost)), at.UTC().Truncate(24*time.Hour).Add(24*time.Hour+time.Second))
			}
		}
		if res.StatusCode != 200 {
			return nil, fmt.Errorf("states HTTP %d", res.StatusCode)
		}
		rows, err := decodeSky(res.Body, q, c.Flights, time.Now())
		if err == nil && q.area != nil && len(skyBoxes(*q.area)) == 1 {
			recordArea(ctx, *q.area, rows)
		}
		if err != nil && status.Status == "Online" {
			status.Status = "Request failed"
		}
		return rows, err
	}
	status.Status = "Auth failed"
	return nil, errors.New("states authorization failed")
}

func decodeSky(r io.Reader, q skyQuery, flights []string, now time.Time) ([]Plane, error) {
	var data struct {
		Time   int64
		States [][]any
	}
	if err := json.NewDecoder(io.LimitReader(r, 12<<20)).Decode(&data); err != nil {
		return nil, err
	}
	if data.Time == 0 {
		return nil, errors.New("missing OpenSky timestamp")
	}
	var out []Plane
	for _, v := range data.States {
		if len(v) < 11 {
			continue
		}
		hex, _ := v[0].(string)
		flight, _ := v[1].(string)
		ts, ok := v[3].(float64)
		lon, okLon := v[5].(float64)
		lat, okLat := v[6].(float64)
		at := time.Unix(int64(ts), 0).UTC()
		hex = strings.ToLower(hex)
		flight = strings.ToUpper(strings.TrimSpace(flight))
		if !ok || !okLon || !okLat || math.Abs(lat) > 90 || math.Abs(lon) > 180 || len(hex) != 6 || !hexPattern.MatchString(hex) || now.Sub(at) > 60*time.Second || at.Sub(now) > 30*time.Second {
			continue
		}
		if !flightPattern.MatchString(flight) {
			flight = ""
		}
		p := Plane{Hex: hex, Flight: flight, At: at, Lon: lon, Lat: lat, Source: "OpenSky"}
		if q.area != nil {
			if !insideArea(*q.area, p) {
				continue
			}
		} else if !matchesTarget(flights, p) || !slices.Contains(q.params["icao24"], hex) {
			continue
		}
		if alt, ok := v[7].(float64); ok {
			alt = math.Round(alt / 0.3048)
			p.Alt = &alt
		}
		if ground, ok := v[8].(bool); ok {
			p.Ground = &ground
		}
		if speed, ok := v[9].(float64); ok {
			speed = math.Round(speed*36000/1852) / 10
			p.Speed = &speed
		}
		if track, ok := v[10].(float64); ok {
			p.Track = &track
		}
		out = append(out, p)
	}
	return out, nil
}
