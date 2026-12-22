package main

import (
	"strings"
	"testing"
)

func TestAirportSuggestions(t *testing.T) {
	for _, q := range []string{" hkg ", "VHHH", "Hong Kong International"} {
		rows := airportSuggestions(q)
		if len(rows) == 0 || len(rows) > 8 || rows[0].IATA != "HKG" {
			t.Fatalf("unexpected airport results for %q: %v", q, rows)
		}
		for _, a := range rows[1:] {
			if a == rows[0] {
				t.Fatal("duplicate airport")
			}
		}
	}
}

func TestAirportRefreshData(t *testing.T) {
	data, err := compactAirports(strings.NewReader("type,name,latitude_deg,longitude_deg,icao_code,iata_code\nlarge_airport,Test,22,113,VHHH,HKG\nclosed,Old,1,2,XXXX,XXX\n"))
	if err != nil || data != "HKG,VHHH,Test,22,113\n" {
		t.Fatal(data, err)
	}
	if _, err := loadStations(data); err == nil {
		t.Fatal("accepted truncated snapshot")
	}
	if _, err := compactAirports(strings.NewReader("bad header")); err == nil {
		t.Fatal("accepted invalid columns")
	}
}

func TestAirportCodes(t *testing.T) {
	stations := stations()
	for _, pair := range [][2]string{{"HKG", "VHHH"}, {"MFM", "VMMC"}, {"TPE", "RCTP"}, {"SFO", "KSFO"}} {
		a := stations[pair[0]]
		if a == nil || a != stations[pair[1]] || a.Name == "" {
			t.Errorf("inconsistent airport codes: %v", pair)
		}
	}
	if a := stations["HKG"]; a == nil || a.Lat < 22.3 || a.Lat > 22.4 || a.Lon < 113.9 || a.Lon > 114 {
		t.Errorf("unexpected HKG coordinates: %v", a)
	}
}
