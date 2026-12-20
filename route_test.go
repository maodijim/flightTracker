package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCargoAlias(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/CA8418" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(`{"response":{"flightroute":{"callsign_icao":"CCA8418","callsign_iata":"CA8418","origin":{"name":"LAX"},"destination":{"name":"PVG"}}}}`))
	}))
	defer srv.Close()
	r := httptest.NewRequest("GET", "/", nil)
	r.SetPathValue("flight", "CAO8418")
	w := httptest.NewRecorder()
	routeHandler(srv.URL+"/")(w, r)
	if !strings.Contains(w.Body.String(), `"callsign_icao":"CAO8418"`) {
		t.Fatal(w.Body.String())
	}
}

func TestDAL335GroundMatch(t *testing.T) {
	a := nearbyAirport(37.6068, -122.3808)
	if a == nil || a.IATA != "SFO" {
		t.Fatalf("expected SFO, got %v", a)
	}
	if nearbyAirport(0, 0) != nil {
		t.Fatal("unexpected match over water")
	}
}

func TestRouteLookup(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/EVA802", "/EVA803":
			w.Write([]byte(`{"response":{"flightroute":{"callsign_icao":"EVA802","origin":{"name":"Macau","iata_code":"MFM"},"destination":{"name":"Taoyuan","iata_code":"TPE"}}}}`))
		case "/ABC123":
			http.NotFound(w, r)
		default:
			w.WriteHeader(http.StatusTooManyRequests)
		}
	}))
	defer upstream.Close()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/route/{flight}", routeHandler(upstream.URL+"/"))
	for _, tc := range []struct {
		flight string
		status int
		want   string
	}{
		{"eva802", 200, `"origin":{"name":"Macau","iata_code":"MFM","icao_code":"","position":[`},
		{"EVA803", 200, "null"},
		{"ABC123", 200, "null"},
		{"ABC124", 502, "暂不可用"},
		{"123", 400, "无效"},
	} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/route/"+tc.flight, nil))
		if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.want) {
			t.Errorf("%s: %d %s", tc.flight, w.Code, w.Body.String())
		}
	}
}
