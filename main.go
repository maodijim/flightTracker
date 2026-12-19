package main

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"github.com/jackc/pgx/v5/pgxpool"
	"io/fs"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

//go:embed web
var assets embed.FS

//go:embed schema.sql
var schema string

type server struct {
	db       *pgxpool.Pool
	mu       sync.RWMutex
	config   Config
	savedKey string
	status   map[string]string
	updated  time.Time
}

func main() {
	if len(os.Args) == 2 && os.Args[1] == "healthcheck" {
		probe := http.Client{Timeout: 4 * time.Second}
		res, err := probe.Get("http://127.0.0.1:8080/api/state")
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
	if _, err = db.Exec(ctx, schema); err != nil {
		log.Fatal(err)
	}
	s := &server{db: db, config: Config{Lat: 22.308, Lon: 113.918, Radius: 35}}
	err = db.QueryRow(ctx, `INSERT INTO tracker_config(id,settings) VALUES(true,$1) ON CONFLICT(id) DO UPDATE SET id=true RETURNING settings,airplanes_key`, s.config).Scan(&s.config, &s.savedKey)
	if err != nil {
		log.Fatal(err)
	}
	go s.collect()
	mux := http.NewServeMux()
	files, _ := fs.Sub(assets, "web")
	mux.Handle("GET /", http.FileServerFS(files))
	mux.HandleFunc("GET /api/state", s.state)
	mux.HandleFunc("GET /api/history/{hex}", s.history)
	mux.HandleFunc("PUT /api/config", s.configure)
	mux.HandleFunc("PUT /api/airplanes-key", s.changeKey)
	mux.HandleFunc("DELETE /api/airplanes-key", s.changeKey)
	addr := os.Getenv("ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	log.Print("Flight tracker: http://", addr)
	h := http.Server{Addr: addr, Handler: http.NewCrossOriginProtection().Handler(mux), ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second}
	log.Fatal(h.ListenAndServe())
}

func (s *server) collect() {
	tick := time.NewTicker(12 * time.Second)
	defer tick.Stop()
	cleanup := time.NewTicker(time.Hour)
	defer cleanup.Stop()
	for {
		s.sample()
		select {
		case <-tick.C:
		case <-cleanup.C:
			if _, err := s.db.Exec(context.Background(), `DELETE FROM positions WHERE observed<now()-interval '7 days'; DELETE FROM events WHERE observed<now()-interval '7 days'`); err != nil {
				log.Print(err)
			}
			<-tick.C
		}
	}
}

func (s *server) sample() {
	s.mu.RLock()
	c, key := s.config, s.savedKey
	s.mu.RUnlock()
	if key == "" {
		key = os.Getenv("AIRPLANES_API_KEY")
	}
	sources := []provider{{"adsb.lol", "https://api.adsb.lol/v2/", ""}}
	status := map[string]string{"Airplanes.live": "未配置密钥"}
	if key != "" {
		sources = append(sources, provider{"Airplanes.live", "https://api.airplanes.live/v2/", key})
	}
	type result struct {
		name   string
		planes []Plane
		err    error
	}
	ch := make(chan result, len(sources))
	for _, source := range sources {
		go func() {
			start := time.Now()
			planes, err := source.fetch(fmt.Sprintf("point/%.5f/%.5f/%d", c.Lat, c.Lon, c.Radius))
			if c.Flight != "" {
				time.Sleep(time.Until(start.Add(1100 * time.Millisecond)))
				more, e := source.fetch("callsign/" + c.Flight)
				if e != nil {
					err = e
				}
				for _, p := range more {
					if p.Flight == c.Flight {
						planes = append(planes, p)
					}
				}
			}
			ch <- result{source.name, planes, err}
		}()
	}
	all := map[string]Plane{}
	for range sources {
		r := <-ch
		status[r.name] = "在线"
		if r.err != nil {
			log.Println(r.name, r.err)
			status[r.name] = "请求异常"
		}
		for _, p := range r.planes {
			merge(all, p)
		}
	}
	batch := make([]Plane, 0, len(all))
	for _, p := range all {
		batch = append(batch, p)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := s.db.Exec(ctx, saveBatch, batch); err != nil {
		log.Print(err)
		status["PostgreSQL"] = "写入失败"
	}
	s.mu.Lock()
	s.status = status
	s.updated = time.Now()
	s.mu.Unlock()
}

// The previous row is read from the statement snapshot, before the insert.
// Only new, ordered observations with known ground state can produce an event.
const saveBatch = `WITH incoming AS (
 SELECT v->>'Hex' hex,(v->>'At')::timestamptz observed,
 ST_SetSRID(ST_MakePoint((v->>'Lon')::float8,(v->>'Lat')::float8),4326)::geography point,v aircraft
 FROM jsonb_array_elements($1::jsonb) v
), added AS (
 INSERT INTO positions SELECT * FROM incoming ON CONFLICT DO NOTHING RETURNING *
)
INSERT INTO events(observed,payload)
SELECT a.observed,jsonb_build_object('Kind',CASE WHEN (a.aircraft->>'Ground')::bool THEN '降落' ELSE '起飞' END,'Plane',a.aircraft)
FROM added a CROSS JOIN LATERAL (
 SELECT observed,aircraft FROM positions WHERE hex=a.hex AND observed>a.observed-interval '90 seconds'
 AND aircraft->>'Ground' IS NOT NULL ORDER BY observed DESC LIMIT 1
) prev WHERE prev.observed<a.observed AND prev.aircraft->>'Ground' <> a.aircraft->>'Ground'`

func fail(w http.ResponseWriter, err error) {
	log.Print(err)
	http.Error(w, "数据库操作失败", 500)
}
func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}

func (s *server) configure(w http.ResponseWriter, r *http.Request) {
	var c Config
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&c) != nil {
		http.Error(w, "无效参数", 400)
		return
	}
	c.Flight = strings.ToUpper(strings.TrimSpace(c.Flight))
	if c.Lat < -85 || c.Lat > 85 || c.Lon < -180 || c.Lon > 180 || c.Radius < 1 || c.Radius > 250 || (c.Flight != "" && !flightPattern.MatchString(c.Flight)) {
		http.Error(w, "请检查坐标、范围和呼号", 400)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.db.Exec(r.Context(), "UPDATE tracker_config SET settings=$1", c); err != nil {
		fail(w, err)
		return
	}
	s.config = c
	reply(w, c)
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
	if _, err := s.db.Exec(r.Context(), `UPDATE tracker_config SET airplanes_key=$1 WHERE id`, input.Key); err != nil {
		http.Error(w, "密钥更新失败", 500)
		return
	}
	s.savedKey = input.Key
	reply(w, map[string]bool{"saved": input.Key != ""})
}

func (s *server) state(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	saved := s.savedKey != ""
	c, status, at := s.config, s.status, s.updated
	s.mu.RUnlock()
	var planes, events json.RawMessage
	err := s.db.QueryRow(r.Context(), `WITH latest AS (
 SELECT DISTINCT ON(hex) * FROM positions WHERE observed>now()-interval '60 seconds' ORDER BY hex,observed DESC
 ) SELECT coalesce(jsonb_agg(aircraft ORDER BY aircraft->>'Flight'),'[]'),
 (SELECT coalesce(jsonb_agg(payload || jsonb_build_object('ID',id) ORDER BY id DESC),'[]') FROM (SELECT * FROM events ORDER BY id DESC LIMIT 50) e)
 FROM latest WHERE ST_DWithin(point,ST_SetSRID(ST_MakePoint($1,$2),4326)::geography,$3) OR ($4::text<>'' AND aircraft->>'Flight'=$4)`, c.Lon, c.Lat, c.Radius*1852, c.Flight).Scan(&planes, &events)
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, map[string]any{"keySaved": saved, "keyEnv": os.Getenv("AIRPLANES_API_KEY") != "", "config": c, "sources": status, "updated": at, "planes": planes, "events": events})
}

func (s *server) history(w http.ResponseWriter, r *http.Request) {
	hex := r.PathValue("hex")
	if !hexPattern.MatchString(hex) {
		http.Error(w, "无效地址", 400)
		return
	}
	var path json.RawMessage
	err := s.db.QueryRow(r.Context(), `SELECT coalesce(jsonb_agg(aircraft ORDER BY observed),'[]') FROM positions WHERE hex=$1 AND observed>now()-interval '24 hours'`, hex).Scan(&path)
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, path)
}
