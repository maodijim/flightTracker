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

const exchangeName = "ADS-B Exchange"
const fiName = "adsb.fi"

func (s *server) effectiveExchangeKey() string {
	if s.exchangeKey != "" {
		return s.exchangeKey
	}
	return os.Getenv("ADSBEXCHANGE_API_KEY")
}

type intervals struct {
	ADSB      int `json:"adsb"`
	Airplanes int `json:"airplanes"`
	OpenSky   int `json:"opensky"`
	Exchange  int `json:"exchange"`
	Fi        int `json:"fi"`
	FR24      int `json:"fr24"`
	FR24Areas int `json:"fr24Areas"`
}

func (p intervals) valid() bool {
	if (p.FR24 != 0 && (p.FR24 < 10 || p.FR24 > 3600)) || (p.FR24Areas != 0 && p.FR24Areas != 1) {
		return false
	}
	if p.Fi != 0 && (p.Fi < 10 || p.Fi > 3600) {
		return false
	}
	return p.ADSB >= 10 && p.ADSB <= 3600 && p.Airplanes >= 10 && p.Airplanes <= 3600 && p.OpenSky >= 24 && p.OpenSky <= 3600 && p.Exchange >= 10 && p.Exchange <= 3600
}

type sourceMask uint8

const (
	adsbSource sourceMask = 1 << iota
	airplanesSource
	skySource
	exchangeSource
	fiSource
	fr24Source
)

// Called under s.mu. Measure intervals between starts, excluding ad hoc lookups.
func (s *server) dueSources(now time.Time, airplanesEnabled bool) sourceMask {
	var ready sourceMask
	for i, seconds := range []int{s.polling.ADSB, s.polling.Airplanes, s.polling.OpenSky, s.polling.Exchange, s.polling.Fi, s.polling.FR24} {
		if seconds == 0 {
			continue
		}
		bit := sourceMask(1 << i)
		if bit == fr24Source && (s.fr24Token() == "" || (len(s.config.Flights) == 0 && s.polling.FR24Areas == 0)) {
			continue
		}
		if bit == exchangeSource && s.effectiveExchangeKey() == "" {
			continue
		}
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
	p := intervals{Exchange: 30, Fi: 20}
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
