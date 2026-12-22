package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMonitoringUpgrade(t *testing.T) {
	c, err := readConfig([]byte(`{"Airport":"HKG","Lat":22,"Lon":113,"Radius":30,"Flight":"CPA100"}`))
	if err != nil || len(c.Areas) != 1 || c.Areas[0].Airport != "HKG" || len(c.Flights) != 1 || c.Flights[0] != "CPA100" {
		t.Fatal(c, err)
	}
	c.Areas = append(c.Areas, Area{Airport: "ksfo", Radius: 10})
	c.Flights = append(c.Flights, "eva802")
	if err := c.validate(); err != nil || c.Areas[1].Lon >= 0 || c.Flights[1] != "EVA802" {
		t.Fatal(c, err)
	}
	c.Flights = append(c.Flights, "CPA100")
	if c.validate() == nil {
		t.Fatal("duplicate callsign")
	}
	c.Flights = c.Flights[:2]
	c.Areas = append(c.Areas, Area{Airport: "VHHH", Radius: 40})
	if c.validate() == nil {
		t.Fatal("duplicate airport alias")
	}
}

func TestAircraftMonitor(t *testing.T) {
	c := Config{Areas: []Area{{Radius: 35}}, Flights: []string{"QQE525", "@06a1dd"}, Paused: []string{"QQE525"}}
	if err := c.validate(); err != nil || c.Flights[1] != "@06A1DD" {
		t.Fatalf("normalize: %v %v", c, err)
	}
	active := c.activeFlights()
	if matchesTarget(active, Plane{Hex: "123abc", Flight: "QQE525"}) || !matchesTarget(active, Plane{Hex: "06a1dd"}) {
		t.Fatal("paused callsign must be independent of the aircraft")
	}
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/hex/06a1dd" {
			t.Errorf("unexpected lookup %s", r.URL.Path)
		}
		io.WriteString(w, `{"ac":[{"flight":"QQE612","hex":"06a1dd","lat":1,"lon":2},{"flight":"QQE525","hex":"123abc","lat":2,"lon":1}]}`)
	}))
	defer h.Close()
	query := Config{Flights: active}
	rows, err := (provider{base: h.URL + "/"}).collect(context.Background(), query, &requestPacer{})
	if err != nil || len(rows) != 1 || rows[0].Flight != "QQE612" {
		t.Fatalf("changed callsign: %v %v", rows, err)
	}
	if q := (&openSky{}).queries(query); len(q) != 1 || q[0].params.Get("icao24") != "06a1dd" {
		t.Fatalf("direct OpenSky lookup: %v", q)
	}
}

func TestMultiCollect(t *testing.T) {
	paths := make(chan string, 8)
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths <- r.URL.Path
		if r.URL.Path == "/callsign/EVA802" {
			io.WriteString(w, `{"ac":[{"flight":"EVA802","hex":"123abc","lat":1,"lon":3}]}`)
			return
		}
		io.WriteString(w, `{"ac":[{"flight":"CPA100","hex":"456abc","lat":1,"lon":2}]}`)
	}))
	defer h.Close()
	c := Config{Areas: []Area{{Lat: 1, Lon: 2, Radius: 10}, {Lat: 2, Lon: 2, Radius: 60}}, Flights: []string{"CPA100", "EVA802"}}
	planes, err := (provider{base: h.URL + "/"}).collect(context.Background(), c, &requestPacer{})
	if err != nil || len(paths) != 3 {
		t.Fatal(err, len(paths))
	}
	for _, want := range []string{"/point/1.00000/2.00000/10", "/point/2.00000/2.00000/60", "/callsign/EVA802"} {
		if got := <-paths; got != want {
			t.Fatal(got)
		}
	}
	all := map[string]Plane{}
	for _, p := range planes {
		merge(all, p)
	}
	if len(all) != 2 {
		t.Fatal(all)
	}
}

func TestFirstLookupOnlyNewFlights(t *testing.T) {
	before := Config{Flights: []string{"CPA100", "EVA802"}}
	after := Config{Areas: []Area{{Radius: 20}}, Flights: []string{"EVA802", "SWA4936"}}
	if len(newFlights(after, after)) != 0 || len(newFlights(before, Config{})) != 0 {
		t.Fatal("unchanged or removed callsign triggered a lookup")
	}
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/callsign/SWA4936" {
			t.Errorf("unexpected first lookup: %s", r.URL.Path)
		}
		io.WriteString(w, `{"ac":[{"flight":"SWA4936","hex":"ad6d03","lat":37,"lon":-122}]}`)
	}))
	defer h.Close()
	rows, err := (provider{base: h.URL + "/"}).collect(context.Background(), Config{Flights: newFlights(before, after)}, &requestPacer{})
	if err != nil || len(rows) != 1 || rows[0].Flight != "SWA4936" {
		t.Fatal(rows, err)
	}
}
