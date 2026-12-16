package worker

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"skimmaster/internal/router"
)

const MaxNDJSONLineBytes = 64 * 1024

// lines reserves one extra byte for a possible CR. After overflow, retain
// nothing further until LF, including when the pipe never terminates a line.
func lines(input io.Reader, visit func([]byte, bool)) error {
	r := bufio.NewReader(input)
	b := make([]byte, 0, MaxNDJSONLineBytes+1)
	over := false
	for {
		part, err := r.ReadSlice('\n')
		if err == nil {
			part = part[:len(part)-1]
		}
		if !over {
			if len(part) > cap(b)-len(b) {
				b = append(b, part[:cap(b)-len(b)]...)
				over = true
			} else {
				b = append(b, part...)
			}
		}
		if err == bufio.ErrBufferFull {
			continue
		}
		if err == nil {
			b = bytes.TrimSuffix(b, []byte{'\r'})
		}
		if over || len(b) > MaxNDJSONLineBytes {
			visit(b, true)
		} else if len(bytes.TrimSpace(b)) != 0 {
			visit(b, false)
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		b = b[:0]
		over = false
	}
}

type Record struct {
	SlotMS   int64    `json:"slot_ms,omitempty"`
	DT       *float64 `json:"dt_s,omitempty"`
	Drift    *float64 `json:"drift_hz,omitempty"`
	Track    uint64   `json:"track,omitempty"`
	SNR      *float64 `json:"snr_db,omitempty"`
	WPM      *float64 `json:"wpm,omitempty"`
	Type     string   `json:"type"`
	Callsign string   `json:"callsign,omitempty"`
	Offset   *int64   `json:"offset_hz,omitempty"`
	Message  *string  `json:"message,omitempty"`
	DB       *float64 `json:"db,omitempty"`
	Seq      *uint64  `json:"seq,omitempty"`
	Bytes    *uint64  `json:"bytes,omitempty"`
	First    *uint8   `json:"first,omitempty"`
}

type Event struct {
	Instance           uint64 `json:"receiver_instance,omitempty"`
	ReceiverGeneration uint64 `json:"receiver_generation,omitempty"`
	Channel            string `json:"channel_id,omitempty"`
	Record
	DecoderID  string    `json:"decoder_id"`
	Mode       string    `json:"mode"`
	Generation uint64    `json:"generation"`
	SessionID  uint64    `json:"session_id"`
	RF         int64     `json:"rf_hz,omitempty"`
	Timestamp  time.Time `json:"timestamp"`
	owner      *Worker
}

func parse(b []byte) (Record, error) {
	var v Record
	if !utf8.Valid(b) {
		return v, fmt.Errorf("invalid UTF-8")
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return v, err
	}
	switch v.Type {
	case "decode":
		if v.Offset != nil && v.Message != nil && strings.TrimSpace(*v.Message) != "" && v.Callsign == "" {
			return v, nil
		}
	case "spot":
		if strings.TrimSpace(v.Callsign) != "" && v.Offset != nil {
			return v, nil
		}
	case "status":
		if v.Message != nil {
			return v, nil
		}
	case "noise":
		if v.DB != nil {
			return v, nil
		}
	}
	return v, fmt.Errorf("invalid event type or missing fields")
}

type session struct {
	w   *Worker
	src router.Source
	id  uint64
	pid int
}

func (s session) decode(b []byte) (Event, error) {
	v, err := parse(b)
	if err != nil {
		return Event{}, err
	}
	w := s.w
	e := Event{Instance: w.manager.Instance, ReceiverGeneration: w.manager.ReceiverGeneration, Channel: w.cfg.Channel, Record: v, DecoderID: w.cfg.ID, Mode: w.cfg.Mode, Generation: s.src.Generation, SessionID: s.id, Timestamp: time.Now().UTC(), owner: w}
	if v.Type == "spot" || v.Type == "decode" {
		if w.cfg.Mode == "CW" {
			e.RF, err = router.IQHz(w.frequency, *v.Offset)
		} else {
			e.RF, err = router.AudioHz(w.frequency, *v.Offset, w.sideband)
		}
	}
	return e, err
}

func (s session) read(input io.Reader, stderr bool) {
	var next time.Time
	report := func(msg string) {
		if time.Now().Before(next) {
			return
		}
		next = time.Now().Add(100 * time.Millisecond)
		s.w.manager.log.Printf("decoder=%q pid=%d generation=%d session_id=%d %s", s.w.cfg.ID, s.pid, s.src.Generation, s.id, msg)
	}
	err := lines(input, func(b []byte, over bool) {
		if stderr {
			line := strings.ToValidUTF8(string(b[:min(len(b), 512)]), "�")
			if len(line) > 512 {
				line = line[:512]
				for !utf8.ValidString(line) {
					line = line[:len(line)-1]
				}
			}
			s.w.mu.Lock()
			if s.w.id == s.id {
				s.w.lastError = line
			}
			s.w.mu.Unlock()
			if over {
				report("oversized stderr line")
			} else {
				report(fmt.Sprintf("stderr=%q", b))
			}
			return
		}
		if over {
			s.w.oversized.Add(1)
			report("oversized stdout record")
			return
		}
		e, err := s.decode(b)
		if err != nil {
			s.w.malformed.Add(1)
			report("invalid stdout: " + err.Error())
			return
		}
		s.w.manager.publish(e)
	})
	if err != nil {
		report(err.Error())
	}
}
