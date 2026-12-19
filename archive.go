package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const traceLimit = 8 << 20

var traceHex = regexp.MustCompile(`^~?[0-9a-f]{6}$`)
var invalidTrace = errors.New("invalid readsb trace")

func decodeTrace(data []byte, hex string) ([]Plane, error) {
	z, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, invalidTrace
	}
	defer z.Close()
	const max = 32 << 20
	raw, err := io.ReadAll(io.LimitReader(z, max+1))
	if err != nil || len(raw) > max {
		return nil, invalidTrace
	}
	var d struct {
		ICAO, R, T string
		Timestamp  float64
		Trace      []json.RawMessage
	}
	if json.Unmarshal(raw, &d) != nil || !traceHex.MatchString(hex) || strings.ToLower(d.ICAO) != hex || d.Timestamp < 1e9 || d.Timestamp > 5e9 || len(d.Trace) == 0 || len(d.Trace) > 150000 {
		return nil, invalidTrace
	}
	points := make([]Plane, 0, len(d.Trace))
	flight := ""
	for _, row := range d.Trace {
		var a []any
		if json.Unmarshal(row, &a) != nil || len(a) < 9 {
			return nil, invalidTrace
		}
		offset, ok := a[0].(float64)
		lat, y := a[1].(float64)
		lon, x := a[2].(float64)
		if !ok || !x || !y || math.Abs(lat) > 90 || math.Abs(lon) > 180 || math.Abs(offset) > 172800 {
			return nil, invalidTrace
		}
		at := time.UnixMilli(int64(math.Round((d.Timestamp + offset) * 1000))).UTC()
		if len(points) > 0 && at.Before(points[len(points)-1].At) {
			return nil, invalidTrace
		}
		flags, _ := a[6].(float64)
		if int(flags)&2 != 0 {
			flight = ""
		}
		if meta, ok := a[8].(map[string]any); ok {
			if f, ok := meta["flight"].(string); ok {
				flight = strings.ToUpper(strings.TrimSpace(f))
			}
		}
		if len(flight) > 24 || len(d.R) > 32 || len(d.T) > 32 {
			return nil, invalidTrace
		}
		p := Plane{Hex: hex, Reg: d.R, Model: d.T, Flight: flight, Source: "adsb.lol archive", At: at, Lat: lat, Lon: lon}
		ground := a[3] == "ground"
		if a[3] != nil {
			p.Ground = &ground
		}
		if v, ok := a[3].(float64); ok {
			p.Alt = &v
		}
		if v, ok := a[4].(float64); ok {
			p.Speed = &v
		}
		if v, ok := a[5].(float64); ok {
			p.Track = &v
		}
		points = append(points, p)
	}
	return points, nil
}

func (s *server) storeTrace(ctx context.Context, hex string, data []byte) (int, error) {
	points, err := decodeTrace(data, hex)
	if err != nil {
		return 0, err
	}
	_, err = s.db.Exec(ctx, `INSERT INTO daily_traces(hex,day,summaries,payload) VALUES($1,$2,$3,$4) ON CONFLICT(hex,day) DO UPDATE SET summaries=excluded.summaries,payload=excluded.payload,imported_at=now() WHERE daily_traces.payload IS DISTINCT FROM excluded.payload`, hex, points[0].At.Format(time.DateOnly), traceSummaries(points), data)
	return len(points), err
}

func traceSummaries(points []Plane) []Plane {
	last := map[string]Plane{}
	for _, p := range points {
		last[p.Flight] = p
	}
	summaries := make([]Plane, 0, len(last))
	for _, p := range last {
		summaries = append(summaries, p)
	}
	return summaries
}

func (s *server) importTar(ctx context.Context, r io.Reader) error {
	tr := tar.NewReader(r)
	count := 0
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		name := path.Base(h.Name)
		if h.Typeflag != tar.TypeReg || !strings.HasPrefix(name, "trace_full_") || !strings.HasSuffix(name, ".json") {
			continue
		}
		hex := strings.TrimSuffix(strings.TrimPrefix(name, "trace_full_"), ".json")
		if h.Size > traceLimit {
			return fmt.Errorf("oversized trace %s", name)
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			return err
		}
		if _, err = s.storeTrace(ctx, hex, data); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		count++
		if count%1000 == 0 {
			log.Printf("Imported %d traces", count)
		}
	}
	if count == 0 {
		return errors.New("no aircraft traces found")
	}
	log.Printf("Imported %d traces", count)
	return nil
}

