package main

import (
	"errors"
	"io"
	"net/http/httptest"
	"testing"
)

func TestBackupSpace(t *testing.T) {
	free := int64(spaceReserve + checkIntervalBytes)
	w := backupWriter{dst: io.Discard, free: func() (int64, error) { return free, nil }}
	if !errors.Is(w.check(checkIntervalBytes+1), errBackupSpace) {
		t.Fatal("accepted insufficient capacity")
	}
	if err := w.check(checkIntervalBytes); err != nil {
		t.Fatal(err)
	}
	w.written = checkIntervalBytes
	free = spaceReserve
	if n, err := w.Write([]byte("x")); n != 0 || !errors.Is(err, errBackupSpace) {
		t.Fatal(n, err)
	}
	free = 2 << 40
	w.written = 513 << 30
	if _, err := w.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
}

func TestRestoreRejectsInsufficientSpace(t *testing.T) {
	r := httptest.NewRequest("POST", "/?mode=merge&include=positions", nil)
	r.ContentLength = 1<<63 - 1
	r.Header.Set("Content-Type", "application/zip")
	w := httptest.NewRecorder()
	new(server).restoreBackup(w, r)
	if w.Code != 507 {
		t.Fatal(w.Code)
	}
}
