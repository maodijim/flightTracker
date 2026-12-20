package main

import (
	"encoding/json"
	"io"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

type airport struct {
	Name     string      `json:"name"`
	IATA     string      `json:"iata_code"`
	ICAO     string      `json:"icao_code"`
	Position *[2]float64 `json:"position,omitempty"`
}

func (a *airport) locate() {
	a.Position = nil
	index := stations()
	s := index[a.ICAO]
	if s == nil {
		s = index[a.IATA]
	}
	if s != nil {
		a.Position = &[2]float64{s.Lat, s.Lon}
	}
}

type flightRoute struct {
	IATA        string  `json:"callsign_iata,omitempty"`
	Callsign    string  `json:"callsign_icao"`
	Origin      airport `json:"origin"`
	Destination airport `json:"destination"`
}

// Match only a ground observation. Reject ambiguous neighboring airfields.
func nearbyAirport(lat, lon float64) *airport {
	const rad = math.Pi / 180
	best, second := math.Inf(1), math.Inf(1)
	var closest *station
	for code, s := range stations() {
		if (s.ICAO != "" && code != s.ICAO) || math.Abs(s.Lat-lat) > 0.046 {
			continue
		}
		dx := math.Remainder(s.Lon-lon, 360) * math.Cos(lat*rad)
		d := math.Hypot(dx, s.Lat-lat) * 111195
		if d < best {
			second, best, closest = best, d, s
		} else if d < second {
			second = d
		}
	}
	if best > 5000 || second-best < 1000 {
		return nil
	}
	return &airport{Name: closest.Name, IATA: closest.IATA, ICAO: closest.ICAO, Position: &[2]float64{closest.Lat, closest.Lon}}
}

func airportNear(w http.ResponseWriter, r *http.Request) {
	lat, e1 := strconv.ParseFloat(r.URL.Query().Get("lat"), 64)
	lon, e2 := strconv.ParseFloat(r.URL.Query().Get("lon"), 64)
	if e1 != nil || e2 != nil || !(math.Abs(lat) <= 90 && math.Abs(lon) <= 180) {
		http.Error(w, "Invalid coordinates", 400)
		return
	}
	reply(w, nearbyAirport(lat, lon))
}

var airlineCallsign = regexp.MustCompile(`^[A-Z]{3}[0-9][A-Z0-9]{0,4}$`)

func routeHandler(base string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		flight := strings.ToUpper(r.PathValue("flight"))
		if !airlineCallsign.MatchString(flight) {
			http.Error(w, "无效航班呼号", 400)
			return
		}
		req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, base+flight, nil)
		if err != nil {
			http.Error(w, "航线服务配置错误", 500)
			return
		}
		res, err := client.Do(req)
		if err != nil {
			http.Error(w, "航线服务暂不可用", 502)
			return
		}
		// Air China Cargo flights can be listed under Air China's CA number.
		alias := ""
		if res.StatusCode == http.StatusNotFound && strings.HasPrefix(flight, "CAO") && strings.Trim(flight[3:], "0123456789") == "" {
			res.Body.Close()
			alias = "CA" + flight[3:]
			retry, err := http.NewRequestWithContext(r.Context(), http.MethodGet, base+alias, nil)
			if err != nil {
				http.Error(w, "航线服务配置错误", 500)
				return
			}
			res, err = client.Do(retry)
			if err != nil {
				http.Error(w, "航线服务暂不可用", 502)
				return
			}
		}
		defer res.Body.Close()
		var data struct {
			Response struct {
				Route *flightRoute `json:"flightroute"`
			} `json:"response"`
		}
		switch res.StatusCode {
		case http.StatusOK:
			if json.NewDecoder(io.LimitReader(res.Body, 65536)).Decode(&data) != nil {
				http.Error(w, "航线响应无效", 502)
				return
			}
		case http.StatusNotFound:
		// ADSBDB returns a string rather than an object for unknown callsigns.
		default:
			http.Error(w, "航线服务暂不可用", 502)
			return
		}
		route := data.Response.Route
		if route != nil && alias != "" {
			if route.IATA != alias || (route.Callsign != "CCA"+flight[3:] && route.Callsign != flight) {
				route = nil
			} else {
				route.Callsign = flight
			}
		}
		if route != nil && (route.Callsign != flight || route.Origin.Name == "" || route.Destination.Name == "") {
			route = nil
		}
		if route != nil {
			route.Origin.locate()
			route.Destination.locate()
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "private, max-age=900")
		json.NewEncoder(w).Encode(route)
	}
}
