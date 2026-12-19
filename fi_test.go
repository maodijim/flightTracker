package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestFi(t *testing.T) {
	s := server{}
	now := time.Now()
	if s.dueSources(now, false)&fiSource != 0 {
		t.Fatal("scheduled despite zero interval")
	}
	s.polling.Fi = 15
	if s.dueSources(now, false)&fiSource == 0 {
		t.Fatal("not scheduled")
	}
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "" {
			t.Error("unexpected key")
		}
		switch r.URL.Path {
		case "/v3/lat/37.00000/lon/-122.00000/dist/35":
			w.Write([]byte(`{"ac":[{"hex":"abcdef","flight":"DAL335","lat":37,"lon":-122}]}`))
		case "/v2/callsign/UAL649":
			w.Write([]byte(`{"ac":[{"hex":"123456","flight":"UAL649","lat":41,"lon":-75}]}`))
		default:
			t.Error(r.URL.Path)
		}
	}))
	defer mock.Close()
	src := provider{fiName, mock.URL + "/", ""}
	rows, err := src.collect(context.Background(), Config{Areas: []Area{{Lat: 37, Lon: -122, Radius: 35}}, Flights: []string{"DAL335", "UAL649"}}, &s.pacers[4])
	if err != nil || len(rows) != 2 || rows[1].Source != fiName {
		t.Fatal(rows, err)
	}
}
