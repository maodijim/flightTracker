package main

import (
	"archive/zip"
	"bytes"
	"io"
	"strings"
	"testing"
)

func TestBackupArchive(t *testing.T) {
	var b bytes.Buffer
	err := writeBackup(&b, func(w io.Writer, q string) error {
		for _, forbidden := range []string{"*", "_key", "secret", "token", "opensky_id", "alert_hooks"} {
			if strings.Contains(q, forbidden) {
				t.Fatal(q)
			}
		}
		_, err := io.WriteString(w, "example\n")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"positions.csv", "events.csv", "tracker_config.csv", "daily_traces.csv", "weather_history.csv", "radar_tiles.csv"} {
		f, err := z.Open(name)
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(f)
		f.Close()
		if err != nil || !strings.HasSuffix(string(data), "\nexample\n") {
			t.Fatal(name, err)
		}
	}
}
