package main

import (
	"bytes"
	"compress/gzip"
	"testing"
)

func TestDailyTrace(t *testing.T) {
	var buf bytes.Buffer
	z := gzip.NewWriter(&buf)
	_, err := z.Write([]byte(`{"icao":"ac6364","timestamp":1797552000,"trace":[
	[0,38,-121,"ground",0,null,0,null,{"flight":"DAL335  "}],
	[5.25,38,-121,200,130,90,0,null,null],
	[80,38,-121,null,null,null,2,null,null]]}`))
	if err != nil || z.Close() != nil {
		t.Fatal("gzip failed")
	}
	p, err := decodeTrace(buf.Bytes(), "ac6364")
	if err != nil || len(p) != 3 || !*p[0].Ground || p[1].Flight != "DAL335" || p[1].At.Sub(p[0].At).Milliseconds() != 5250 || p[2].Flight != "" || p[2].Ground != nil {
		t.Fatalf("unexpected trace: %+v, %v", p, err)
	}
	if _, err := decodeTrace(buf.Bytes(), "abcdef"); err == nil {
		t.Fatal("accepted mismatched aircraft")
	}
	if _, err := decodeTrace(buf.Bytes()[:buf.Len()-1], "ac6364"); err == nil {
		t.Fatal("accepted truncated trace")
	}
}
