package webui

import (
	"encoding/csv"
	"encoding/json"
	"net/http"
	"skimmaster/internal/sinks"
	"skimmaster/internal/worker"
	"strconv"
	"strings"
	"time"
)

type Spot struct {
	UTC     time.Time `json:"timestamp"`
	RF      int64     `json:"rf_hz"`
	Mode    string    `json:"mode"`
	Call    string    `json:"callsign"`
	SNR     *float64  `json:"snr_db,omitempty"`
	WPM     *float64  `json:"wpm,omitempty"`
	Decoder string    `json:"decoder_id"`
	Profile string    `json:"profile"`
	Hits    int       `json:"hits"`
}

func (p Spot) row() Row {
	return Row{p.UTC.Format("15:04:05"), frequency(p.RF), p.Mode, p.Call, number(p.SNR), number(p.WPM), p.Decoder, p.Profile, str(p.Hits)}
}

// Search only the bounded display ring. A duplicate updates recency and
// moves to the front without retaining a second key index.
func (s *StateStore) addSpot(e worker.Event) Row {
	p := Spot{e.Timestamp.UTC(), e.RF, e.Mode, e.Callsign, e.SNR, e.WPM, e.DecoderID, s.profile.Profile, 1}
	if p.Mode == "" {
		p.Mode = s.dec[e.DecoderID].mode
	}
	r := &s.spots
	if s.window > 0 {
		for age := 0; age < len(r.data); age++ {
			i := (r.next + len(r.data) - 1 - age) % len(r.data)
			old := r.data[i]
			if p.Profile != old.Profile || p.RF != old.RF || p.Mode != old.Mode || !strings.EqualFold(p.Call, old.Call) || p.UTC.Sub(old.UTC).Abs() > s.window {
				continue
			}
			p.Hits += old.Hits
			if old.UTC.After(p.UTC) {
				p.UTC = old.UTC
			}
			for ; age > 0; age-- {
				r.data[i] = r.data[(i+1)%len(r.data)]
				i = (i + 1) % len(r.data)
			}
			r.data[i] = p
			return p.row()
		}
	}
	r.push(p)
	return p.row()
}
func safeCSV(value string) string {
	if v := strings.TrimSpace(value); len(v) > 0 && strings.ContainsAny(v[:1], "=+-@") {
		return "'" + value
	}
	return value
}
func (s *Server) export(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := 200
	if q.Has("limit") {
		n, e := strconv.Atoi(q.Get("limit"))
		if e != nil || n < 1 || n > 200 {
			http.Error(w, "limit must be 1..200", 400)
			return
		}
		limit = n
	}
	s.state.mu.RLock()
	all := s.state.spots.recent()
	s.state.mu.RUnlock()
	result := all[:0]
	for _, p := range all {
		if q.Get("mode") != "" && !strings.EqualFold(q.Get("mode"), p.Mode) || q.Get("callsign") != "" && !strings.EqualFold(q.Get("callsign"), p.Call) || q.Get("profile") != "" && q.Get("profile") != p.Profile {
			continue
		}
		result = append(result, p)
		if len(result) == limit {
			break
		}
	}
	switch r.URL.Path {
	case "/spots.json":
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(result)
	case "/spots.csv":
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		c := csv.NewWriter(w)
		defer c.Flush()
		c.Write([]string{"timestamp", "rf_hz", "mode", "callsign", "snr_db", "wpm", "decoder_id", "profile", "hits"})
		for _, p := range result {
			cells := p.row()
			cells[0] = p.UTC.Format(time.RFC3339Nano)
			cells[1] = str(p.RF)
			for _, i := range []int{3, 6, 7} {
				cells[i] = safeCSV(cells[i])
			}
			for _, i := range []int{4, 5} {
				if cells[i] == "—" {
					cells[i] = ""
				}
			}
			if c.Write(cells) != nil {
				return
			}
		}
	case "/spots.adi":
		w.Header().Set("Content-Type", "application/octet-stream")
		for _, p := range result {
			data := sinks.ADIF(worker.Event{Timestamp: p.UTC, RF: p.RF, Mode: p.Mode, Record: worker.Record{Callsign: p.Call}})
			if len(data) > 0 {
				if _, err := w.Write(data); err != nil {
					return
				}
			}
		}
	}
}
