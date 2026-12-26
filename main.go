package main

import (
	"context"
	"embed"
	"encoding/json"
	"github.com/jackc/pgx/v5/pgxpool"
	"io/fs"
	"log"
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

//go:embed web
var assets embed.FS

//go:embed schema.sql
var schema string

type server struct {
	weather     weatherGuard
	focused     map[string]focusLease
	adsbKey     string
	adsbAuto    bool
	polling     intervals
	busy        sourceMask
	lastStart   [6]time.Time
	approachDue [6]map[string]time.Time
	dueFlights  [6][]string
	areaStart   [6]time.Time
	rules       policies
	seen        map[string]time.Time
	fallback    fr24Fallback
	fr24Key     string
	exchangeKey string
	sky         *openSky
	skySaved    bool
	pacers      [6]requestPacer
	smart       smartCache
	nextTrack   sourceMask
	writeMu     sync.Mutex
	db          *pgxpool.Pool
	mu          sync.RWMutex
	config      Config
	savedKey    string
	status      map[string]string
	updated     time.Time
}

func main() {
	addr := os.Getenv("ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	secure := os.Getenv("HTTPS") == "true" || os.Getenv("TLS_CERT_FILE") != "" || os.Getenv("TLS_KEY_FILE") != ""
	if len(os.Args) == 2 && os.Args[1] == "healthcheck" {
		res, err := probeState(addr, secure)
		if err != nil {
			log.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusOK {
			log.Fatal(res.Status)
		}
		return
	}
	ctx := context.Background()
	db, err := pgxpool.New(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	if len(os.Args) == 2 && os.Args[1] == "backup-token" {
		token, err := backupToken(ctx, db, false)
		if err != nil {
			log.Fatal(err)
		}
		if _, err := os.Stdout.WriteString(token + "\n"); err != nil {
			log.Fatal(err)
		}
		return
	}
	if _, err = db.Exec(ctx, schema); err != nil {
		log.Fatal(err)
	}
	token, err := backupToken(ctx, db, true)
	if err != nil {
		log.Fatal(err)
	}
	if err := os.Setenv("BACKUP_ADMIN_TOKEN", token); err != nil {
		log.Fatal(err)
	}
	s := &server{db: db, config: Config{Areas: []Area{{Lat: 22.308, Lon: 113.918, Radius: 35}}, Flights: []string{}}}
	if len(os.Args) > 1 && os.Args[1] == "import-archive" {
		if err := s.importTar(ctx, os.Stdin); err != nil {
			log.Fatal(err)
		}
		return
	}
	var raw json.RawMessage
	var creds skyCredentials
	err = db.QueryRow(ctx, `INSERT INTO tracker_config(id,settings) VALUES(true,$1) ON CONFLICT(id) DO UPDATE SET id=true RETURNING settings,airplanes_key,opensky_id,opensky_secret,polling,adsb_key,adsb_auto`, s.config).Scan(&raw, &s.savedKey, &creds.ID, &creds.Secret, &s.polling, &s.adsbKey, &s.adsbAuto)
	if err == nil {
		err = db.QueryRow(ctx, `SELECT exchange_key,fr24_key,source_rules FROM tracker_config WHERE id`).Scan(&s.exchangeKey, &s.fr24Key, &s.rules)
	}
	if s.polling.Exchange == 0 {
		s.polling.Exchange = 30
	}
	if s.adsbAuto {
		s.polling.ADSB = s.adsbDefault()
	}
	s.skySaved = creds.valid()
	s.sky = newOpenSky(creds)
	if err == nil {
		s.config, err = readConfig(raw)
	}
	if err != nil {
		log.Fatal(err)
	}
	var cached string
	if err := db.QueryRow(ctx, `SELECT coalesce((SELECT data FROM airport_cache WHERE id),'')`).Scan(&cached); err != nil {
		log.Print(err)
	} else if cached != "" {
		if index, err := loadStations(cached); err == nil {
			currentAirports.Store(&index)
		} else {
			log.Print(err)
		}
	}
	s.seen = map[string]time.Time{}
	for _, f := range s.config.activeFlights() {
		s.seen[f] = time.Now()
	}
	if err := s.restoreApproaches(ctx); err != nil {
		log.Print("restore approaches: ", err)
	}
	go s.airportUpdates()
	go s.collect()
	if err := s.initWeather(ctx); err != nil {
		log.Fatal(err)
	}
	go s.recordWeather()
	go s.recordRadar()
	go s.deliverAlerts()
	mux := http.NewServeMux()
	files, _ := fs.Sub(assets, "web")
	mux.Handle("GET /", http.FileServerFS(files))
	mux.HandleFunc("GET /api/state", s.state)
	mux.HandleFunc("POST /api/focus", s.focus)
	mux.HandleFunc("POST /api/sdk-route/{hex}", s.sdkRoute)
	mux.HandleFunc("GET /api/history/{hex}", s.history)
	mux.HandleFunc("GET /api/history", s.recordings)
	mux.HandleFunc("GET /api/hooks", s.hooks)
	mux.HandleFunc("POST /api/hooks/{channel}", s.hooks)
	mux.HandleFunc("GET /api/web-search", s.searchSettings)
	mux.HandleFunc("PUT /api/web-search", s.searchSettings)
	mux.HandleFunc("POST /api/route-check", s.checkHandler("https://api.search.brave.com/res/v1/web/search"))
	metadata := s.metadataHandler(aircraftRegistryURL)
	mux.HandleFunc("GET /api/aircraft/{hex}", metadata)
	mux.HandleFunc("GET /api/registration/{registration}", metadata)
	mux.HandleFunc("GET /api/retention", s.retention)
	mux.HandleFunc("POST /api/backup", s.backup)
	mux.HandleFunc("GET /api/backup/progress", backupProgress)
	mux.HandleFunc("GET /api/backup/download/{key}/{name}", downloadBackup)
	mux.HandleFunc("POST /api/restore", s.restoreBackup)
	mux.HandleFunc("GET /api/restore/progress", restoreProgress)
	mux.HandleFunc("PUT /api/retention", s.retention)
	mux.HandleFunc("POST /api/imports/{hex}", s.uploadTrace)
	mux.HandleFunc("POST /api/imports", s.uploadBatch)
	mux.HandleFunc("GET /api/imports", s.importList)
	mux.HandleFunc("GET /api/imports/{id}", s.importReplay)
	mux.HandleFunc("GET /api/airport-near", airportNear)
	mux.HandleFunc("GET /api/airports", mapAirports)
	mux.HandleFunc("GET /api/weather/metar", weatherReports)
	mux.HandleFunc("GET /api/weather/limits", s.weatherLimits)
	mux.HandleFunc("PUT /api/weather/limits", s.weatherLimits)
	mux.HandleFunc("GET /api/weather/surface", s.liveSurface)
	mux.HandleFunc("GET /api/weather/frames", s.liveRadar)
	mux.HandleFunc("GET /api/weather/tiles/{frame}/{z}/{x}/{y}", s.liveRadar)
	mux.HandleFunc("GET /api/weather/record", s.weatherSetting)
	mux.HandleFunc("GET /api/weather/layers", s.weatherLayers)
	mux.HandleFunc("PUT /api/weather/layers", s.weatherLayers)
	mux.HandleFunc("PUT /api/weather/record", s.weatherSetting)
	mux.HandleFunc("GET /api/airports/{code}/replay", s.airportReplay)
	mux.HandleFunc("GET /api/weather/history", s.weatherHistory)
	mux.HandleFunc("GET /api/weather/radar", s.radarIndex)
	mux.HandleFunc("GET /api/weather/radar/{time}/{x}/{y}", s.radarPNG)
	mux.HandleFunc("GET /api/airports/search", searchAirports)
	mux.HandleFunc("GET /api/airports/{code}/summary", s.airportSummary)
	mux.HandleFunc("GET /api/route/{flight}", routeHandler("https://api.adsbdb.com/v0/callsign/"))
	mux.HandleFunc("POST /api/times/{flight}", timesHandler("https://aeroapi.flightaware.com/aeroapi/flights/", os.Getenv("AEROAPI_KEY")))
	mux.HandleFunc("PUT /api/config", s.configure)
	mux.HandleFunc("PUT /api/polling", s.setPolling)
	mux.HandleFunc("PUT /api/airplanes-key", s.changeKey)
	mux.HandleFunc("PUT /api/exchange-key", s.changeKey)
	mux.HandleFunc("PUT /api/fr24-key", s.changeKey)
	mux.HandleFunc("DELETE /api/fr24-key", s.changeKey)
	mux.HandleFunc("DELETE /api/exchange-key", s.changeKey)
	mux.HandleFunc("DELETE /api/airplanes-key", s.changeKey)
	mux.HandleFunc("PUT /api/adsb-key", s.changeKey)
	mux.HandleFunc("DELETE /api/adsb-key", s.changeKey)
	mux.HandleFunc("PUT /api/opensky", s.changeSky)
	mux.HandleFunc("DELETE /api/opensky", s.changeSky)
	h := http.Server{Addr: addr, Handler: http.NewCrossOriginProtection().Handler(mux), ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second}
	if secure {
		log.Fatal(serveHTTPS(&h))
	}
	log.Print("FlightTracker: http://", addr)
	log.Fatal(h.ListenAndServe())
}

func (s *server) collect() {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	cleanup := time.NewTicker(time.Hour)
	defer cleanup.Stop()
	s.sample(time.Now().Truncate(time.Second))
	for {
		select {
		case now := <-tick.C:
			s.sample(now.Truncate(time.Second))
		case <-cleanup.C:
			if _, err := s.db.Exec(context.Background(), cleanupSQL); err != nil {
				log.Print(err)
			}
		}
	}
}

func (s *server) sample(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := s.savedKey
	s.scheduleFR24Fallback(now)
	if key == "" {
		key = os.Getenv("AIRPLANES_API_KEY")
	}
	ready := s.dueSources(now, key != "")
	if ready == 0 {
		return
	}
	c, sky := s.config.resolved(), s.sky
	c.Flights = c.activeFlights()
	targets := s.focusTargets(now)
	plan := s.plan(now, false)
	go func() {
		c = s.includeFocus(c, targets)
		status := s.collectOnce(context.Background(), c, key, sky, ready, plan)
		s.mu.Lock()
		defer s.mu.Unlock()
		s.busy &^= ready
		merged := map[string]string{"Airplanes.live": "No API key"}
		for k, v := range s.status {
			if k != "PostgreSQL" {
				merged[k] = v
			}
		}
		for k, v := range status {
			merged[k] = v
		}
		s.status = merged
		s.updated = time.Now()
	}()
}

func (s *server) collectOnce(ctx context.Context, c Config, key string, sky *openSky, ready sourceMask, plan schedule) map[string]string {
	ctx = context.WithValue(ctx, meterKey{}, s)
	c.Areas = compactAreas(c.Areas)
	if key == "" {
		key = os.Getenv("AIRPLANES_API_KEY")
	}
	s.mu.RLock()
	adsbKey := s.effectiveADSBKey()
	exchangeKey := s.effectiveExchangeKey()
	fiEnabled := s.polling.Fi > 0
	frKey, frPoll := s.fr24Token(), s.polling.FR24
	s.mu.RUnlock()
	sources := map[int]provider{0: {"adsb.lol", "https://api.adsb.lol/v2/", adsbKey}}
	if frKey != "" && frPoll > 0 {
		sources[5] = provider{fr24Name, "https://fr24api.flightradar24.com/api/live/flight-positions/light", frKey}
	}
	if fiEnabled {
		sources[4] = provider{fiName, "https://opendata.adsb.fi/api/", ""}
	}
	status := map[string]string{}
	if key != "" {
		sources[1] = provider{"Airplanes.live", "https://api.airplanes.live/v2/", key}
	}
	if exchangeKey != "" {
		sources[3] = provider{exchangeName, "https://adsbexchange.com/api/aircraft/v2/", exchangeKey}
	}
	type result struct {
		name   string
		planes []Plane
		err    error
	}
	ch := make(chan result, len(sources)+1)
	count := 0
	// Callsign-only initial lookups use the providers that support them.
	if ready&skySource != 0 && sky != nil {
		count++
		go func() {
			rows, err := s.smart.run(ctx, plan.rules[2], plan.query(2, c), func(ctx context.Context, q Config) ([]Plane, error) {
				return s.collectTracking(ctx, q, plan.rules[2], sky.collect)
			})
			ch <- result{"OpenSky", rows, err}
		}()
	}
	for _, i := range []int{4, 0, 1, 3, 5} {
		source, enabled := sources[i]
		if !enabled {
			continue
		}
		if ready&(1<<i) == 0 || (plan.tracking|plan.areas)&(1<<i) == 0 {
			continue
		}
		query := plan.query(i, c)
		if len(query.Flights)+len(query.Areas) == 0 {
			status[source.name] = "Standby"
			continue
		}
		count++
		go func() {
			planes, err := s.smart.run(ctx, plan.rules[i], query, func(ctx context.Context, q Config) ([]Plane, error) {
				return s.collectTracking(ctx, q, plan.rules[i], func(ctx context.Context, request Config) ([]Plane, error) {
					return source.collect(ctx, request, &s.pacers[i])
				})
			})
			ch <- result{source.name, planes, err}
		}()
	}
	all := map[string]Plane{}
	for range count {
		r := <-ch
		if r.err == errSkipped {
			continue
		}
		if r.name != "OpenSky" {
			status[r.name] = "Online"
		}
		if r.err != nil {
			if r.err != errQuota {
				log.Println(r.name, r.err)
			}
			if r.name != "OpenSky" {
				status[r.name] = "Request failed"
				if len(r.planes) > 0 {
					status[r.name] = "Partial data"
				}
				if _, ok := r.err.(*rateLimit); ok {
					if len(r.planes) > 0 {
						status[r.name] = "Partial data · Rate limited"
					} else {
						status[r.name] = "Rate limited"
					}
				}
			}
		}
		for _, p := range r.planes {
			merge(all, p)
		}
	}
	batch := make([]Plane, 0, len(all))
	s.mu.Lock()
	for _, p := range all {
		s.observeFlight(p)
	}
	s.mu.Unlock()
	if sky != nil {
		sky.remember(c.Flights, all)
	}
	for _, p := range all {
		batch = append(batch, p)
	}
	if len(batch) == 0 {
		return status
	}
	// Serialize the previous-ground-state check with the insert across both paths.
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if _, err := s.db.Exec(ctx, enqueueBatch, batch); err != nil {
		log.Print(err)
		status["PostgreSQL"] = "Write failed"
	}
	return status
}

// The previous row is read from the statement snapshot, before the insert.
// Only new, ordered observations with known ground state can produce an event.
const positionInsert = `WITH incoming AS (
 SELECT v->>'Hex' hex,(v->>'At')::timestamptz observed,
 ST_SetSRID(ST_MakePoint((v->>'Lon')::float8,(v->>'Lat')::float8),4326)::geography point,v aircraft
 FROM jsonb_array_elements($1::jsonb) v
), added AS (
 INSERT INTO positions SELECT * FROM incoming ON CONFLICT DO NOTHING RETURNING *
)
`
const saveBatch = positionInsert + eventInsert
const eventInsert = `INSERT INTO events(observed,payload)
SELECT a.observed,jsonb_build_object('Kind',CASE WHEN (a.aircraft->>'Ground')::bool THEN '降落' ELSE '起飞' END,
 'Recovered',a.observed-prev.observed>interval '90 seconds',
 'Plane',CASE WHEN a.aircraft->>'Flight'='' AND a.aircraft->>'Ground'='true' THEN a.aircraft || jsonb_build_object('Flight',prev.aircraft->>'Flight') ELSE a.aircraft END)
FROM added a CROSS JOIN LATERAL (
 SELECT observed,aircraft,point FROM positions WHERE hex=a.hex AND observed>=a.observed-interval '30 minutes'
 AND aircraft->>'Ground' IS NOT NULL ORDER BY observed DESC LIMIT 1
) prev WHERE prev.observed<a.observed AND prev.aircraft->>'Ground' <> a.aircraft->>'Ground'
 AND (a.observed-prev.observed<=interval '90 seconds' OR (
 a.aircraft->>'Ground'='true' AND prev.aircraft->>'Flight'<>'' AND a.aircraft->>'Flight' IN ('',prev.aircraft->>'Flight')
 AND ST_DWithin(prev.point,a.point,least(100*1852,2000+extract(epoch FROM a.observed-prev.observed)*320)::float8)))`

func fail(w http.ResponseWriter, err error) {
	log.Print(err)
	http.Error(w, "数据库操作失败", 500)
}
func (s *server) airportReplay(w http.ResponseWriter, r *http.Request) {
	code := strings.ToUpper(r.PathValue("code"))
	airport := stations()[code]
	if airport == nil {
		http.NotFound(w, r)
		return
	}
	a := Area{Airport: code, Lat: airport.Lat, Lon: airport.Lon, Radius: 15}
	start, err := time.Parse(time.RFC3339, r.URL.Query().Get("start"))
	if err != nil || start.After(time.Now()) {
		http.Error(w, "Invalid start time", http.StatusBadRequest)
		return
	}
	// Include a minute of observations to populate the first frame.
	var points json.RawMessage
	err = s.db.QueryRow(r.Context(), `SELECT coalesce(json_agg(aircraft ORDER BY observed),'[]')
 FROM positions WHERE observed >= $1 AND observed <= $2
 AND observed > now()-(SELECT positions FROM retention)*interval '24 hours'
 AND ST_DWithin(point,ST_SetSRID(ST_MakePoint($3,$4),4326)::geography,$5)`,
		start.Add(-time.Minute), start.Add(time.Hour), a.Lon, a.Lat, a.Radius*1852).Scan(&points)
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, map[string]any{"area": a, "points": points})
}

func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}

func (s *server) configure(w http.ResponseWriter, r *http.Request) {
	var c Config
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&c) != nil {
		http.Error(w, "无效参数", 400)
		return
	}
	if err := c.validate(); err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	s.mu.Lock()
	if c.Revision != s.config.Revision {
		s.mu.Unlock()
		http.Error(w, "配置已更改，请刷新后重试", 409)
		return
	}
	c.Revision++
	if _, err := s.db.Exec(r.Context(), "UPDATE tracker_config SET settings=$1", c); err != nil {
		s.mu.Unlock()
		fail(w, err)
		return
	}
	added, key, sky := newFlights(s.config, c), s.savedKey, s.sky
	s.applyTracking(c, added)
	plan := s.plan(time.Now(), true)
	s.mu.Unlock()
	if len(added) > 0 {
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		s.collectOnce(ctx, Config{Flights: added}, key, sky, adsbSource|airplanesSource|exchangeSource|fiSource|fr24Source, plan)
	}
	reply(w, c)
}

func (s *server) applyTracking(c Config, added []string) {
	s.config = c
	if s.seen == nil {
		s.seen = map[string]time.Time{}
	}
	active := c.activeFlights()
	for f := range s.seen {
		if !slices.Contains(active, f) {
			delete(s.seen, f)
			delete(s.fallback.tracks, f)
			delete(s.fallback.missingReg, f)
			delete(s.fallback.tried, f)
			for _, due := range s.approachDue {
				delete(due, f)
			}
		}
	}
	for _, f := range added {
		s.seen[f] = time.Now()
	}
}

func (s *server) changeKey(w http.ResponseWriter, r *http.Request) {
	var input struct{ Key string }
	if r.Method == http.MethodPut {
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&input) != nil || !validKey.MatchString(input.Key) {
			http.Error(w, "请输入有效的 API Key（不含空格或换行）", 400)
			return
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	adsb := r.URL.Path == "/api/adsb-key"
	exchange := r.URL.Path == "/api/exchange-key"
	fr24 := r.URL.Path == "/api/fr24-key"
	query := `UPDATE tracker_config SET airplanes_key=$1 WHERE id`
	if fr24 {
		query = `UPDATE tracker_config SET fr24_key=$1 WHERE id`
	}
	if exchange {
		query = `UPDATE tracker_config SET exchange_key=$1 WHERE id`
	}
	if adsb {
		query = `UPDATE tracker_config SET adsb_key=$1 WHERE id`
	}
	if _, err := s.db.Exec(r.Context(), query, input.Key); err != nil {
		http.Error(w, "密钥更新失败", 500)
		return
	}
	if fr24 {
		s.fr24Key = input.Key
		s.lastStart[5] = time.Time{}
		s.areaStart[5] = time.Time{}
		s.status = maps.Clone(s.status)
		delete(s.status, fr24Name)
	} else if exchange {
		old := s.effectiveExchangeKey()
		s.exchangeKey = input.Key
		if old != s.effectiveExchangeKey() {
			s.lastStart[3] = time.Time{}
			s.areaStart[3] = time.Time{}
			p := &s.pacers[3]
			p.mu.Lock()
			p.until = time.Time{}
			p.backoff = 0
			p.mu.Unlock()
			s.status = maps.Clone(s.status)
			delete(s.status, exchangeName)
		}
	} else if adsb {
		old := s.effectiveADSBKey()
		s.adsbKey = input.Key
		if s.adsbAuto {
			s.polling.ADSB = s.adsbDefault()
		}
		if old != s.effectiveADSBKey() {
			s.lastStart[0] = time.Time{}
			s.areaStart[0] = time.Time{}
			p := &s.pacers[0]
			p.mu.Lock()
			p.until = time.Time{}
			p.backoff = 0
			p.mu.Unlock()
		}
	} else {
		s.savedKey = input.Key
		s.lastStart[1] = time.Time{}
		s.areaStart[1] = time.Time{}
	}
	reply(w, map[string]bool{"saved": input.Key != ""})
}

func (s *server) state(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	saved := s.savedKey != ""
	exchangeSaved := s.exchangeKey != ""
	frSaved, frEnv := s.fr24Key != "", os.Getenv("FR24_API_TOKEN") != ""
	exchangeEnv := os.Getenv("ADSBEXCHANGE_API_KEY") != ""
	sky, skySaved := s.sky, s.skySaved
	poll := s.polling
	sdk := poll.sdkSettings()
	poll.SDK = &sdk
	sdkStatus := s.fallback.status(sdk, time.Now())
	var missingReg map[string]bool
	if sdk.Interval > 0 && sdk.Mode != "disabled" && sdk.Mode != "area" {
		missingReg = maps.Clone(s.fallback.missingReg)
	}
	arrivals := map[string]string{}
	recovering := !sdk.Fixed && (sdk.Mode == "tracking" || sdk.Mode == "all" || sdk.Mode == "fallback") && sdk.Interval > 0 && !sdkBlocked()
	for i, seconds := range s.polling.trackingIntervals() {
		mode := s.policy(i).Mode
		if !sdk.Fixed && seconds > 0 && mode != "area" && mode != "disabled" {
			recovering = true
		}
	}
	for flight, track := range s.fallback.tracks {
		if label := track.status(time.Now(), recovering); label != "" {
			arrivals[flight] = label
		}
	}
	rules := policies{}
	for i, n := range providerNames {
		rules[n] = s.policy(i)
	}
	adsbSaved, adsbDefault, adsbAuto := s.adsbKey != "", s.adsbDefault(), s.adsbAuto
	skyState := sky.snapshot()
	if sky != nil {
		if next := s.lastStart[2].Add(time.Duration(poll.OpenSky) * time.Second); next.After(skyState.Next) {
			skyState.Next = next
		}
	}
	c, status, at := s.config.resolved(), s.status, s.updated
	focus := s.focused[r.URL.Query().Get("tab")]
	if !time.Now().Before(focus.Until) || !slices.Contains(c.activeFlights(), focus.Flight) {
		focus = focusLease{}
	}
	s.mu.RUnlock()
	status = maps.Clone(status)
	if status == nil {
		status = map[string]string{}
	}
	status[sdkName] = sdkStatus
	switch {
	case !frSaved && !frEnv:
		status[fr24Name] = "No API key"
	case poll.FR24 == 0:
		status[fr24Name] = "Disabled"
	case rules[fr24Name].Mode == "tracking" && len(c.Flights) == 0:
		status[fr24Name] = "No tracked flights"
	case status[fr24Name] == "":
		status[fr24Name] = "Collecting…"
	}
	if poll.Fi == 0 {
		delete(status, fiName)
	} else if status[fiName] == "" {
		status[fiName] = "Collecting…"
	}
	if !exchangeSaved && !exchangeEnv {
		status[exchangeName] = "No API key"
	} else if status[exchangeName] == "" {
		status[exchangeName] = "Collecting…"
	}
	if !saved && os.Getenv("AIRPLANES_API_KEY") == "" {
		status["Airplanes.live"] = "No API key"
	}
	retryAt := map[string]time.Time{}
	for i, name := range map[int]string{0: "adsb.lol", 1: "Airplanes.live", 3: exchangeName, 4: fiName, 5: fr24Name} {
		if name == fr24Name && poll.FR24 == 0 {
			continue
		}
		if until := s.pacers[i].cooldown(); until.After(time.Now()) && status[name] != "No API key" {
			retryAt[name] = until
		}
	}
	counts, err := s.usage(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	for n, p := range rules {
		u := counts[n]
		label := ""
		if p.Mode == "disabled" {
			label = "Disabled"
		} else if p.Daily > 0 && u.Today >= p.Daily || p.Monthly > 0 && u.Month >= p.Monthly {
			label = "Request limit reached"
		}
		if label != "" {
			delete(retryAt, n)
			if n == "OpenSky" {
				skyState.Status = label
			} else {
				status[n] = label
			}
		}
	}
	markerSeconds := poll.markerSeconds(status, skyState.Status, rules, retryAt)
	var planes, recent, events, lastKnown json.RawMessage
	err = s.db.QueryRow(r.Context(), `WITH latest AS (
 SELECT DISTINCT ON(hex) *, observed>now()-interval '60 seconds' AS live FROM positions WHERE observed>now()-$6::int*interval '1 second' ORDER BY hex,observed DESC
 ) SELECT coalesce(jsonb_agg(aircraft ORDER BY aircraft->>'Flight') FILTER (WHERE live),'[]'),
 coalesce(jsonb_agg(aircraft) FILTER (WHERE NOT live),'[]'),
 (SELECT coalesce(jsonb_agg(payload || jsonb_build_object('ID',id) ORDER BY id DESC),'[]') FROM (SELECT * FROM events ORDER BY id DESC LIMIT 50) e),
 (SELECT coalesce(jsonb_object_agg(f,prev.aircraft),'{}') FROM unnest($2::text[]) AS flights(f)
 CROSS JOIN LATERAL (SELECT aircraft FROM positions WHERE (aircraft->>'Flight'=f OR hex=lower(substring(f from '^@(.+)$'))) AND observed>now()-(SELECT positions FROM retention)*interval '24 hours' ORDER BY observed DESC LIMIT 1) prev)
 FROM latest WHERE aircraft->>'Flight'=ANY($2::text[]) OR ('@'||upper(hex))=ANY($2::text[]) OR ST_DWithin(point,(SELECT point FROM latest WHERE hex=$3 AND (aircraft->>'Flight'=$4 OR '@'||upper(hex)=$4)),$5) OR EXISTS (
 SELECT 1 FROM jsonb_to_recordset($1::jsonb) AS a("Lat" float8,"Lon" float8,"Radius" int)
 WHERE ST_DWithin(point,ST_SetSRID(ST_MakePoint(a."Lon",a."Lat"),4326)::geography,a."Radius"*1852))`, c.Areas, c.Flights, focus.Hex, focus.Flight, focusRadius*1852, markerSeconds).Scan(&planes, &recent, &events, &lastKnown)
	if err != nil {
		fail(w, err)
		return
	}
	airports := make([]*station, len(c.Areas))
	index := stations()
	for i, a := range c.Areas {
		airports[i] = index[a.Airport]
	}
	reply(w, map[string]any{"sdkMissingRegistration": missingReg, "recent": recent, "markerSeconds": markerSeconds, "arrivals": arrivals, "usage": counts, "rules": rules, "areaCount": len(compactAreas(c.Areas)), "fr24Saved": frSaved, "fr24Env": frEnv, "exchangeSaved": exchangeSaved, "exchangeEnv": exchangeEnv, "lastKnown": lastKnown, "adsbSaved": adsbSaved, "adsbDefault": adsbDefault, "adsbAuto": adsbAuto, "adsbEnv": os.Getenv("ADSB_LOL_API_KEY") != "", "retryAt": retryAt, "polling": poll, "openSky": skyState, "skySaved": skySaved, "skyEnv": skyEnv().valid(), "timesEnabled": os.Getenv("AEROAPI_KEY") != "", "airports": airports, "keySaved": saved, "keyEnv": os.Getenv("AIRPLANES_API_KEY") != "", "config": c, "sources": status, "updated": at, "planes": planes, "events": events})
}

func (s *server) recordings(w http.ResponseWriter, r *http.Request) {
	q := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("q")))
	if len(q) > 256 {
		http.Error(w, "Invalid search", 400)
		return
	}
	var data json.RawMessage
	err := s.db.QueryRow(r.Context(), `SELECT coalesce(jsonb_agg(enriched ORDER BY observed DESC),'[]') FROM (SELECT * FROM (
 SELECT DISTINCT ON(hex,aircraft->>'Flight') aircraft || jsonb_build_object('Metadata',to_jsonb(m)) AS enriched,observed FROM positions `+registryJoin+`
 WHERE observed>now()-(SELECT positions FROM retention)*interval '24 hours' AND `+registryMatch+`
 ORDER BY hex,aircraft->>'Flight',observed DESC) recordings ORDER BY observed DESC LIMIT 100) recent`, q).Scan(&data)
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, data)
}

func (s *server) history(w http.ResponseWriter, r *http.Request) {
	hex := r.PathValue("hex")
	if !hexPattern.MatchString(hex) {
		http.Error(w, "无效地址", 400)
		return
	}
	var path json.RawMessage
	days := map[string]int{"all": 3650, "7": 7}[r.URL.Query().Get("days")]
	if days == 0 {
		days = 1
	}
	err := s.db.QueryRow(r.Context(), `SELECT coalesce(jsonb_agg(aircraft ORDER BY observed),'[]') FROM positions WHERE hex=$1 AND observed>now()-least($2::int,(SELECT positions FROM retention))*interval '24 hours'`, hex, days).Scan(&path)
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, path)
}
