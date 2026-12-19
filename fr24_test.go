package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestFR24(t *testing.T) {
	t.Setenv("FR24_API_TOKEN", "")
	s := server{config: Config{Flights: []string{"CKK224", "UAL649"}}}
	now := time.Now()
	s.polling.FR24 = 60
	if s.dueSources(now, false)&fr24Source != 0 {
		t.Fatal("missing token")
	}
	t.Setenv("FR24_API_TOKEN", "env")
	s.polling.FR24 = 0
	if s.dueSources(now, false)&fr24Source != 0 {
		t.Fatal("disabled")
	}
	s.polling.FR24 = 60
	if s.dueSources(now, false)&fr24Source == 0 {
		t.Fatal("not scheduled")
	}
	s.fr24Key = "saved"
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer saved" || r.Header.Get("Accept-Version") != "v1" || r.Header.Get("X-API-Key") != "" {
			t.Error("headers")
		}
		q := r.URL.Query()
		if q.Get("data_sources") != "ADSB,MLAT" {
			t.Error(q)
		}
		if q.Get("callsigns") == "CKK224,UAL649" {
			fmt.Fprintf(w, `{"data":[{"hex":"7805DD","callsign":"CKK224","lat":44,"lon":-127,"alt":34000,"gspeed":437,"track":334,"timestamp":%q,"source":"ADSB"},{"hex":"abcdef","callsign":"UAL649","lat":42,"lon":-74,"timestamp":%q,"source":"ESTIMATED"}]}`, now.UTC().Format(time.RFC3339), now.UTC().Format(time.RFC3339))
			return
		}
		if q.Get("bounds") == "" || q.Get("limit") != "50" {
			t.Error(q)
		}
		fmt.Fprintf(w, `{"data":[{"hex":"abcdef","lat":37,"lon":-122,"alt":0,"timestamp":%q,"source":"MLAT"},{"hex":"111111","lat":37,"lon":-122,"timestamp":%q,"source":"ADSB"}]}`, now.UTC().Format(time.RFC3339), now.Add(-2*time.Minute).UTC().Format(time.RFC3339))
	}))
	defer mock.Close()
	src := provider{fr24Name, mock.URL, s.fr24Token()}
	s.config.Areas = []Area{{Lat: 37, Lon: -122, Radius: 20}}
	rows, err := src.collect(context.Background(), s.config, &s.pacers[5])
	if err != nil || len(rows) != 2 || rows[0].Hex != "7805dd" || *rows[0].Speed != 437 || rows[1].Ground != nil {
		t.Fatal(rows, err)
	}
}
