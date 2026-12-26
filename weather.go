package main

import (
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

var weatherClient = &http.Client{Timeout: 10 * time.Second}

func validWeatherBounds(box string) bool {
	parts := strings.Split(box, ",")
	if len(parts) != 4 {
		return false
	}
	var coords [4]float64
	for i, part := range parts {
		n, err := strconv.ParseFloat(part, 64)
		if err != nil || math.IsNaN(n) || math.Abs(n) > float64(90+90*(i%2)) {
			return false
		}
		coords[i] = n
	}
	return coords[0] < coords[2] && coords[1] < coords[3]
}

func weatherReports(w http.ResponseWriter, r *http.Request) {
	box := r.URL.Query().Get("bbox")
	if !validWeatherBounds(box) {
		http.Error(w, "Invalid weather bounds", http.StatusBadRequest)
		return
	}
	endpoint := "https://aviationweather.gov/api/data/metar?format=json&bbox=" + url.QueryEscape(box)
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, endpoint, nil)
	if err != nil {
		http.Error(w, "Invalid request", 400)
		return
	}
	req.Header.Set("User-Agent", "FlightTraker/1.0 (airport weather map)")
	res, err := weatherClient.Do(req)
	if err != nil {
		http.Error(w, "Weather unavailable", 502)
		return
	}
	defer res.Body.Close()
	data := []byte("[]")
	if res.StatusCode != http.StatusNoContent {
		data, err = io.ReadAll(io.LimitReader(res.Body, 4<<20))
		if res.StatusCode != http.StatusOK || err != nil || !json.Valid(data) {
			http.Error(w, "Weather unavailable", 502)
			return
		}
	}
	w.Header().Set("Cache-Control", "private, max-age=300")
	w.Header().Set("Content-Type", "application/json")
	w.Write(data)
}
