package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"log"
	"net/http"
	"regexp"
	"time"
)

const enqueueBatch = positionInsert + `, emitted AS (` + eventInsert + ` RETURNING id,payload)
 INSERT INTO alert_queue(event_id,channel)
 SELECT e.id,h.channel FROM emitted e CROSS JOIN alert_hooks h CROSS JOIN tracker_config c
 WHERE CASE WHEN jsonb_array_length(c.settings->'Flights')>0 THEN EXISTS (
 SELECT 1 FROM jsonb_array_elements_text(c.settings->'Flights') AS targets(key)
 WHERE key IN (e.payload->'Plane'->>'Flight', '@'||upper(e.payload->'Plane'->>'Hex'))
 AND NOT (COALESCE(c.settings->'Paused','[]'::jsonb) ? key))
 ELSE EXISTS(SELECT FROM jsonb_to_recordset(c.settings->'Areas') a("Lat" float8,"Lon" float8,"Radius" int)
 WHERE ST_DWithin(ST_SetSRID(ST_MakePoint(a."Lon",a."Lat"),4326)::geography,ST_SetSRID(ST_MakePoint((e.payload->'Plane'->>'Lon')::float8,(e.payload->'Plane'->>'Lat')::float8),4326)::geography,a."Radius"*1852)) END`

var hookPatterns = map[string]*regexp.Regexp{
	"telegram": regexp.MustCompile(`^[0-9]+:[A-Za-z0-9_-]+$`),
	"slack":    regexp.MustCompile(`^https://hooks\.slack\.com/services/[A-Za-z0-9_-]+/[A-Za-z0-9_-]+/[A-Za-z0-9_-]+$`),
	"discord":  regexp.MustCompile(`^https://discord\.com/api/webhooks/[0-9]+/[A-Za-z0-9_-]+$`),
}
var chatPattern = regexp.MustCompile(`^(-?[0-9]+|@[A-Za-z0-9_]+)$`)

type hook struct{ Secret, Chat, Action string }

func (h hook) valid(c string) bool {
	return hookPatterns[c] != nil && hookPatterns[c].MatchString(h.Secret) && (c != "telegram" || chatPattern.MatchString(h.Chat))
}
func (s *server) hooks(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c := r.PathValue("channel")
	if r.Method == "GET" {
		var list []string
		err := s.db.QueryRow(ctx, `SELECT ARRAY(SELECT channel FROM alert_hooks)`).Scan(&list)
		if err != nil {
			fail(w, err)
			return
		}
		reply(w, list)
		return
	}
	var h hook
	if hookPatterns[c] == nil || json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&h) != nil {
		http.Error(w, "Invalid channel", 400)
		return
	}
	var err error
	switch h.Action {
	case "remove":
		_, err = s.db.Exec(ctx, `DELETE FROM alert_hooks WHERE channel=$1`, c)
	case "save":
		if !h.valid(c) {
			http.Error(w, "Invalid credentials", 400)
			return
		}
		_, err = s.db.Exec(ctx, `INSERT INTO alert_hooks VALUES($1,$2,$3) ON CONFLICT(channel) DO UPDATE SET secret=excluded.secret,chat=excluded.chat`, c, h.Secret, h.Chat)
	case "test":
		if s.db.QueryRow(ctx, `SELECT secret,chat FROM alert_hooks WHERE channel=$1`, c).Scan(&h.Secret, &h.Chat) != nil || !h.send(ctx, c, "FlightTracker · Test notification") {
			http.Error(w, "Delivery failed", 502)
			return
		}
	default:
		http.Error(w, "Invalid action", 400)
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, true)
}

var hookClient = &http.Client{Timeout: 6 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (h hook) send(ctx context.Context, c, text string) bool {
	if !h.valid(c) {
		return false
	}
	url := h.Secret
	body := map[string]any{"text": text}
	switch c {
	case "telegram":
		url = "https://api.telegram.org/bot" + h.Secret + "/sendMessage"
		body["chat_id"] = h.Chat
	case "discord":
		body = map[string]any{"content": text, "allowed_mentions": map[string]any{"parse": []string{}}}
	case "slack":
		body["mrkdwn"] = false
	}
	data, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(data))
	if err != nil {
		return false
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := hookClient.Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	return res.StatusCode >= 200 && res.StatusCode < 300
}

type alertEvent struct {
	Plane     Plane
	Kind      string
	Recovered bool
}

func (e alertEvent) message() string {
	p := e.Plane
	kind := "Takeoff"
	if e.Kind == "降落" {
		kind = "Landing"
	}
	if e.Recovered {
		kind = "Landing detected after signal gap"
	}
	name := p.Flight
	if !airlineCallsign.MatchString(name) {
		name = p.Hex
		if regexp.MustCompile(`^[A-Z0-9-]{1,12}$`).MatchString(p.Flight) {
			name = p.Flight
		}
	}
	where := fmt.Sprintf("%.4f, %.4f", p.Lat, p.Lon)
	if a := nearbyAirport(p.Lat, p.Lon); a != nil {
		where = a.ICAO + " " + a.IATA + " · " + where
	}
	return fmt.Sprintf("FlightTracker · %s · %s\n%s\nObserved %s", name, kind, where, p.At.UTC().Format(time.RFC3339))
}
func (s *server) deliverAlerts() {
	ctx := context.Background()
	for {
		err := s.deliverNext(ctx)
		if err != nil {
			if !errors.Is(err, pgx.ErrNoRows) {
				log.Print("Alert queue unavailable")
			}
			time.Sleep(5 * time.Second)
		}
	}
}
func (s *server) deliverNext(ctx context.Context) error {
	var id int64
	var c string
	var h hook
	var e alertEvent
	var tries int
	err := s.db.QueryRow(ctx, `WITH next AS (SELECT event_id,channel FROM alert_queue WHERE due<=now() AND attempts<5 ORDER BY due,event_id LIMIT 1 FOR UPDATE SKIP LOCKED)
 UPDATE alert_queue q SET attempts=q.attempts+1,due=now()+interval '15 seconds'*(1<<q.attempts)
 FROM next n,alert_hooks h,events e WHERE q.channel=n.channel AND q.event_id=n.event_id AND h.channel=q.channel AND e.id=q.event_id RETURNING e.id,h.channel,h.secret,h.chat,e.payload,q.attempts`).Scan(&id, &c, &h.Secret, &h.Chat, &e, &tries)
	if err != nil {
		return err
	}
	if h.send(ctx, c, e.message()) {
		_, err = s.db.Exec(ctx, `DELETE FROM alert_queue WHERE event_id=$1 AND channel=$2`, id, c)
	} else {
		log.Printf("%s delivery failed for event %d (attempt %d/5)", c, id, tries)
	}
	return err
}
