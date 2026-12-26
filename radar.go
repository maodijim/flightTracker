package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image/png"
	"io"
	"log"
	"math"
	"net/http"
	"sort"
	"strconv"
	"time"
)

type radarTile struct{ X, Y int }
type radarTarget struct {
	weatherPoint
	radius int
}

// Test the nearest point of each candidate tile against a spherical cap.
func radarCoverage(targets []radarTarget, zoom int) []radarTile {
	n := 1 << zoom
	scale := float64(n) / (2 * math.Pi)
	scores := map[radarTile]float64{}
	for _, p := range targets {
		lat := p.Lat * math.Pi / 180
		x := (p.Lon + 180) / 360 * float64(n)
		r := float64(p.radius) / 3440.065
		dx := float64(n) / 2
		if math.Abs(lat)+r < math.Pi/2 {
			dx = scale * math.Asin(math.Sin(r)/math.Cos(lat))
		}
		y := func(a float64) int {
			return int(float64(n)/2 - scale*math.Asinh(math.Tan(max(-1.48442223, min(1.48442223, a)))))
		}
		for i := int(math.Floor(x - dx)); i <= int(x+dx); i++ {
			dlon := max(0., float64(i)-x, x-float64(i+1)) / scale
			for j := max(0, y(lat+r)); j <= min(n-1, y(lat-r)); j++ {
				edge := func(k int) float64 { return math.Atan(math.Sinh(math.Pi - float64(k)/scale)) }
				near := max(edge(j+1), min(edge(j), math.Atan2(math.Sin(lat), math.Cos(lat)*math.Cos(dlon))))
				d := math.Acos(min(1., math.Sin(lat)*math.Sin(near)+math.Cos(lat)*math.Cos(near)*math.Cos(dlon)))
				t := radarTile{(i + n) % n, j}
				if old, ok := scores[t]; d <= r && (!ok || d < old) {
					scores[t] = d
				}
			}
		}
	}
	tiles := make([]radarTile, 0, len(scores))
	for t := range scores {
		tiles = append(tiles, t)
	}
	sort.Slice(tiles, func(i, j int) bool {
		a, b := tiles[i], tiles[j]
		if scores[a] != scores[b] {
			return scores[a] < scores[b]
		}
		if a.X != b.X {
			return a.X < b.X
		}
		return a.Y < b.Y
	})
	return tiles
}

func radarDownload(ctx context.Context, path string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", path, nil)
	if err != nil {
		return nil, err
	}
	res, err := weatherClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("RainViewer: %s", res.Status)
	}
	return io.ReadAll(io.LimitReader(res.Body, 1<<20))
}

