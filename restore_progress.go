package main

import (
	"archive/zip"
	"io"
	"net/http"
	"sync/atomic"
)

// Restore owns a database connection, so status must be readable without one.
type restoreJob struct {
	token string
	total uint64
	read  atomic.Uint64
	phase atomic.Value
}

var activeRestore atomic.Pointer[restoreJob]

func restoreGroup(name string) string {
	switch name {
	case "tracker_config", "retention", "web_search":
		return "settings"
	case "aircraft_metadata", "route_checks":
		return "metadata"
	default:
		return name
	}
}

func (job *restoreJob) Write(p []byte) (int, error) { job.read.Add(uint64(len(p))); return len(p), nil }

func (job *restoreJob) open(entry *zip.File) (io.ReadCloser, error) {
	r, err := entry.Open()
	if err != nil {
		return nil, err
	}
	return struct {
		io.Reader
		io.Closer
	}{io.TeeReader(r, job), r}, nil
}

func restoreProgress(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	job := activeRestore.Load()
	if job == nil || job.token == "" || job.token != r.Header.Get("X-Restore-ID") {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	reply(w, map[string]any{"phase": job.phase.Load(), "read": job.read.Load(), "total": job.total})
}
