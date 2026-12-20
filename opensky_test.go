package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestSkyParked(t *testing.T) {
	now := time.Now()
	ground, speed := true, 0.0
	p := Plane{Flight: "ABC1", Hex: "123abc", Ground: &ground, Speed: &speed, At: now}
	s := &openSky{tracked: map[string]Plane{}}
	update := func() { s.remember([]string{p.Flight}, map[string]Plane{p.Hex: p}) }
	update()
	ids := []string{p.Hex}
	for _, minutes := range []int{4, 5, 30} {
		p.At = now.Add(time.Duration(minutes) * time.Minute)
		update()
		s.trackingDue(ids, p.At, true)
		want := map[int]int{4: 0, 5: 5, 30: 10}[minutes]
		at := p.At.Add(time.Duration(want) * time.Minute)
		if s.expired(p, at) || !s.trackingDue(ids, at, false) || (want > 0 && s.trackingDue(ids, at.Add(-time.Second), false)) {
			t.Fatal(minutes)
		}
	}
	s.tracked["ABC2"] = Plane{Hex: "abcdef"}
	if !s.trackingDue(append(ids, "abcdef"), p.At, false) {
		t.Fatal("mixed batch delayed")
	}
	speed = 3
	p.At = p.At.Add(time.Second)
	update()
	if !s.trackingDue(ids, p.At, false) {
		t.Fatal("taxi delayed")
	}
}

func TestSkyBudget(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	h := http.Header{}
	h.Set("X-Rate-Limit-Remaining", "100")
	s := skyBudget(now, nil, h, 200, 2)
	if *s.Remaining != 100 || s.Next.Sub(now) != 864*time.Second {
		t.Fatal(s)
	}
	h.Set("X-Rate-Limit-Remaining", "0")
	if s = skyBudget(now, nil, h, 200, 1); s.Status != "Rate limited" || s.Next.Sub(now) < 12*time.Hour {
		t.Fatal(s)
	}
	h.Set("X-Rate-Limit-Retry-After-Seconds", "117")
	if s = skyBudget(now, nil, h, 429, 1); s.Next.Sub(now) != 117*time.Second {
		t.Fatal(s)
	}
	if s = skyBudget(now, nil, http.Header{}, 200, 1); s.Remaining != nil || s.Next.Sub(now) != 24*time.Second {
		t.Fatal(s)
	}
}

func TestSkyOAuthAndStates(t *testing.T) {
	var tokens, requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			if r.FormValue("client_id") != "test" || r.FormValue("client_secret") != "secret" || r.FormValue("grant_type") != "client_credentials" {
				t.Error("bad credentials")
			}
			fmt.Fprintf(w, `{"access_token":"token%d","expires_in":1800}`, tokens.Add(1))
			return
		}
		n := requests.Add(1)
		if n == 1 {
			w.WriteHeader(401)
			return
		}
		if r.Header.Get("Authorization") != "Bearer token2" || len(r.URL.Query()) != 4 {
			t.Error("bad states request")
		}
		if n > 2 {
			w.Header().Set("X-Rate-Limit-Retry-After-Seconds", "120")
			w.WriteHeader(429)
			return
		}
		w.Header().Set("X-Rate-Limit-Remaining", "3999")
		now := time.Now().Unix()
		fmt.Fprintf(w, `{"time":%d,"states":[["abc123"," cpa100 ",null,%d,null,113.9,22.3,3048,false,185.2,75],["abc124",null,null,null,null,113.9,22.3,null,false,null,null],["abc125",null,null,%d,null,114.4,22.8,null,true,null,null]]}`, now, now, now)
	}))
	defer srv.Close()
	sky := newOpenSky(skyCredentials{"test", "secret"})
	sky.tokenURL = srv.URL + "/token"
	sky.statesURL = srv.URL + "/states"
	c := Config{Areas: []Area{{Lat: 22.3, Lon: 113.9, Radius: 35}}}
	rows, err := sky.collect(context.Background(), c)
	if err != nil || len(rows) != 1 {
		t.Fatal(rows, err)
	}
	p := rows[0]
	if *p.Alt != 10000 || *p.Speed != 360 || p.Flight != "CPA100" || *p.Ground || *sky.snapshot().Remaining != 3999 {
		t.Fatal(p)
	}
	all := map[string]Plane{}
	merge(all, p)
	merge(all, Plane{Hex: p.Hex, Source: "Airplanes.live"})
	merge(all, Plane{Hex: p.Hex, Source: "adsb.lol", Model: "A321"})
	if all[p.Hex].Source != "adsb.lol + Airplanes.live + OpenSky" || all[p.Hex].Model != "A321" {
		t.Fatal(all)
	}
	sky.status.Next = time.Time{}
	if _, err = sky.collect(context.Background(), c); err == nil || sky.due() {
		t.Fatal("expected cooldown")
	}
	sky.collect(context.Background(), c)
	if tokens.Load() != 2 || requests.Load() != 3 {
		t.Fatal(tokens.Load(), requests.Load())
	}
}

func TestSkySameCycle(t *testing.T) {
	var area, track atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("icao24") == "abc123" {
			track.Add(1)
		} else {
			area.Add(1)
		}
		fmt.Fprintf(w, `{"time":%d,"states":[]}`, time.Now().Unix())
	}))
	defer srv.Close()
	sky := newOpenSky(skyCredentials{"test", "secret"})
	sky.token = "test"
	sky.expires = time.Now().Add(time.Hour)
	sky.statesURL = srv.URL
	c := Config{Areas: []Area{{Radius: 20}}, Flights: []string{"CPA100"}}
	sky.remember(c.Flights, map[string]Plane{"abc123": {Hex: "abc123", Flight: "CPA100", Lat: 30, At: time.Now()}})
	if _, err := sky.collect(context.Background(), c); err != nil || area.Load() != 1 || track.Load() != 1 {
		t.Fatal(err, area.Load(), track.Load())
	}
}

func TestSkyQuerySelection(t *testing.T) {
	sky := newOpenSky(skyCredentials{"test", "secret"})
	c := Config{Areas: []Area{{Lat: 20, Lon: 179.9, Radius: 35}}, Flights: []string{"CPA100"}}
	sky.remember(c.Flights, map[string]Plane{"abc123": {Hex: "abc123", Flight: "CPA100", Lat: 30, Lon: 50, At: time.Now()}})
	qs := sky.queries(c)
	if len(qs) != 3 || qs[2].params.Get("icao24") != "abc123" || qs[0].cost != 1 {
		t.Fatal(qs)
	}
}
