// Command skimadapter bridges morsedec-iqlive, jt9, wsprd and sstv to Skim Master.
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"flag"
	"image/png"
	"io"
	"log"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

var call = regexp.MustCompile("^[A-Z0-9/]*[0-9][A-Z]{1,4}(/[A-Z0-9]+)?$")

type record map[string]any
type output struct {
	mu      sync.Mutex
	encoder *json.Encoder
}

func (o *output) send(v record) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if err := o.encoder.Encode(v); err != nil {
		log.Fatal(err)
	}
}
func station(text string) string {
	fields := strings.Fields(strings.ToUpper(text))
	for i := len(fields) - 1; i >= 0; i-- {
		f := fields[i]
		if f == "DE" || f == "CQ" {
			for _, v := range fields[i+1:] {
				if call.MatchString(v) {
					return v
				}
			}
		}
	}
	return ""
}
func decode(mode, line string) record {
	var name string
	var hz, snr float64
	var message string
	var wpm *float64
	if mode == "CW" {
		var v struct {
			Frequency, Snr, Wpm *float64
			Text                string
		}
		if json.Unmarshal([]byte(line), &v) != nil || v.Frequency == nil {
			return nil
		}
		name = station(v.Text)
		hz = *v.Frequency
		wpm = v.Wpm
		if v.Snr != nil {
			snr = *v.Snr
		} else {
			snr = math.NaN()
		}
	} else {
		f := strings.Fields(line)
		if len(f) < 6 {
			return nil
		}
		if _, err := strconv.Atoi(f[0]); err != nil {
			return nil
		}
		var err error
		snr, err = strconv.ParseFloat(f[1], 64)
		if err != nil {
			return nil
		}
		hz, err = strconv.ParseFloat(f[3], 64)
		if err != nil {
			return nil
		}
		switch mode {
		case "FT8":
			if f[4] != "~" {
				return nil
			}
			message = strings.Join(f[5:], " ")
			if f[5] == "CQ" {
				name = station(strings.Join(f[5:], " "))
			} else if len(f) > 6 {
				name = strings.Trim(f[6], "<>")
			}
		case "WSPR":
			message = strings.Join(f[5:], " ")
			hz *= 1e6
			name = strings.Trim(f[5], "<>")
		default:
			return nil
		}
	}
	if !call.MatchString(name) || math.IsNaN(hz) || math.Abs(hz) > math.MaxInt32 {
		return nil
	}
	r := record{"type": "spot", "callsign": name, "offset_hz": int64(math.Round(hz))}
	if message != "" {
		r["message"] = message
	}
	if !math.IsNaN(snr) && !math.IsInf(snr, 0) {
		r["snr_db"] = snr
	}
	if wpm != nil {
		r["wpm"] = *wpm
	}
	return r
}

// libmorsedec emits revisable transcripts, including partial callsigns.
// Require a stable candidate across stream time, bounded by channel count.
type candidate struct {
	name        string
	since, last float64
	reported    bool
}

func (o *output) read(mode string, in io.Reader) {
	pending := map[uint64]candidate{}
	r := bufio.NewReaderSize(in, 65537)
	skip := false
	for {
		part, err := r.ReadSlice('\n')
		if err == bufio.ErrBufferFull {
			skip = true
			continue
		}
		if !skip {
			if v := decode(mode, string(part)); v != nil {
				if mode == "CW" {
					var source struct {
						Channel uint64
						Time    *float64
					}
					if json.Unmarshal(part, &source) == nil && source.Time != nil {
						t := *source.Time
						name := v["callsign"].(string)
						prev, exists := pending[source.Channel]
						if !exists && len(pending) >= 256 {
							clear(pending)
						}
						if !exists || prev.name != name || t < prev.last || t-prev.last > 10 {
							prev = candidate{name: name, since: t}
						}
						prev.last = t
						if !prev.reported && t-prev.since >= 2.5 {
							prev.reported = true
							o.send(v)
						}
						pending[source.Channel] = prev
					} else {
						o.send(v)
					}
				} else {
					o.send(v)
				}
			}
		}
		skip = false
		if err != nil {
			return
		}
	}
}

func (o *output) noise(data []byte) {
	samples := len(data) / 2
	if samples == 0 {
		return
	}
	sum := 0.0
	for len(data) >= 2 {
		x := float64(int16(binary.LittleEndian.Uint16(data))) / 32768
		sum += x * x
		data = data[2:]
	}
	o.send(record{"type": "noise", "db": 10 * math.Log10(max(1e-12, sum/float64(samples)))})
}

func (o *output) cw(bin string, rate int) error {
	cmd := exec.Command(bin, "-F", "s16", "-r", strconv.Itoa(rate), "-a", "-j")
	cmd.Stderr = os.Stderr
	input, e := cmd.StdinPipe()
	if e != nil {
		return e
	}
	reader, e := cmd.StdoutPipe()
	if e != nil {
		return e
	}
	if e = cmd.Start(); e != nil {
		return e
	}
	go func() {
		defer input.Close()
		buf := make([]byte, 16384)
		last := time.Time{}
		for {
			n, err := io.ReadFull(os.Stdin, buf)
			if n > 0 {
				if _, e := input.Write(buf[:n]); e != nil {
					return
				}
				if time.Since(last) >= time.Second {
					o.noise(buf[:n])
					last = time.Now()
				}
			}
			if err != nil {
				return
			}
		}
	}()
	o.read("CW", reader)
	return cmd.Wait()
}

