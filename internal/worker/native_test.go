//go:build realdecoders

package worker

import (
	"bytes"
	"context"
	"encoding/binary"
	"math"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func native(t *testing.T, mode string, pcm []byte, start string) (spots []Record) {
	t.Helper()
	name := strings.ToLower(mode)
	if mode == "CW96" {
		name = "cw"
	}
	if mode == "FT4" {
		name = "ft8"
	}
	path := nativeBinary(name)
	args := []string{"--start-utc", start, "--sample-rate", "12000"}
	if mode == "CW96" {
		args = []string{"--sample-rate", "96000", "--bandwidth", "80000"}
	} else if mode == "CW" {
		args = []string{"--sample-rate", "80000", "--bandwidth", "70000"}
	} else if name == "ft8" {
		args = append(args, "--mode", strings.ToLower(mode))
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Stdin = bytes.NewReader(pcm)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	raw, e := cmd.Output()
	if e != nil {
		t.Fatalf("%s %v %s", mode, e, stderr.String())
	}
	for _, line := range bytes.Split(bytes.TrimSpace(raw), []byte{10}) {
		r, e := parse(line)
		if e != nil || len(line) > MaxNDJSONLineBytes {
			t.Fatal(string(line), e)
		}
		if r.Type == "spot" {
			spots = append(spots, r)
			t.Log(mode, r.Callsign, *r.Offset)
		}
	}
	return
}
func samples(a []float64) []byte {
	rng := rand.New(rand.NewPCG(1, 2))
	b := make([]byte, 2*len(a))
	for i, x := range a {
		binary.LittleEndian.PutUint16(b[i*2:], uint16(int16(x*9000+rng.NormFloat64()*60)))
	}
	return b
}
func cw(a []float64, call string, hz float64) {
	code := map[rune]string{'C': "-.-.", 'Q': "--.-", 'K': "-.-", '1': ".----", 'A': ".-", 'B': "-...", 'W': ".--", '9': "----.", 'X': "-..-", 'Y': "-.--", 'Z': "--.."}
	pos := 8000
	unit := 4800
	for _, c := range strings.Repeat("CQ CQ "+call+" "+call+" ", 8) {
		if c == ' ' {
			pos += 4 * unit
			continue
		}
		for _, element := range code[c] {
			n := unit
			if element == '-' {
				n *= 3
			}
			for j := 0; j < n; j++ {
				if 2*pos >= len(a) {
					return
				}
				p := 2 * math.Pi * hz * float64(pos) / 80000
				gain := min(1., float64(min(j, n-j))/320)
				a[2*pos] += math.Cos(p) * gain
				a[2*pos+1] += math.Sin(p) * gain
				pos++
			}
			pos += unit
		}
		pos += 2 * unit
	}
}
func TestSignals(t *testing.T) {
	raw, e := os.ReadFile("../../testdata/signals/tones.txt")
	if e != nil {
		t.Fatal(e)
	}
	symbols := strings.Fields(string(raw))
	for _, mode := range []string{"FT8", "FT4", "WSPR", "CW"} {
		t.Run(mode, func(t *testing.T) {
			n, duration, start, index, tol := 180000, 1920, 6000, 0, 10
			want := map[string]int{"K1ABC": 1000, "W9XYZ": 1800}
			switch mode {
			case "FT4":
				n = 90000
				duration = 576
				index = 1
			case "WSPR":
				n = 1440000
				duration = 8192
				index = 4
				start = 12000
				tol = 3
				want = map[string]int{"K1ABC": 1500}
			case "CW":
				n = 2 * 80000 * 28
				tol = 50
				want = map[string]int{"K1ABC": -1200, "W9XYZ": 1800}
			}
			a := make([]float64, n)
			for _, call := range []string{"K1ABC", "W9XYZ"} {
				hz, ok := want[call]
				if !ok {
					continue
				}
				if mode == "CW" {
					cw(a, call, float64(hz))
					continue
				}
				phase := 0.
				pos := start
				for _, v := range symbols[index] {
					tone, _ := strconv.Atoi(string(v))
					offset := float64(tone)
					if mode == "WSPR" {
						offset -= 1.5
					}
					for j := 0; j < duration; j++ {
						a[pos] += math.Sin(phase)
						pos++
						phase += 2 * math.Pi * (float64(hz)/12000 + offset/float64(duration))
					}
				}
				index += 2
			}
			run := func(x []float64) []Record { return native(t, mode, samples(x), "2026-12-08T08:00:00Z") }
			for _, r := range run(a) {
				if mode != "CW" {
					expected := map[string]string{"K1ABC": "CQ K1ABC FN42", "W9XYZ": "CQ W9XYZ EN50"}[r.Callsign]
					if mode == "WSPR" {
						expected = "K1ABC FN42 37"
					}
					if r.Message == nil {
						t.Fatal("missing message")
					}
					if *r.Message != expected {
						t.Errorf("got %q want %q", *r.Message, expected)
					}
				}
				if hz, ok := want[r.Callsign]; ok && math.Abs(float64(hz)-float64(*r.Offset)) <= float64(tol) {
					delete(want, r.Callsign)
				}
			}
			if len(want) > 0 {
				t.Errorf("missing %v", want)
			}
			clear(a)
			if len(run(a)) != 0 {
				t.Fatal("noise false positive")
			}
		})
	}
}
func nativeBinary(name string) string {
	dir := os.Getenv("SKIM_DECODERS")
	if dir == "" {
		dir = filepath.Join("../../dist", runtime.GOOS+"-"+runtime.GOARCH, "decoders")
	}
	path := filepath.Join(dir, "skimmaster-"+name)
	if runtime.GOOS == "windows" {
		path += ".exe"
	}
	return path
}

func TestNativeEOF(t *testing.T) {
	for _, name := range []string{"cw", "ft8", "wspr"} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			args := []string{"--sample-rate", "12000"}
			n := 24000
			if name == "cw" {
				args = []string{"--sample-rate", "80000", "--bandwidth", "70000"}
				n = 32768
			}
			cmd := exec.CommandContext(ctx, nativeBinary(name), args...)
			pipe, e := cmd.StdinPipe()
			if e != nil {
				t.Fatal(e)
			}
			if e = cmd.Start(); e != nil {
				t.Fatal(e)
			}
			_, err := pipe.Write(make([]byte, n))
			start := time.Now()
			pipe.Close()
			e = cmd.Wait()
			if e != nil || err != nil {
				t.Fatal(e, err)
			}
			elapsed := time.Since(start)
			t.Log(elapsed)
			if elapsed >= 200*time.Millisecond {
				t.Fatal("slow EOF", elapsed)
			}
		})
	}
}
