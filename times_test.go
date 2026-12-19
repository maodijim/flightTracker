package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestTimes(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	past, next, tomorrow := now.Add(-time.Hour), now.Add(time.Hour), now.Add(24*time.Hour)
	rows := []flightTimes{
		{Ident: "SWA4936", Off: &tomorrow},
		{Ident: "SWA4936", Off: &next, Cancelled: true},
		{Ident: "SWA4936", Registration: "OTHER", ActualOff: &past},
		{Ident: "SWA4936", ActualOff: &past, ActualOn: &now},
		{Ident: "SWA4936", Registration: "N964WN", ActualOff: &past, On: &next},
		{Ident: "SWA4936", Registration: "N964WN", Off: &next},
	}
	if matchTimes(rows, "SWA4936", "N964WN", true, now) != &rows[5] || matchTimes(rows, "SWA4936", "N964WN", false, now) != &rows[4] {
		t.Fatal("incorrect flight match")
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-apikey") != "test-key" || r.URL.Path != "/SWA4936" {
			http.Error(w, "unauthorized", 401)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"flights": rows})
	}))
	defer upstream.Close()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/times/{flight}", timesHandler(upstream.URL+"/", "test-key"))
	r := httptest.NewRequest("POST", "/api/times/SWA4936", strings.NewReader(`{"Ground":false,"Reg":"N964WN"}`))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	var f flightTimes
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &f) != nil || f.On == nil || !f.On.Equal(next) {
		t.Fatal(w.Body.String())
	}
}
