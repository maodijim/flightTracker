package main

import (
	"encoding/json"
	"net/http"
)

const cleanupSQL = `DELETE FROM positions WHERE observed<now()-(SELECT positions FROM retention)*interval '24 hours';
DELETE FROM weather_history WHERE observed<now()-(SELECT nullif(weather,0) FROM retention)*interval '24 hours';
DELETE FROM radar_tiles WHERE observed<now()-(SELECT nullif(radar,0) FROM retention)*interval '24 hours';
DELETE FROM events WHERE observed<now()-(SELECT events FROM retention)*interval '24 hours';
DELETE FROM daily_traces WHERE imported_at<now()-(SELECT nullif(archives,0) FROM retention)*interval '24 hours'`

func (s *server) retention(w http.ResponseWriter, r *http.Request) {
	var p struct {
		Positions, Events, Archives int
		Weather, Radar              *int
	}
	if r.Method == http.MethodPut {
		p.Archives = -1
		invalid := func(days *int) bool { return days != nil && (*days < 0 || *days > 3650) }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&p) != nil || p.Positions < 1 || p.Positions > 3650 || p.Events < 1 || p.Events > 3650 || invalid(&p.Archives) || invalid(p.Weather) || invalid(p.Radar) {
			http.Error(w, "Invalid retention", 400)
			return
		}
		if _, err := s.db.Exec(r.Context(), `UPDATE retention SET positions=$1,events=$2,archives=$3,
 weather=coalesce($4,weather),radar=coalesce($5,radar)`, p.Positions, p.Events, p.Archives, p.Weather, p.Radar); err != nil {
			fail(w, err)
			return
		}
	}
	if err := s.db.QueryRow(r.Context(), `SELECT positions,events,archives,weather,radar FROM retention`).Scan(&p.Positions, &p.Events, &p.Archives, &p.Weather, &p.Radar); err != nil {
		fail(w, err)
		return
	}
	reply(w, p)
}
