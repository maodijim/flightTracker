package main

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"golang.org/x/sync/singleflight"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

func (s *server) searchSettings(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if r.Method == "PUT" {
		var v struct {
			Key   string
			Limit int
			Clear bool
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&v) != nil || v.Limit < 0 || v.Limit > 1000 || v.Key != "" && !validKey.MatchString(v.Key) {
			http.Error(w, "Invalid settings", 400)
			return
		}
		if v.Clear {
			v.Limit = 0
		}
		_, err := s.db.Exec(ctx, `UPDATE web_search SET token=CASE WHEN $1 THEN '' ELSE coalesce(nullif($2::text,''),token) END,cap=$3`, v.Clear, v.Key, v.Limit)
		if err != nil {
			fail(w, err)
			return
		}
	}
	var saved bool
	var cap, used int
	err := s.db.QueryRow(ctx, `SELECT token<>'',cap,CASE WHEN day=(now() AT TIME ZONE 'UTC')::date THEN used ELSE 0 END FROM web_search`).Scan(&saved, &cap, &used)
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, map[string]any{"saved": saved, "limit": cap, "used": used})
}

type checkInput struct {
	Flight, Hex, Date, Number, Action, Origin, Destination string
	Start                                                  time.Time
}
type checkedRoute struct {
	Origin, Destination *airport
	Source              string
	Links               []string
}

func stationCode(code string) *airport {
	a := stations()[code]
	if a == nil {
		return nil
	}
	return &airport{Name: a.Name, IATA: a.IATA, ICAO: a.ICAO, Position: &[2]float64{a.Lat, a.Lon}}
}

type webHit struct{ Title, Description, URL string }

var pairRE = regexp.MustCompile(`\b([A-Z]{3})\s*(?:→|->|–|-|to|TO)\s*([A-Z]{3})\b`)
var numberRE = regexp.MustCompile(`^[A-Z0-9]{2}[0-9]{1,4}$`)

func matchHits(hits []webHit, v checkInput) checkedRoute {
	d, _ := time.Parse(time.DateOnly, v.Date)
	number := v.Number
	if number == "" {
		number = v.Flight
	}
	ident := regexp.MustCompile(`\b(?:` + v.Flight + `|` + number[:2] + ` ?` + number[2:] + `)\b`)
	out := checkedRoute{}
	seen := map[string]bool{}
	pair := ""
	for _, h := range hits {
		u, e := url.Parse(h.URL)
		if e != nil || u.Scheme != "https" || u.User != nil {
			continue
		}
		host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
		if host == "" {
			continue
		}
		text := h.Title + " " + h.Description
		if !ident.MatchString(text) || !(strings.Contains(text, v.Date) || strings.Contains(text, d.Format("Jan 2, 2006")) || strings.Contains(text, d.Format("January 2, 2006")) || strings.Contains(text, d.Format("2 Jan 2006"))) {
			continue
		}
		for _, p := range pairRE.FindAllStringSubmatch(text, -1) {
			a, b := stationCode(p[1]), stationCode(p[2])
			if a == nil || b == nil || p[1] == p[2] {
				continue
			}
			if pair != "" && pair != p[1]+p[2] {
				return checkedRoute{}
			}
			pair = p[1] + p[2]
			if !seen[host] {
				out.Links = append(out.Links, h.URL)
				seen[host] = true
			}
			out.Origin = a
			out.Destination = b
		}
	}
	if len(seen) < 2 {
		return checkedRoute{}
	}
	out.Source = "Brave Search"
	return out
}
func (s *server) checkHandler(base string) http.HandlerFunc {
	var group singleflight.Group
	return func(w http.ResponseWriter, r *http.Request) {
		var v checkInput
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&v) != nil || !airlineCallsign.MatchString(v.Flight) || !hexPattern.MatchString(v.Hex) || v.Start.IsZero() || v.Number != "" && !numberRE.MatchString(v.Number) {
			http.Error(w, "Invalid flight", 400)
			return
		}
		if _, e := time.Parse(time.DateOnly, v.Date); e != nil {
			http.Error(w, "Invalid date", 400)
			return
		}
		leg := v.Hex + ":" + v.Flight + ":" + v.Start.UTC().Format(time.RFC3339Nano)
		ctx := r.Context()
		switch v.Action {
		case "save":
			a, b := stationCode(v.Origin), stationCode(v.Destination)
			if a == nil || b == nil || *a.Position == *b.Position {
				http.Error(w, "Enter two different airport codes", 400)
				return
			}
			result := checkedRoute{Origin: a, Destination: b, Source: "Manual correction"}
			_, e := s.db.Exec(ctx, `INSERT INTO route_checks(leg,result,manual) VALUES($1,$2,true) ON CONFLICT(leg) DO UPDATE SET result=excluded.result,manual=true,checked=now()`, leg, result)
			if e != nil {
				fail(w, e)
				return
			}
			reply(w, result)
		case "clear":
			_, e := s.db.Exec(ctx, `DELETE FROM route_checks WHERE leg=$1`, leg)
			if e != nil {
				fail(w, e)
				return
			}
			reply(w, checkedRoute{})
		case "lookup":
			result, e, _ := group.Do(leg+v.Date, func() (any, error) {
				ctx, cancel := context.WithTimeout(context.Background(), 9*time.Second)
				defer cancel()
				return s.webRoute(ctx, base, leg, v)
			})
			if e != nil {
				http.Error(w, "Search unavailable", 502)
				return
			}
			reply(w, result)
		default:
			http.Error(w, "Invalid action", 400)
		}
	}
}
func (s *server) webRoute(ctx context.Context, base, leg string, v checkInput) (checkedRoute, error) {
	var result checkedRoute
	key := leg + ":" + v.Date
	err := s.db.QueryRow(ctx, `SELECT result FROM route_checks WHERE (leg=$1 AND manual) OR (leg=$2 AND checked>now()-interval '12 hours') ORDER BY manual DESC LIMIT 1`, leg, key).Scan(&result)
	if !errors.Is(err, pgx.ErrNoRows) {
		return result, err
	}
	var token string
	err = s.db.QueryRow(ctx, `UPDATE web_search SET day=(now() AT TIME ZONE 'UTC')::date,used=CASE WHEN day=(now() AT TIME ZONE 'UTC')::date THEN used+1 ELSE 1 END WHERE token<>'' AND cap>0 AND (day IS DISTINCT FROM (now() AT TIME ZONE 'UTC')::date OR used<cap) RETURNING token`).Scan(&token)
	if errors.Is(err, pgx.ErrNoRows) {
		return result, nil
	}
	if err != nil {
		return result, err
	}
	number := v.Number
	if number == "" {
		number = v.Flight
	}
	req, err := http.NewRequestWithContext(ctx, "GET", base+"?text_decorations=false&q="+url.QueryEscape(number+" flight status "+v.Date+" departure arrival"), nil)
	if err != nil {
		return result, err
	}
	req.Header.Set("X-Subscription-Token", token)
	req.Header.Set("Accept", "application/json")
	res, err := (&http.Client{Timeout: 7 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Do(req)
	if err != nil {
		return result, err
	}
	defer res.Body.Close()
	var data struct{ Web struct{ Results []webHit } }
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(&data) != nil {
		return result, errors.New("search unavailable")
	}
	result = matchHits(data.Web.Results, v)
	_, err = s.db.Exec(ctx, `INSERT INTO route_checks(leg,result,manual) VALUES($1,$2,false) ON CONFLICT(leg) DO UPDATE SET result=excluded.result,checked=now()`, key, result)
	return result, err
}
