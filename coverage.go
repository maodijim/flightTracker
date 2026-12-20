package main

import "time"

// Keep only recent positions and one peak count per minute for each circle.
type areaHistory struct {
	last    time.Time
	sampled map[string]time.Time
	fixes   map[string]time.Time
	peaks   [10]struct {
		minute int64
		count  int
	}
}

func (h *areaHistory) observe(now time.Time, a Area, provider string, rows []Plane) {
	if h.sampled == nil {
		h.sampled = make(map[string]time.Time)
		h.fixes = make(map[string]time.Time)
	}
	h.sampled[provider] = now
	for id, at := range h.fixes {
		if now.Sub(at) >= time.Minute {
			delete(h.fixes, id)
		}
	}
	for _, p := range rows {
		if p.Hex == "" || now.Sub(p.At) >= time.Minute || !insideArea(a, p) {
			continue
		}
		h.last = now
		if p.At.After(h.fixes[p.Hex]) {
			h.fixes[p.Hex] = p.At
		}
	}
	minute := now.Unix() / 60
	bucket := &h.peaks[minute%10]
	if bucket.minute != minute {
		bucket.minute = minute
		bucket.count = 0
	}
	bucket.count = max(bucket.count, len(h.fixes))
}

func (h *areaHistory) due(now time.Time, r sourcePolicy, window time.Duration) bool {
	if r.AreaWindow > 0 {
		window = time.Duration(r.AreaWindow) * time.Second
	}
	if h == nil || now.Sub(h.last) >= window {
		return true
	}
	if (r.provider == exchangeName || r.provider == fr24Name) && !r.PaidBackup {
		return false
	}
	last := h.sampled[r.provider]
	if now.Sub(last) < window {
		return false
	}
	if r.Resample > 0 && now.Sub(last) >= time.Duration(r.Resample)*time.Minute {
		return true
	}
	peak, fresh := 0, 0
	for _, bucket := range h.peaks {
		if now.Unix()/60-bucket.minute < 10 {
			peak = max(peak, bucket.count)
		}
	}
	for _, at := range h.fixes {
		if now.Sub(at) < time.Minute {
			fresh++
		}
	}
	return fresh == 0 || fresh*100 < peak*r.Coverage
}
