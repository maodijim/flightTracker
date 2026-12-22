package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"testing/synctest"
	"time"
)

type pausedTransfer struct {
	http.ResponseWriter
	started, interrupt chan struct{}
}

func (p pausedTransfer) Write([]byte) (int, error) {
	close(p.started)
	<-p.interrupt
	return 0, io.ErrClosedPipe
}

func TestBackupReplacementDuringTransfer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/backup/download/{key}/{name}", downloadBackup)
		publish := func(data string) string {
			f, err := os.CreateTemp(t.TempDir(), "zip")
			if err != nil {
				t.Fatal(err)
			}
			if _, err = f.WriteString(data); err != nil {
				t.Fatal(err)
			}
			url, err := publishBackup(f, "backup.zip")
			if err != nil {
				t.Fatal(err)
			}
			return url
		}
		original := publish("original")
		transfer := pausedTransfer{httptest.NewRecorder(), make(chan struct{}), make(chan struct{})}
		go mux.ServeHTTP(transfer, httptest.NewRequest("GET", original, nil))
		<-transfer.started
		latest := publish("new")
		checkRange := func(url string, code int, body string) {
			t.Helper()
			r := httptest.NewRequest("GET", url, nil)
			r.Header.Set("Range", "bytes=1-2")
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, r)
			if w.Code != code || (code == 206 && w.Body.String() != body) {
				t.Errorf("range response: %d %q", w.Code, w.Body.String())
			}
		}
		time.Sleep(15 * time.Minute)
		checkRange(original, 206, "ri")
		time.Sleep(15 * time.Minute)
		close(transfer.interrupt)
		synctest.Wait()
		time.Sleep(9 * time.Minute)
		checkRange(original, 206, "ri")
		time.Sleep(10*time.Minute + time.Second)
		checkRange(original, 404, "")
		checkRange(latest, 206, "ew")
		time.Sleep(11 * time.Minute)
	})
}

func TestBackupExpiry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/backup/download/{key}/{name}", downloadBackup)
		create := func() string {
			f, err := os.CreateTemp(t.TempDir(), "backup")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := f.WriteString("test"); err != nil {
				t.Fatal(err)
			}
			url, err := publishBackup(f, "test.zip")
			if err != nil {
				t.Fatal(err)
			}
			return url
		}
		check := func(url, method string, want int) {
			t.Helper()
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, httptest.NewRequest(method, url, nil))
			if w.Code != want {
				t.Fatalf("%s: got %d, want %d", method, w.Code, want)
			}
		}
		url := create()
		time.Sleep(23 * time.Hour)
		check(url, "HEAD", 200)
		time.Sleep(time.Hour + time.Second)
		check(url, "GET", 404)
		url = create()
		check(url, "GET", 200)
		unused := create()
		latest := create()
		check(unused, "GET", 404)
		time.Sleep(9 * time.Minute)
		check(url, "GET", 200)
		time.Sleep(11 * time.Minute)
		check(url, "GET", 404)
		check(latest, "HEAD", 200)
		time.Sleep(24 * time.Hour)
		check(latest, "GET", 404)
	})
}