// A retry may include already committed traces. Compare the compressed bytes
// so a different release for the same aircraft and date still replaces them.
func (s *server) uploadBatch(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 10<<20)
	reader, err := r.MultipartReader()
	if err != nil {
		http.Error(w, "Expected trace files", 400)
		return
	}
	var existing, invalid int
	var ids []string
	var payloads [][]byte
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil || len(ids)+invalid >= 32 {
			http.Error(w, "Invalid batch", 400)
			return
		}
		hex := part.FormName()
		data, err := io.ReadAll(part)
		if err != nil {
			http.Error(w, "Incomplete upload", 400)
			return
		}
		if !traceHex.MatchString(hex) || len(data) > traceLimit {
			invalid++
			continue
		}
		ids = append(ids, hex)
		payloads = append(payloads, data)
	}
	var found []bool
	err = s.db.QueryRow(r.Context(), `SELECT ARRAY(SELECT EXISTS(SELECT FROM daily_traces d WHERE d.hex=b.h AND d.payload=b.p) FROM unnest($1::text[],$2::bytea[]) WITH ORDINALITY b(h,p,i) ORDER BY i)`, ids, payloads).Scan(&found)
	if err != nil {
		fail(w, err)
		return
	}
	var wg sync.WaitGroup
	days := make([]string, len(ids))
	summaries := make([]string, len(ids))
	workers := make(chan struct{}, 4)
	for i, hex := range ids {
		if found[i] {
			existing++
			continue
		}
		workers <- struct{}{}
		wg.Go(func() {
			defer func() { <-workers }()
			if r.Context().Err() != nil {
				return
			}
			points, e := decodeTrace(payloads[i], hex)
			if e != nil {
				return
			}
			data, e := json.Marshal(traceSummaries(points))
			if e != nil {
				return
			}
			days[i] = points[0].At.Format(time.DateOnly)
			summaries[i] = string(data)
		})
	}
	wg.Wait()
	saved := 0
	for i := range ids {
		if found[i] {
			continue
		}
		if days[i] == "" {
			invalid++
			continue
		}
		ids[saved], days[saved], summaries[saved], payloads[saved] = ids[i], days[i], summaries[i], payloads[i]
		saved++
	}
	if saved > 0 {
		_, err = s.db.Exec(r.Context(), `INSERT INTO daily_traces(hex,day,summaries,payload)
 SELECT DISTINCT ON(h,d) h,d::date,s::jsonb,p FROM unnest($1::text[],$2::text[],$3::text[],$4::bytea[]) WITH ORDINALITY b(h,d,s,p,i) ORDER BY h,d,i DESC
 ON CONFLICT(hex,day) DO UPDATE SET summaries=excluded.summaries,payload=excluded.payload,imported_at=now() WHERE daily_traces.payload IS DISTINCT FROM excluded.payload`, ids[:saved], days[:saved], summaries[:saved], payloads[:saved])
		if err != nil {
			fail(w, err)
			return
		}
	}
	reply(w, map[string]int{"saved": saved, "existing": existing, "invalid": invalid})
}

func (s *server) uploadTrace(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, traceLimit))
	if err != nil {
		http.Error(w, "Trace too large", 413)
		return
	}
	n, err := s.storeTrace(r.Context(), r.PathValue("hex"), data)
	if err == invalidTrace {
		http.Error(w, err.Error(), 400)
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, n)
}
func (s *server) importList(w http.ResponseWriter, r *http.Request) {
	q := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("q")))
	var result json.RawMessage
	if len(q) > 256 {
		http.Error(w, "Invalid search", 400)
		return
	}
	err := s.db.QueryRow(r.Context(), `SELECT coalesce(jsonb_agg(p),'[]') FROM (SELECT aircraft || jsonb_build_object('ArchiveID',id,'Metadata',to_jsonb(m)) p FROM daily_traces CROSS JOIN LATERAL jsonb_array_elements(summaries) a(aircraft) `+registryJoin+` WHERE `+registryMatch+` ORDER BY day DESC,id DESC LIMIT 100) matches`, q).Scan(&result)
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, result)
}
func (s *server) importReplay(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	var hex string
	var data []byte
	if err = s.db.QueryRow(r.Context(), `SELECT hex,payload FROM daily_traces WHERE id=$1`, id).Scan(&hex, &data); err != nil {
		http.NotFound(w, r)
		return
	}
	points, err := decodeTrace(data, hex)
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, points)
}