func (s *server) archiveRadar(ctx context.Context, p weatherPolicy) error {
	var enabled bool
	if err := s.db.QueryRow(ctx, `SELECT record_weather FROM tracker_config WHERE id`).Scan(&enabled); err != nil || !enabled || (!p.Areas && !p.Aircraft) {
		return err
	}
	data, err := radarDownload(ctx, "https://api.rainviewer.com/public/weather-maps.json")
	if err != nil {
		return err
	}
	var index struct {
		Radar struct {
			Past []struct {
				Time int64
				Path string
			}
		}
	}
	if err = json.Unmarshal(data, &index); err != nil {
		return err
	}
	s.mu.RLock()
	c := s.config.resolved()
	s.mu.RUnlock()
	for i := len(index.Radar.Past) - 1; i >= 0; i-- {
		f := index.Radar.Past[i]
		at := time.Unix(f.Time, 0)
		var targets []radarTarget
		if p.Areas {
			for _, a := range c.Areas {
				targets = append(targets, radarTarget{weatherPoint{a.Lat, a.Lon}, p.AreaNM})
			}
		}
		if p.Aircraft && len(c.activeFlights()) > 0 {
			rows, err := s.db.Query(ctx, `SELECT DISTINCT ON(hex,date_trunc('minute',observed)) ST_Y(point::geometry),ST_X(point::geometry) FROM positions WHERE observed >= $1 AND observed < $2 AND (aircraft->>'Flight'=ANY($3::text[]) OR '@'||upper(hex)=ANY($3::text[])) ORDER BY hex,date_trunc('minute',observed),observed DESC`, at.Add(-2*time.Minute), at.Add(10*time.Minute), c.activeFlights())
			if err != nil {
				return err
			}
			for rows.Next() {
				var q weatherPoint
				if err := rows.Scan(&q.Lat, &q.Lon); err != nil {
					rows.Close()
					return err
				}
				targets = append(targets, radarTarget{q, p.AircraftNM})
			}
			if err := rows.Err(); err != nil {
				return err
			}
		}
		var saved []radarTile
		err = s.db.QueryRow(ctx, `SELECT coalesce(jsonb_agg(jsonb_build_object('X',x,'Y',y)),'[]') FROM radar_tiles WHERE observed=$1 AND zoom=$2`, at, p.Zoom).Scan(&saved)
		if err != nil {
			return err
		}
		existing := map[radarTile]bool{}
		for _, t := range saved {
			existing[t] = true
		}
		var count int
		if err = s.db.QueryRow(ctx, `SELECT count(*) FROM radar_tiles WHERE observed=$1`, at).Scan(&count); err != nil {
			return err
		}
		for _, tile := range radarCoverage(targets, p.Zoom) {
			if count >= p.MaxTiles {
				break
			}
			if existing[tile] {
				continue
			}
			if err := s.db.QueryRow(ctx, `SELECT record_weather FROM tracker_config WHERE id`).Scan(&enabled); err != nil || !enabled || p != s.weatherConfig() {
				return err
			}
			url := fmt.Sprintf("https://tilecache.rainviewer.com%s/256/%d/%d/%d/2/1_1.png", f.Path, p.Zoom, tile.X, tile.Y)
			b, err := radarDownload(ctx, url)
			if err != nil {
				return err
			}
			cfg, err := png.DecodeConfig(bytes.NewReader(b))
			if err != nil || cfg.Width != 256 || cfg.Height != 256 {
				return fmt.Errorf("unexpected radar image")
			}
			_, err = s.db.Exec(ctx, `INSERT INTO radar_tiles(observed,x,y,png,zoom) SELECT $1::timestamptz,$2::int,$3::int,$4::bytea,$5::int FROM tracker_config WHERE id AND record_weather ON CONFLICT DO NOTHING`, at, tile.X, tile.Y, b, p.Zoom)
			if err != nil {
				return err
			}
			count++
		}
	}
	return nil
}

func (s *server) recordRadar() {
	var last time.Time
	for {
		p := s.weatherConfig()
		if time.Since(last) >= time.Duration(p.RadarMinutes)*time.Minute {
			last = time.Now()
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
			err := s.archiveRadar(ctx, p)
			cancel()
			if err != nil {
				log.Printf("radar recording: %v", err)
			}
		}
		time.Sleep(10 * time.Second)
	}
}
func (s *server) radarIndex(w http.ResponseWriter, r *http.Request) {
	start, err := time.Parse(time.RFC3339, r.URL.Query().Get("start"))
	if err != nil {
		http.Error(w, "Invalid time", 400)
		return
	}
	var data json.RawMessage
	err = s.db.QueryRow(r.Context(), `SELECT coalesce(jsonb_agg(f ORDER BY f.time),'[]') FROM (SELECT extract(epoch FROM observed)::bigint AS time,jsonb_agg(jsonb_build_array(x,y,zoom) ORDER BY zoom) AS tiles FROM radar_tiles WHERE observed >= $1 AND observed < $2 GROUP BY observed) f`, start.Add(-15*time.Minute), start.Add(time.Hour)).Scan(&data)
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, data)
}
func (s *server) radarPNG(w http.ResponseWriter, r *http.Request) {
	t, e1 := strconv.ParseInt(r.PathValue("time"), 10, 64)
	x, e2 := strconv.Atoi(r.PathValue("x"))
	y, e3 := strconv.Atoi(r.PathValue("y"))
	z := 7
	if r.URL.Query().Has("z") {
		z, _ = strconv.Atoi(r.URL.Query().Get("z"))
	}
	if e1 != nil || e2 != nil || e3 != nil || t < 0 || t > 253402300799 || x < 0 || x > 127 || y < 0 || y > 127 || z < 4 || z > 7 {
		http.NotFound(w, r)
		return
	}
	var b []byte
	if err := s.db.QueryRow(r.Context(), `SELECT png FROM radar_tiles WHERE observed=$1 AND x=$2 AND y=$3 AND zoom=$4`, time.Unix(t, 0), x, y, z).Scan(&b); err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Write(b)
}
