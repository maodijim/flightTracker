package main

import (
	"encoding/json"
	"net/http"
	"os"
	"time"
)

func (s *server) effectiveADSBKey() string {
	if s.adsbKey != "" {
		return s.adsbKey
	}
	return os.Getenv("ADSB_LOL_API_KEY")
}
func (s *server) adsbDefault() int {
	if s.effectiveADSBKey() == "" {
		return 180
	}
	return 12
}

type intervals struct {
	ADSB      int `json:"adsb"`
	Airplanes int `json:"airplanes"`
	OpenSky   int `json:"opensky"`
}

func (p intervals) valid() bool {
	return p.ADSB >= 10 && p.ADSB <= 3600 && p.Airplanes >= 10 && p.Airplanes <= 3600 && p.OpenSky >= 24 && p.OpenSky <= 3600
}

type sourceMask uint8

const (
	adsbSource sourceMask = 1 << iota
	airplanesSource
	skySource
)

// Called under s.mu. Measure intervals between starts, excluding ad hoc lookups.
func (s *server) dueSources(now time.Time, airplanesEnabled bool) sourceMask {
	var ready sourceMask
	for i, seconds := range []int{s.polling.ADSB, s.polling.Airplanes, s.polling.OpenSky} {
		bit := sourceMask(1 << i)
		if i < len(s.pacers) && now.Before(s.pacers[i].cooldown()) {
			continue
		}
		if s.busy&bit != 0 || now.Sub(s.lastStart[i]) < time.Duration(seconds)*time.Second {
			continue
		}
		if bit == airplanesSource && !airplanesEnabled {
			continue
		}
		if bit == skySource && (s.sky == nil || now.Before(s.sky.snapshot().Next)) {
			continue
		}
		ready |= bit
		s.lastStart[i] = now
	}
	s.busy |= ready
	return ready
}

func (s *server) setPolling(w http.ResponseWriter, r *http.Request) {
	var p intervals
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 512)).Decode(&p) != nil || !p.valid() {
		http.Error(w, "无效参数", 400)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	auto := p.ADSB == s.adsbDefault()
	if _, err := s.db.Exec(r.Context(), `UPDATE tracker_config SET polling=$1,adsb_auto=$2 WHERE id`, p, auto); err != nil {
		fail(w, err)
		return
	}
	s.polling = p
	s.adsbAuto = auto
	reply(w, p)
}
