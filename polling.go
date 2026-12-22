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
	ADSB      int         `json:"adsb"`
	Airplanes int         `json:"airplanes"`
	OpenSky   int         `json:"opensky"`
	Exchange  int         `json:"exchange"`
	Fi        int         `json:"fi"`
	FR24      int         `json:"fr24"`
	FR24Areas int         `json:"fr24Areas"`
	SDK       *sdkPolling `json:"sdk,omitempty"`
}

func (p intervals) valid() bool {
	if p.SDK != nil && !p.SDK.valid() {
		return false
	}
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

func (p intervals) markerSeconds(status map[string]string, sky string, rules policies, retry map[string]time.Time) int {
	shortest := 0
	consider := func(seconds, area int, mode string) {
		if seconds <= 0 || mode == "disabled" {
			return
		}
		if area > 0 && (mode == "area" || mode == "all" && area < seconds) {
			seconds = area
		}
		if shortest == 0 || seconds < shortest {
			shortest = seconds
		}
	}
	for i, seconds := range p.trackingIntervals() {
		name := providerNames[i]
		state := status[name]
		if name == "OpenSky" {
			state = sky
		}
		if state == "Online" && retry[name].IsZero() {
			consider(seconds, rules[name].Area, rules[name].Mode)
		}
	}
	if status[sdkName] == "Online" {
		sdk := p.sdkSettings()
		consider(sdk.Interval, sdk.Area, sdk.Mode)
	}
	return max(120, shortest)
}

func (p intervals) trackingIntervals() [6]int {
	return [6]int{p.ADSB, p.Airplanes, p.OpenSky, p.Exchange, p.Fi, p.FR24}
}

// Called under s.mu. Measure intervals between starts, excluding ad hoc lookups.
func (s *server) dueSources(now time.Time, airplanesEnabled bool) sourceMask {
	var ready sourceMask
	active := s.config.activeFlights()
	for i, seconds := range s.polling.trackingIntervals() {
		s.dueFlights[i] = nil
		if seconds == 0 {
			continue
		}
		bit := sourceMask(1 << i)
		rule := s.policy(i)
		if rule.Mode == "disabled" || bit == fr24Source && s.fr24Token() == "" {
			continue
		}
		if bit == exchangeSource && s.effectiveExchangeKey() == "" {
			continue
		}
		if i < len(s.pacers) && now.Before(s.pacers[i].cooldown()) {
			continue
		}
		if s.busy&bit != 0 {
			continue
		}
		if bit == airplanesSource && !airplanesEnabled {
			continue
		}
		if bit == skySource && (s.sky == nil || now.Before(s.sky.snapshot().Next)) {
			continue
		}
		area := rule.Area
		if area == 0 {
			area = seconds
		}
		baseDue := now.Sub(s.lastStart[i]) >= time.Duration(seconds)*time.Second
		if rule.Mode != "area" {
			policy := sdkPolling{Mode: rule.Mode, Delay: rule.Delay, Interval: seconds, Fixed: s.polling.sdkSettings().Fixed}
			for _, f := range active {
				a := s.fallback.tracks[f]
				delay, retry := a.timing(now, policy)
				if rule.Mode == "fallback" && (a.confirmedGround() || s.seen[f].IsZero() || now.Sub(s.seen[f]) < delay) {
					continue
				}
				if bit == skySource {
					retry = max(retry, 24*time.Second)
				}
				if bit == adsbSource && s.effectiveADSBKey() == "" {
					retry = max(retry, time.Duration(seconds)*time.Second)
				}
				last := s.approachDue[i][f]
				if last.IsZero() {
					last = s.lastStart[i]
				}
				if now.Sub(last) >= retry {
					s.dueFlights[i] = append(s.dueFlights[i], f)
				}
			}
		}
		if len(s.dueFlights[i]) > 0 || baseDue && rule.Mode != "area" && rule.Mode != "fallback" && len(s.config.Areas)+len(s.config.Flights) == 0 {
			if baseDue {
				s.lastStart[i] = now
			}
			ready |= bit
		}
		if (rule.Mode == "all" || rule.Mode == "area") && now.Sub(s.areaStart[i]) >= time.Duration(area)*time.Second {
			s.areaStart[i] = now
			ready |= bit
		}
	}
	s.busy |= ready
	return ready
}

func (s *server) setPolling(w http.ResponseWriter, r *http.Request) {
	var input struct {
		intervals
		Rules policies `json:"rules"`
	}
	input.intervals = intervals{Exchange: 30, Fi: 20}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&input) != nil || !input.valid() || !input.Rules.valid() {
		http.Error(w, "无效参数", 400)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p := input.intervals
	if p.SDK == nil {
		p.SDK = s.polling.SDK
	}
	if input.Rules == nil {
		input.Rules = s.rules
	}
	auto := p.ADSB == s.adsbDefault()
	if _, err := s.db.Exec(r.Context(), `UPDATE tracker_config SET polling=$1,adsb_auto=$2,source_rules=$3 WHERE id`, p, auto, input.Rules); err != nil {
		fail(w, err)
		return
	}
	s.polling = p
	s.rules = input.Rules
	s.adsbAuto = auto
	reply(w, p)
}
