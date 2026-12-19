package main

import (
	"encoding/json"
	"net/http"
)

const cleanupSQL = `DELETE FROM positions WHERE observed<now()-(SELECT positions FROM retention)*interval '24 hours';
DELETE FROM events WHERE observed<now()-(SELECT events FROM retention)*interval '24 hours';
DELETE FROM daily_traces WHERE imported_at<now()-(SELECT nullif(archives,0) FROM retention)*interval '24 hours'`

func (s *server) retention(w http.ResponseWriter, r *http.Request) {
	var p struct{ Positions, Events, Archives int }
	if r.Method == http.MethodPut {
		p.Archives = -1
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&p) != nil || p.Positions < 1 || p.Positions > 3650 || p.Events < 1 || p.Events > 3650 || p.Archives < 0 || p.Archives > 3650 {
			http.Error(w, "Invalid retention", 400)
			return
		}
		if _, err := s.db.Exec(r.Context(), `UPDATE retention SET positions=$1,events=$2,archives=$3`, p.Positions, p.Events, p.Archives); err != nil {
			fail(w, err)
			return
		}
	} else if err := s.db.QueryRow(r.Context(), `SELECT positions,events,archives FROM retention`).Scan(&p.Positions, &p.Events, &p.Archives); err != nil {
		fail(w, err)
		return
	}
	reply(w, p)
}
