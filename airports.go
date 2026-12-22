package main

import (
	"context"
	_ "embed"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// OurAirports public domain snapshot: IATA, ICAO, name, latitude, longitude.
//
//go:embed airports.csv
var airportCSV string

type station struct {
	IATA, ICAO, Name string
	Lat, Lon         float64
	Elevation        float64
}

type airportIndex map[string]*station

var currentAirports atomic.Pointer[airportIndex]

func init() {
	index, err := loadStations(airportCSV)
	if err != nil {
		panic(err)
	}
	currentAirports.Store(&index)
}

func stations() airportIndex { return *currentAirports.Load() }

func (s *server) airportSummary(w http.ResponseWriter, r *http.Request) {
	a := stations()[strings.ToUpper(r.PathValue("code"))]
	if a == nil {
		http.NotFound(w, r)
		return
	}
	hours := 24
	if raw := r.URL.Query().Get("hours"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 3650*24 {
			http.Error(w, "Invalid hours", http.StatusBadRequest)
			return
		}
		hours = n
	}
	var summary json.RawMessage
	err := s.db.QueryRow(r.Context(), `WITH settings AS (
 SELECT events AS days, least(events*24,$3::int) AS hours FROM retention
), nearby AS (
 SELECT observed, payload->>'Kind' AS kind, payload#>>'{Plane,Hex}' AS hex,
        CASE WHEN $4::boolean THEN payload->'Plane' END AS plane
 FROM events WHERE observed BETWEEN now()-(SELECT hours FROM settings)*interval '1 hour' AND now()
 AND ST_DWithin(ST_MakePoint((payload#>>'{Plane,Lon}')::float8,(payload#>>'{Plane,Lat}')::float8)::geography,
                ST_MakePoint($1,$2)::geography,3000)
), movements AS (
 SELECT *, observed-lag(observed) OVER (PARTITION BY hex,kind ORDER BY observed) AS gap FROM nearby
), unique_events AS (
 SELECT *, least(23,floor(extract(epoch FROM now()-observed)/(150*(SELECT hours FROM settings)))::int) AS age
 FROM movements WHERE gap IS NULL OR gap>interval '30 minutes'
), hourly AS (
 SELECT age, count(*) FILTER (WHERE kind='降落') AS landings,
             count(*) FILTER (WHERE kind='起飞') AS takeoffs
 FROM generate_series(0,23) AS hours(age) LEFT JOIN unique_events USING(age) GROUP BY age
)
SELECT json_build_object('end',now(),'hours',(SELECT hours FROM settings),'days',(SELECT days FROM settings),
 'landings',sum(landings),'takeoffs',sum(takeoffs),
 'aircraft',(SELECT count(DISTINCT hex) FROM unique_events),
 'flights',CASE WHEN $4 THEN (SELECT json_agg(json_build_object(
    'at',observed,'landing',kind='降落','plane',plane) ORDER BY observed DESC)
    FROM unique_events WHERE kind IN ('降落','起飞')) END,
 'bins',json_agg(json_build_array(landings,takeoffs) ORDER BY age DESC)) FROM hourly`,
		a.Lon, a.Lat, hours, r.URL.Query().Get("flights") == "1").Scan(&summary)
	if err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	reply(w, summary)
}

func searchAirports(w http.ResponseWriter, r *http.Request) {
	reply(w, airportSuggestions(r.URL.Query().Get("q")))
}

func airportSuggestions(query string) []*station {
	q := strings.ToUpper(strings.TrimSpace(query))
	results := []*station{}
	if len(q) < 2 || len(q) > 256 {
		return results
	}
	var groups [5][]*station
	for code, a := range stations() {
		if a.IATA != "" && code != a.IATA {
			continue
		}
		rank := 0
		switch {
		case a.IATA == q || a.ICAO == q:
		case strings.HasPrefix(a.IATA, q):
			rank = 1
		case strings.HasPrefix(a.ICAO, q):
			rank = 2
		default:
			name := strings.ToUpper(a.Name)
			if !strings.Contains(name, q) {
				continue
			}
			rank = 3
			if !strings.HasPrefix(name, q) {
				rank++
			}
		}
		groups[rank] = append(groups[rank], a)
	}
	for _, group := range groups {
		slices.SortFunc(group, func(a, b *station) int {
			if (a.IATA == "") != (b.IATA == "") {
				return len(b.IATA) - len(a.IATA)
			}
			return strings.Compare(a.IATA+a.ICAO, b.IATA+b.ICAO)
		})
		results = append(results, group[:min(len(group), 8-len(results))]...)
		if len(results) == 8 {
			break
		}
	}
	return results
}

func mapAirports(w http.ResponseWriter, r *http.Request) {
	var bounds [4]float64
	for i, key := range []string{"south", "north", "west", "east"} {
		v, err := strconv.ParseFloat(r.URL.Query().Get(key), 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			http.Error(w, "Invalid bounds", 400)
			return
		}
		bounds[i] = v
	}
	south, north, west, east := bounds[0], bounds[1], bounds[2], bounds[3]
	result := []*station{}
	for code, a := range stations() {
		if a.IATA != "" && code != a.IATA || a.Lat < south || a.Lat > north {
			continue
		}
		lon := a.Lon + 360*math.Ceil((west-a.Lon)/360)
		if lon <= east {
			result = append(result, a)
		}
	}
	reply(w, result)
}

func loadStations(data string) (airportIndex, error) {
	index := make(airportIndex)
	r := csv.NewReader(strings.NewReader(data))
	r.FieldsPerRecord = -1 // Bundled and older snapshots lack elevation.
	for {
		row, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if len(row) != 5 && len(row) != 6 {
			return nil, fmt.Errorf("invalid airport row")
		}
		lat, err := strconv.ParseFloat(row[3], 64)
		if err != nil {
			return nil, err
		}
		lon, err := strconv.ParseFloat(row[4], 64)
		if err != nil {
			return nil, err
		}
		if !(math.Abs(lat) <= 85 && math.Abs(lon) <= 180) || row[2] == "" {
			return nil, fmt.Errorf("invalid airport %q", row[2])
		}
		a := &station{IATA: row[0], ICAO: row[1], Name: row[2], Lat: lat, Lon: lon}
		if len(row) == 6 {
			if ft, err := strconv.ParseFloat(row[5], 64); err == nil && ft >= -1500 && ft <= 20000 {
				a.Elevation = ft
			}
		}
		for _, code := range row[:2] {
			if code != "" {
				index[code] = a
			}
		}
	}
	if len(index) < 10000 || index["HKG"] == nil || index["SFO"] == nil {
		return nil, fmt.Errorf("incomplete airport index (%d codes)", len(index))
	}
	return index, nil
}

const airportsURL = "https://davidmegginson.github.io/ourairports-data/airports.csv"

func compactAirports(body io.Reader) (string, error) {
	limited := &io.LimitedReader{R: body, N: 64 << 20}
	r := csv.NewReader(limited)
	header, err := r.Read()
	if err != nil {
		return "", err
	}
	cols := map[string]int{}
	for _, key := range []string{"type", "iata_code", "icao_code", "name", "latitude_deg", "longitude_deg"} {
		cols[key] = slices.Index(header, key)
		if cols[key] < 0 {
			return "", fmt.Errorf("missing airport column %s", key)
		}
	}
	elevation := slices.Index(header, "elevation_ft")
	iata := regexp.MustCompile(`^[A-Z]{3}$`)
	icao := regexp.MustCompile(`^[A-Z]{4}$`)
	var buf strings.Builder
	w := csv.NewWriter(&buf)
	for {
		row, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
		if row[cols["type"]] == "closed" {
			continue
		}
		i := iata.FindString(row[cols["iata_code"]])
		c := icao.FindString(row[cols["icao_code"]])
		if i == "" && c == "" {
			continue
		}
		lat := row[cols["latitude_deg"]]
		n, err := strconv.ParseFloat(lat, 64)
		if err != nil {
			return "", err
		}
		if math.Abs(n) > 85 {
			continue
		}
		fields := []string{i, c, row[cols["name"]], lat, row[cols["longitude_deg"]]}
		if elevation >= 0 {
			fields = append(fields, row[elevation])
		}
		if err = w.Write(fields); err != nil {
			return "", err
		}
	}
	if limited.N == 0 {
		return "", fmt.Errorf("airport file exceeds limit")
	}
	w.Flush()
	return buf.String(), w.Error()
}

func (s *server) refreshAirports() error {
	h := http.Client{Timeout: 60 * time.Second}
	res, err := h.Get(airportsURL)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("OurAirports: %s", res.Status)
	}
	data, err := compactAirports(res.Body)
	if err != nil {
		return err
	}
	index, err := loadStations(data)
	if err != nil {
		return err
	}
	if len(index)*10 < len(stations())*9 {
		return fmt.Errorf("airport index shrank by over 10%%")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err = s.db.Exec(ctx, `INSERT INTO airport_cache(id,data) VALUES(true,$1) ON CONFLICT(id) DO UPDATE SET data=EXCLUDED.data,updated=now()`, data)
	if err != nil {
		return err
	}
	currentAirports.Store(&index)
	log.Printf("OurAirports refreshed: %d codes", len(index))
	return nil
}

func (s *server) airportUpdates() {
	tick := time.NewTicker(24 * time.Hour)
	defer tick.Stop()
	for {
		if err := s.refreshAirports(); err != nil {
			log.Printf("Keeping previous airport index: %v", err)
		}
		<-tick.C
	}
}