func wave(data []byte) []byte {
	var buf bytes.Buffer
	buf.WriteString("RIFF")
	binary.Write(&buf, binary.LittleEndian, uint32(36+len(data)))
	buf.WriteString("WAVEfmt ")
	binary.Write(&buf, binary.LittleEndian, []uint32{16, 0x10001, 12000, 24000, 0x100002})
	buf.WriteString("data")
	binary.Write(&buf, binary.LittleEndian, uint32(len(data)))
	buf.Write(data)
	return buf.Bytes()
}

func (o *output) window(mode, bin, images string, t time.Time, data []byte) error {
	dir, err := os.MkdirTemp("", "skim-decode-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	wav := filepath.Join(dir, t.Format("060102_150405")+".wav")
	args := []string{"-8", wav}
	image := filepath.Join(images, t.Format("20060102T150405Z")+".png")
	switch mode {
	case "WSPR":
		wav = filepath.Join(dir, t.Format("060102_1504")+".wav")
		args = []string{"-f", "0", wav}
	case "SSTV":
		args = []string{"-d", wav, "-o", image}
	}
	if err = os.WriteFile(wav, wave(data), 0600); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	cmd.Stderr = os.Stderr
	stdout, e := cmd.StdoutPipe()
	if e != nil {
		return e
	}
	if e = cmd.Start(); e != nil {
		return e
	}
	o.read(mode, stdout)
	if e = cmd.Wait(); e != nil {
		return e
	}
	if mode == "SSTV" {
		f, e := os.Open(image)
		if e != nil {
			return e
		}
		defer f.Close()
		if _, e = png.DecodeConfig(f); e != nil {
			return e
		}
		o.send(record{"type": "status", "message": "Image saved: " + image})
		o.send(record{"type": "spot", "callsign": "UNKNOWN", "offset_hz": 1900})
	}
	return nil
}

func (o *output) audio(mode, bin, images string) error {
	interval := map[string]time.Duration{"FT8": 15 * time.Second, "WSPR": 120 * time.Second, "SSTV": 300 * time.Second}[mode]
	start := time.Now().UTC()
	if mode != "SSTV" {
		next := start.Truncate(interval).Add(interval)
		if _, e := io.CopyN(io.Discard, os.Stdin, int64(next.Sub(start)*12000/time.Second)*2); e != nil {
			return e
		}
		start = next
	}
	size := int(interval/time.Second) * 24000
	type job struct {
		t    time.Time
		data []byte
	}
	jobs := make(chan job, 1)
	var wg sync.WaitGroup
	wg.Go(func() {
		for j := range jobs {
			if e := o.window(mode, bin, images, j.t, j.data); e != nil {
				log.Printf("decoder: %v", e)
			}
		}
	})
	defer func() { close(jobs); wg.Wait() }()
	for {
		buf := make([]byte, size)
		for pos := 0; pos < size; pos += 24000 {
			if _, err := io.ReadFull(os.Stdin, buf[pos:pos+24000]); err != nil {
				return err
			}
			o.noise(buf[pos : pos+24000])
		}
		select {
		case jobs <- job{start, buf}:
		default:
			log.Print("decoder busy, dropping audio window")
		}
		start = start.Add(interval)
	}
}
func main() {
	mode := flag.String("mode", "CW", "CW, FT8, WSPR or SSTV")
	rate := flag.Int("iq-rate", 192000, "IQ pairs per second")
	images := flag.String("images", "images", "SSTV output directory")
	metadata := flag.Bool("metadata", false, "print decoder metadata")
	flag.BoolVar(metadata, "capabilities", false, "print decoder metadata")
	flag.Parse()
	if *metadata {
		json.NewEncoder(os.Stdout).Encode(map[string]any{"name": "skimadapter", "version": "1", "engine": "external tools", "format": "s16", "modes": []string{"CW", "FT8", "WSPR", "SSTV"}, "arguments": "bridge"})
		return
	}
	name := map[string]string{"CW": "morsedec-iqlive", "FT8": "jt9", "WSPR": "wsprd", "SSTV": "sstv"}[*mode]
	if name == "" || *rate <= 0 {
		log.Fatal("invalid mode or sample rate")
	}
	bin, err := exec.LookPath(name)
	if err != nil {
		log.Fatal(err)
	}
	bin, err = filepath.Abs(bin)
	if err != nil {
		log.Fatal(err)
	}
	o := output{encoder: json.NewEncoder(os.Stdout)}
	o.send(record{"type": "status", "message": name + " ready"})
	if *mode == "CW" {
		err = o.cw(bin, *rate)
	} else {
		path, e := filepath.Abs(*images)
		if e != nil {
			log.Fatal(e)
		}
		if *mode == "SSTV" {
			if e = os.MkdirAll(path, 0750); e != nil {
				log.Fatal(e)
			}
		}
		err = o.audio(*mode, bin, path)
	}
	if err != nil && err != io.EOF {
		log.Fatal(err)
	}
}
