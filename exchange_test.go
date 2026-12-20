package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestExchange(t *testing.T) {
	t.Setenv("ADSBEXCHANGE_API_KEY", "")
	s := server{polling: intervals{12, 12, 24, 30, 0, 0, 0, nil}}
	now := time.Now()
	if s.dueSources(now, false)&exchangeSource != 0 {
		t.Fatal("scheduled without key")
	}
	t.Setenv("ADSBEXCHANGE_API_KEY", "env")
	if s.dueSources(now, false) != exchangeSource {
		t.Fatal("environment key ignored")
	}
	s.exchangeKey = "saved"
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "saved" || r.Header.Get("Accept-Encoding") != "gzip" {
			t.Error("missing key or compression")
		}
		switch r.URL.Path {
		case "/lat/37.00000/lon/-122.00000/dist/35":
			w.Write([]byte(`{"ac":[{"hex":"abcdef","flight":"DAL335  ","lat":37,"lon":-122}]}`))
		case "/callsign/UAL649,ASA123":
			w.Write([]byte(`{"ac":[{"hex":"123456","flight":"UAL649","lat":41,"lon":-75}]}`))
		default:
			t.Error(r.URL.Path)
		}
	}))
	defer mock.Close()
	src := provider{exchangeName, mock.URL + "/", ""}
	if _, err := src.fetch("no-key"); err == nil {
		t.Fatal("anonymous request")
	}
	src.key = s.effectiveExchangeKey()
	rows, err := src.collect(context.Background(), Config{Areas: []Area{{Lat: 37, Lon: -122, Radius: 35}}, Flights: []string{"DAL335", "UAL649", "ASA123"}}, &s.pacers[3])
	if err != nil || len(rows) != 2 || rows[1].Source != exchangeName {
		t.Fatal(rows, err)
	}
}
