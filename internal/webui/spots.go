package webui

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"net/http"
	"net/url"
	"skimmaster/internal/router"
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

func (p Spot) cwRow(hits int) Row {
	row := p.row()
	row[1], row[8] = router.CWDisplayKHz(p.RF), str(hits)
	return row
}

// Keep the export ring at measured RF and group only operator-facing CW rows.
func (s *StateStore) addSpot(e worker.Event) Row {
	p := Spot{e.Timestamp.UTC(), e.RF, e.Mode, e.Callsign, e.SNR, e.WPM, e.DecoderID, s.profile.Profile, 1}
	if p.Mode == "" {
		p.Mode = s.dec[e.DecoderID].mode
	}
	s.store(&s.spots, p)
	if p.Mode == "CW" {
		if !s.calls.Observe(p.RF, p.Call, p.UTC, p) {
			// The periodic snapshot refreshes hits without prepending repeats.
			return nil
		}
		return p.cwRow(1)
	}
	return s.store(&s.other, p).row()
}

func (s *StateStore) store(r *ring[Spot], p Spot) Spot {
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
			return p
		}
	}
	r.push(p)
	return p
}
func safeCSV(value string) string {
	if v := strings.TrimSpace(value); len(v) > 0 && strings.ContainsAny(v[:1], "=+-@") {
		return "'" + value
	}
	return value
}

const (
	MaxRecords = 200
	MaxBytes   = 1 << 20
	MaxExports = 8
	MaxQuery   = 4096
)

func (s *Server) export(w http.ResponseWriter, r *http.Request) {
	select {
	case s.exports <- struct{}{}:
		defer func() { <-s.exports }()
	default:
		http.Error(w, "busy", 429)
		return
	}
	bad := func() { http.Error(w, "invalid filter, use RFC3339 UTC and limit 1..200", 400) }
	if len(r.URL.RawQuery) > MaxQuery {
		bad()
		return
	}
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		bad()
		return
	}
	for _, v := range q {
		if len(v) != 1 {
			bad()
			return
		}
	}
	limit := MaxRecords
	if q.Has("limit") {
		limit, err = strconv.Atoi(q.Get("limit"))
		if err != nil || limit < 1 || limit > MaxRecords {
			bad()
			return
		}
	}
	var since time.Time
	if raw := q.Get("since"); raw != "" {
		since, err = time.Parse(time.RFC3339, raw)
		_, offset := since.Zone()
		if err != nil || offset != 0 {
			bad()
			return
		}
	}
	s.state.mu.RLock()
	all := s.state.spots.recent()
	s.state.mu.RUnlock()
	result := all[:0]
	for _, p := range all {
		if p.UTC.Before(since) || q.Get("mode") != "" && !strings.EqualFold(q.Get("mode"), p.Mode) || q.Get("callsign") != "" && !strings.EqualFold(q.Get("callsign"), p.Call) || q.Get("profile") != "" && q.Get("profile") != p.Profile {
			continue
		}
		result = append(result, p)
	}
	body, n, truncated := encodeSpots(r.URL.Path, result, limit, MaxBytes)
	w.Header().Set("Content-Type", map[string]string{"/spots.json": "application/json", "/spots.csv": "text/csv; charset=utf-8", "/spots.adi": "application/octet-stream"}[r.URL.Path])
	w.Header().Set("X-SkimMaster-Records", strconv.Itoa(n))
	w.Header().Set("X-SkimMaster-Truncated", strconv.FormatBool(truncated))
	w.Write(body)
}
func encodeSpots(path string, spots []Spot, limit, budget int) ([]byte, int, bool) {
	var out, line bytes.Buffer
	c := csv.NewWriter(&line)
	reserve := 0
	if path == "/spots.json" {
		out.WriteByte('[')
		reserve = 1
	}
	if path == "/spots.csv" {
		out.WriteString("timestamp,rf_hz,mode,callsign,snr_db,wpm,decoder_id,profile,hits\n")
	}
	n := 0
	truncated := false
	for _, p := range spots {
		line.Reset()
		switch path {
		case "/spots.json":
			if n > 0 {
				line.WriteByte(',')
			}
			data, err := json.Marshal(p)
			if err != nil {
				continue
			}
			line.Write(data)
		case "/spots.csv":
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
			c.Write(cells)
			c.Flush()
		case "/spots.adi":
			data := sinks.ADIF(worker.Event{Timestamp: p.UTC, RF: p.RF, Mode: p.Mode, Record: worker.Record{Callsign: p.Call}})
			if len(data) == 0 {
				continue
			}
			line.Write(data)
		}
		if n >= limit || out.Len()+line.Len()+reserve > budget {
			truncated = true
			break
		}
		out.Write(line.Bytes())
		n++
	}
	if reserve > 0 {
		out.WriteByte(']')
	}
	return out.Bytes(), n, truncated
}
