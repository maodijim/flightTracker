package main

import (
	"crypto/rand"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"sync"
	"time"
)

// The ZIP is unlinked when preparation returns. Keep a single open descriptor
// for download managers that probe with HEAD and open concurrent byte ranges.
type preparedBackup struct {
	expires   time.Time
	file      *os.File
	key, name string
	size      int64
	modified  time.Time
	active    int
	timer     *time.Timer
	started   bool
}

var downloads struct {
	sync.Mutex
	current  *preparedBackup
	previous map[string]*preparedBackup
}

func publishBackup(f *os.File, name string) (string, error) {
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	var secret [24]byte
	rand.Read(secret[:])
	b := &preparedBackup{file: f, name: name, key: hex.EncodeToString(secret[:]), size: info.Size(), modified: info.ModTime()}
	downloads.Lock()
	defer downloads.Unlock()
	if old := downloads.current; old != nil {
		old.retire()
	}
	downloads.current = b
	b.expires = time.Now().Add(24 * time.Hour)
	b.scheduleExpiry()
	return b.url(), nil
}

func (b *preparedBackup) url() string { return "/api/backup/download/" + b.key + "/" + b.name }

// Keep existing download URLs usable for later ranges and retries. Only an
// unused ZIP is discarded immediately when another backup starts.
func (b *preparedBackup) retire() {
	downloads.current = nil
	if b.active > 0 || b.started {
		if downloads.previous == nil {
			downloads.previous = make(map[string]*preparedBackup)
		}
		downloads.previous[b.key] = b
		return
	}
	if b.timer != nil {
		b.timer.Stop()
		b.timer = nil
	}
	if b.active == 0 {
		b.file.Close()
	}
}

func (b *preparedBackup) scheduleExpiry() {
	var timer *time.Timer
	timer = time.AfterFunc(time.Until(b.expires), func() {
		downloads.Lock()
		defer downloads.Unlock()
		if b.timer == timer {
			if downloads.current == b {
				downloads.current = nil
			}
			delete(downloads.previous, b.key)
			b.file.Close()
		}
	})
	b.timer = timer
}

func downloadBackup(w http.ResponseWriter, r *http.Request) {
	downloads.Lock()
	b := downloads.current
	if b == nil || b.key != r.PathValue("key") {
		b = downloads.previous[r.PathValue("key")]
	}
	if b == nil || b.key != r.PathValue("key") || b.name != r.PathValue("name") {
		downloads.Unlock()
		http.NotFound(w, r)
		return
	}
	if b.timer != nil {
		b.timer.Stop()
		b.timer = nil
	}
	b.active++
	downloads.Unlock()
	sent := &downloadReader{SectionReader: io.NewSectionReader(b.file, 0, b.size)}
	defer func() {
		downloads.Lock()
		defer downloads.Unlock()
		b.active--
		// HEAD, conditional requests and invalid ranges do not consume the ZIP.
		if sent.read {
			b.started = true
			b.expires = time.Now().Add(10 * time.Minute)
		}
		if b.active == 0 {
			if downloads.current != b && !b.started {
				delete(downloads.previous, b.key)
				b.file.Close()
			} else {
				b.scheduleExpiry()
			}
		}
	}()
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(backupTimeout))
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+b.name+`"`)
	w.Header().Set("ETag", `"`+b.key+`"`)
	http.ServeContent(w, r, b.name, b.modified, sent)
}

type downloadReader struct {
	*io.SectionReader
	read bool
}

func (d *downloadReader) Read(p []byte) (int, error) {
	n, err := d.SectionReader.Read(p)
	if n > 0 {
		d.read = true
	}
	return n, err
}
