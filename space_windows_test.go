package main

import (
	"errors"
	"os"
	"testing"
)

func TestWindowsArchiveStorage(t *testing.T) {
	t.Setenv("TMP", t.TempDir())
	f, err := createArchiveTemp("flighttracker-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := availableBytes(f.Name()); err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("zip"); err != nil {
		t.Fatal(err)
	}
	var buf [3]byte
	if _, err := f.ReadAt(buf[:], 0); err != nil || string(buf[:]) != "zip" {
		t.Fatal("read back temporary ZIP", err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(f.Name()); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("temporary ZIP was not removed", err)
	}
}
