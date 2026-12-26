package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"
)

func (s *server) weatherLayers(w http.ResponseWriter, r *http.Request) {
	var layers json.RawMessage
	row := `SELECT weather_layers FROM tracker_config WHERE id`
	var args []any
	if r.Method == http.MethodPut {
		var change struct {
			Layer   string
			Enabled *bool
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 256)).Decode(&change) != nil || change.Enabled == nil ||
			(change.Layer != "radar" && change.Layer != "surface" && change.Layer != "metar") {
			http.Error(w, "Invalid weather layer", http.StatusBadRequest)
			return
		}
		row = `UPDATE tracker_config SET weather_layers=weather_layers || jsonb_build_object($1::text,$2::boolean) WHERE id RETURNING weather_layers`
		args = []any{change.Layer, *change.Enabled}
	}
	if err := s.db.QueryRow(r.Context(), row, args...).Scan(&layers); err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	reply(w, layers)
}

func (s *server) weatherSetting(w http.ResponseWriter, r *http.Request) {
	var enabled bool
	if r.Method == http.MethodPut {
		var setting *bool
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 64)).Decode(&setting) != nil || setting == nil {
			http.Error(w, "Expected boolean", 400)
			return
		}
		if _, err := s.db.Exec(r.Context(), `UPDATE tracker_config SET record_weather=$1 WHERE id`, *setting); err != nil {
			fail(w, err)
			return
		}
	}
	var last *time.Time
	if err := s.db.QueryRow(r.Context(), `SELECT record_weather,(SELECT max(observed) FROM weather_history) FROM tracker_config WHERE id`).Scan(&enabled, &last); err != nil {
		fail(w, err)
		return
	}
	reply(w, map[string]any{"enabled": enabled, "last": last})
}

func (s *server) weatherHistory(w http.ResponseWriter, r *http.Request) {
	start, err := time.Parse(time.RFC3339, r.URL.Query().Get("start"))
	if err != nil {
		http.Error(w, "Invalid time", 400)
		return
	}
	var data json.RawMessage
	err = s.db.QueryRow(r.Context(), `SELECT coalesce(jsonb_agg(h ORDER BY observed DESC),'[]') FROM weather_history h WHERE observed >= $1 AND observed < $2`, start.Add(-15*time.Minute), start.Add(time.Hour)).Scan(&data)
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, data)
}

type weatherPoint struct{ Lat, Lon float64 }

func areaSamples(a Area) []weatherPoint {
	points := []weatherPoint{{a.Lat, a.Lon}}
	delta := float64(a.Radius) / 90
	for _, angle := range []float64{0, math.Pi / 2, math.Pi, 3 * math.Pi / 2} {
		lat := a.Lat + delta*math.Cos(angle)
		lon := a.Lon + delta*math.Sin(angle)/math.Cos(a.Lat*math.Pi/180)
		points = append(points, weatherPoint{lat, math.Mod(lon+540, 360) - 180})
	}
	return points
}

type weatherSample struct {
	weatherPoint
	Current json.RawMessage `json:"current"`
}

func fetchSurface(ctx context.Context, points []weatherPoint) ([]weatherSample, error) {
	var lat, lon []string
	for _, p := range points {
		lat = append(lat, fmt.Sprintf("%.4f", p.Lat))
		lon = append(lon, fmt.Sprintf("%.4f", p.Lon))
	}
	query := url.Values{"latitude": {strings.Join(lat, ",")}, "longitude": {strings.Join(lon, ",")}, "current": {"temperature_2m,wind_speed_10m,wind_direction_10m,cloud_cover,visibility,precipitation"}}
	req, err := http.NewRequestWithContext(ctx, "GET", "https://api.open-meteo.com/v1/forecast?"+query.Encode(), nil)
	if err != nil {
		return nil, err
	}
	res, err := weatherClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("Open-Meteo: %s", res.Status)
	}
	var samples []weatherSample
	decoder := json.NewDecoder(io.LimitReader(res.Body, 2<<20))
	if len(points) == 1 {
		samples = make([]weatherSample, 1)
		err = decoder.Decode(&samples[0])
	} else {
		err = decoder.Decode(&samples)
	}
	if err != nil || len(samples) != len(points) {
		return nil, fmt.Errorf("invalid Open-Meteo response")
	}
	for i := range samples {
		samples[i].weatherPoint = points[i]
	}
	return samples, nil
}

func (s *server) collectWeather(ctx context.Context) error {
	var due bool
	if err := s.db.QueryRow(ctx, `SELECT record_weather AND NOT EXISTS(SELECT FROM weather_history WHERE observed>now()-$1::int*interval '1 minute') FROM tracker_config WHERE id`, s.weatherConfig().SurfaceMinutes).Scan(&due); err != nil || !due {
		return err
	}
	s.mu.RLock()
	c := s.config.resolved()
	s.mu.RUnlock()
	var points []weatherPoint
	for _, a := range c.Areas {
		points = append(points, areaSamples(a)...)
	}
	rows, err := s.db.Query(ctx, `SELECT DISTINCT ON(hex) ST_Y(point::geometry),ST_X(point::geometry) FROM positions WHERE observed>now()-interval '2 minutes' AND (aircraft->>'Flight'=ANY($1::text[]) OR '@'||upper(hex)=ANY($1::text[])) ORDER BY hex,observed DESC`, c.activeFlights())
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var p weatherPoint
		if err := rows.Scan(&p.Lat, &p.Lon); err != nil {
			return err
		}
		points = append(points, p)
	}
	if err := rows.Err(); err != nil || len(points) == 0 {
		return err
	}
	at := time.Now().UTC()
	var samples []weatherSample
	for len(points) > 0 {
		n := min(50, len(points))
		batch, err := fetchSurface(ctx, points[:n])
		if err != nil {
			return err
		}
		samples = append(samples, batch...)
		points = points[n:]
	}
	_, err = s.db.Exec(ctx, `INSERT INTO weather_history SELECT $1::timestamptz,$2::jsonb FROM tracker_config WHERE id AND record_weather`, at, samples)
	return err
}

func (s *server) recordWeather() {
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		err := s.collectWeather(ctx)
		cancel()
		if err != nil {
			log.Printf("weather recording: %v", err)
			time.Sleep(2 * time.Minute)
		} else {
			time.Sleep(15 * time.Second)
		}
	}
}
