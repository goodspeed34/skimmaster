package sinks

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"skimmaster/internal/worker"
	"strings"
	"time"
)

func field(key, value string) string { return fmt.Sprintf("<%s:%d>%s", key, len(value), value) }

// ADIF returns one record, or nil for a non-exportable callsign.
func ADIF(e worker.Event) []byte {
	if !validCall(e.Callsign) {
		return nil
	}
	t := e.Timestamp.UTC()
	return []byte(field("CALL", strings.ToUpper(e.Callsign)) + field("MODE", e.Mode) + field("FREQ", fmt.Sprintf("%.6f", float64(e.RF)/1e6)) + field("QSO_DATE", t.Format("20060102")) + field("TIME_ON", t.Format("150405")) + "<EOR>\n")
}

type rotation struct {
	base, format, day string
	limit, size       int64
	file              *os.File
}

func (r *rotation) close() {
	if r.file != nil {
		r.file.Close()
		r.file = nil
	}
}
func (r *rotation) append(e worker.Event) error {
	data, err := json.Marshal(e)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if r.format == "adif" {
		if !validCall(e.Callsign) {
			return fmt.Errorf("invalid callsign")
		}
		data = ADIF(e)
	}
	day := e.Timestamp.UTC().Format("20060102")
	path := r.base + "-" + day + "." + r.format
	if day != r.day {
		r.close()
		r.day = day
	}
	open := func() error {
		if err := os.MkdirAll(filepath.Dir(path), 0750); err != nil {
			return err
		}
		f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		info, err := f.Stat()
		if err != nil {
			f.Close()
			return err
		}
		r.size = info.Size()
		r.file = f
		return nil
	}
	if r.file == nil {
		if err := open(); err != nil {
			return err
		}
	}
	if r.size > 0 && r.size+int64(len(data)) > r.limit {
		r.close()
		if err := os.Rename(path, fmt.Sprintf("%s-%d.%s", strings.TrimSuffix(path, "."+r.format), time.Now().UnixNano(), r.format)); err != nil {
			return err
		}
		if err := open(); err != nil {
			return err
		}
	}
	n, err := r.file.Write(data)
	r.size += int64(n)
	if err != nil {
		r.close()
	}
	return err
}
func (m *Manager) logFile(ctx context.Context) {
	r := rotation{base: m.cfg.File, format: m.cfg.Format, limit: m.cfg.MaxBytes}
	defer r.close()
	write := func(e worker.Event) {
		if err := r.append(e); err != nil {
			m.file.drops.Add(1)
			if !m.file.failed.Swap(true) {
				log.Printf("spot file: %v", err)
			}
		} else {
			m.file.failed.Store(false)
		}
	}
	for {
		select {
		case e := <-m.file.ch:
			write(e)
		case <-ctx.Done():
			for n := len(m.file.ch); n > 0; n-- {
				select {
				case e := <-m.file.ch:
					write(e)
				default:
					return
				}
			}
			return
		}
	}
}
