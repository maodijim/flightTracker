package main

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"syscall"
	"time"
)

const (
	backupTimeout      = 12 * time.Hour
	spaceReserve       = 1 << 30
	checkIntervalBytes = 16 << 20
)

var errBackupSpace = errors.New("insufficient temporary storage")

// Check the actual temporary volume, including when TMPDIR is a separate mount.
type backupWriter struct {
	dst                io.Writer
	free               func() (int64, error)
	written, nextCheck int64
}

func temporaryWriter(f *os.File) *backupWriter {
	return &backupWriter{dst: f, free: func() (int64, error) { return availableBytes(f.Name()) }}
}

func (w *backupWriter) check(need int64) error {
	free, err := w.free()
	if err != nil {
		return fmt.Errorf("checking temporary space: %w", err)
	}
	if free < spaceReserve || free-spaceReserve < need {
		return fmt.Errorf("%w: need %d bytes plus reserve, available %d", errBackupSpace, need, free)
	}
	w.nextCheck = w.written + min(checkIntervalBytes, free-spaceReserve)
	return nil
}

func (w *backupWriter) Write(p []byte) (int, error) {
	n := int64(len(p))
	if w.written+n > w.nextCheck {
		if err := w.check(n); err != nil {
			return 0, err
		}
	}
	count, err := w.dst.Write(p)
	w.written += int64(count)
	return count, err
}

func storageError(w http.ResponseWriter, err error) bool {
	switch {
	case errors.Is(err, errBackupSpace), errors.Is(err, syscall.ENOSPC):
		http.Error(w, "Insufficient server space", http.StatusInsufficientStorage)
	default:
		return false
	}
	return true
}
