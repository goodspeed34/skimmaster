package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"math"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"skimmaster/internal/channels"
	"skimmaster/internal/config"
	"skimmaster/internal/coverage"
	"skimmaster/internal/router"
	"skimmaster/internal/schedule"
	"skimmaster/internal/setup"
	"skimmaster/internal/sinks"
	"skimmaster/internal/spyclient"
	"skimmaster/internal/spyproc"
	"skimmaster/internal/webui"
	"skimmaster/internal/worker"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func freePort(t *testing.T) string {
	l, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	return l.Addr().String()
}
func buildReceiver(t *testing.T) string {
	bin := filepath.Join(t.TempDir(), "easyspyserv.exe")
	cmd := exec.Command("go", "build", "-o", bin, "./cmd/easyspyserv")
	cmd.Dir = "../../../easyspyserv"
	if b, e := cmd.CombinedOutput(); e != nil {
		t.Fatal(e, string(b))
	}
	return bin
}
func launch(t *testing.T, r config.Receiver) *spyproc.Instance {
	ctx, cancel := context.WithCancel(t.Context())
	var sup spyproc.Supervisor
	done := make(chan struct{})
	go func() { defer close(done); sup.Run(ctx, r) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("child shutdown timeout")
		}
	})
	for start := time.Now(); time.Since(start) < 10*time.Second; time.Sleep(30 * time.Millisecond) {
		if v := sup.Current.Load(); v != nil {
			return v
		}
	}
	t.Fatal("receiver not ready")
	return nil
}
func markers(t *testing.T, path string) {
	const n = 10000
	data := make([]byte, 44+n*4)
	copy(data, "RIFF")
	copy(data[8:], "WAVEfmt ")
	copy(data[36:], "data")
	for k, v := range map[int]uint32{4: n*4 + 36, 16: 16, 20: 0x20001, 24: 1000000, 28: 4000000, 32: 0x100004, 40: n * 4} {
		binary.LittleEndian.PutUint32(data[k:], v)
	}
	for j := range n {
		var x, y float64
		for _, f := range []int{-25100, -18700, -8300, -2300, -65500, -64300} {
			a := 2 * math.Pi * float64(f*j) / 1000000
			x += 4500 * math.Cos(a)
			y += 4500 * math.Sin(a)
		}
		binary.LittleEndian.PutUint16(data[44+j*4:], uint16(int16(x)))
		binary.LittleEndian.PutUint16(data[46+j*4:], uint16(int16(y)))
	}
	if e := os.WriteFile(path, data, 0600); e != nil {
		t.Fatal(e)
	}
}

type sampleSink struct {
	buf   []byte
	ready chan struct{}
}

func (s *sampleSink) Offer(_ router.Source, b []byte) {
	if len(s.buf) >= cap(s.buf) {
		return
	}
	s.buf = append(s.buf, b[:min(len(b), cap(s.buf)-len(s.buf))]...)
	if len(s.buf) == cap(s.buf) {
		close(s.ready)
	}
}
func power(data []byte, rate, hz int, iq bool) float64 {
	var x, y float64
	step := 2
	if iq {
		step = 4
	}
	for j := len(data) / 2; j < len(data); j += step {
		a := 2 * math.Pi * float64(hz*(j/step)) / float64(rate)
		i := float64(int16(binary.LittleEndian.Uint16(data[j:])))
		q := 0.
		if iq {
			q = float64(int16(binary.LittleEndian.Uint16(data[j+2:])))
		}
		x += i*math.Cos(a) + q*math.Sin(a)
		y += q*math.Cos(a) - i*math.Sin(a)
	}
	return math.Hypot(x, y)
}
func TestBandPlayback(t *testing.T) {
	c, e := config.Load("../../configs/15m-recording.example.json")
	if e != nil {
		t.Fatal(e)
	}
	r := c.Receiver
	r.Command = buildReceiver(t)
	r.Address = freePort(t)
	r.Control = freePort(t)
	r.File = os.Getenv("SKIM_TEST_RECORDING")
	real := r.File != ""
	if !real {
		r.File = filepath.Join(t.TempDir(), "markers.wav")
		markers(t, r.File)
		r.Frequency = 14100000
		r.Rate = 1000000
		for j, f := range []uint32{14035000, 14074000, 14080000, 14095600} {
			c.Decoders[j].Input.Frequency = f
		}
		c.Decoders = append(c.Decoders, config.Decoder{ID: "ft8b", Enabled: true, Input: &coverage.Input{Type: "AF", Frequency: 14090000, Side: "USB", Rate: 12000, Width: 3000}})
	}
	c.Frequency = r.Frequency
	c.Address = r.Address
	c.Streams = []string{"IQ", "AF"}
	inst := launch(t, *r)
	v, e := inst.Client.Request(t.Context(), 0, 0)
	if e != nil || v.Retunable {
		t.Fatal(e, v)
	}
	p, _, e := channels.Plan(c, v.Center, v.Rate, 16, new(atomic.Uint64))
	if e != nil {
		t.Fatal(e)
	}
	expected := 5
	if real {
		expected = 3
	}
	if len(p.List) != expected {
		t.Fatal(len(p.List))
	}
	routes := router.Router{}
	for _, ch := range p.List {
		size := 4800
		if ch.Input.Type == "IQ" {
			size = 64000
		}
		routes[ch.ID] = []router.Sink{&sampleSink{make([]byte, 0, size), make(chan struct{})}}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	done := make(chan struct{})
	go func() { defer close(done); p.Run(ctx, routes) }()
	defer func() { cancel(); <-done }()
	for j, ch := range p.List {
		s := routes[ch.ID][0].(*sampleSink)
		select {
		case <-s.ready:
		case <-ctx.Done():
			t.Fatal(ch.ID, "timeout")
		}
		if real {
			t.Log(ch.Input, len(s.buf), "bytes")
			continue
		}
		for _, hz := range [][]int{{-500, 700}, {900}, {1300}, {2100}, {1700}}[j] {
			peak := power(s.buf, int(ch.Input.Rate), hz, j == 0)
			off := power(s.buf, int(ch.Input.Rate), hz+100, j == 0)
			if peak < 100 || peak < off*4 {
				t.Errorf("%d Hz peak %f adjacent %f", hz, peak, off)
			}
		}
	}
}
func TestLiveReceiver(t *testing.T) {
	r := config.DefaultReceiver()
	r.Command = buildReceiver(t)
	r.Address = freePort(t)
	r.Control = freePort(t)
	inst := launch(t, r)
	v, e := inst.Client.Request(t.Context(), 7100000, 1)
	if e != nil || v.Generation != 2 {
		t.Fatal(e, v)
	}
	if _, e = inst.Client.Request(t.Context(), 14100000, 1); e == nil {
		t.Fatal("accepted stale generation")
	}
}
func TestStationDirectory(t *testing.T) {
	dir := t.TempDir()
	cfg, e := config.Load("../../configs/15m-recording.example.json")
	if e != nil {
		t.Fatal(e)
	}
	r := cfg.Receiver
	r.Address = freePort(t)
	r.Control = freePort(t)
	r.Command = buildReceiver(t)
	r.File = os.Getenv("SKIM_TEST_RECORDING")
	if r.File == "" {
		r.Device = "tone"
		hz := uint32(7100000)
		cfg.Profiles = []config.Profile{{Name: "40m", Frequency: &hz}}
		cfg.Schedule = []schedule.Rule{{Profile: "40m", Start: "00:00", End: "12:00"}, {Profile: "40m", Start: "12:00", End: "00:00"}}
		cfg.Decoders[3].Input.Frequency = 7074000
	}
	cfg.WebAddr = freePort(t)
	if b, e := exec.Command("go", "build", "-o", filepath.Join(dir, "decoder.exe"), "../../testdata/mockdecoder").CombinedOutput(); e != nil {
		t.Fatal(e, string(b))
	}
	for i := range cfg.Decoders {
		cfg.Decoders[i].Command = "decoder.exe"
		cfg.Decoders[i].Args = []string{"-chunk=1024"}
	}
	if e = setup.Save(dir, cfg); e != nil {
		t.Fatal(e)
	}
	cfg, e = config.Load(filepath.Join(dir, "config.json"))
	if e != nil {
		t.Fatal(e)
	}
	setup.Resolve(dir, &cfg)
	plan, e := cfg.Plan("base")
	if e != nil {
		t.Fatal(e)
	}
	ui, e := webui.New(cfg)
	if e != nil {
		t.Fatal(e)
	}
	sink, e := sinks.New(cfg.Sinks)
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 16*time.Second)
	defer cancel()
	reader, writer := io.Pipe()
	defer reader.Close()
	done := make(chan error, 1)
	go func() {
		done <- ui.Listen(ctx, func(parent context.Context) error {
			return scheduled(parent, cfg, plan, ui, sink, new(atomic.Pointer[spyclient.Client]), writer)
		})
		writer.Close()
	}()
	defer func() {
		cancel()
		select {
		case e := <-done:
			if e != nil {
				t.Error(e)
			}
		case <-time.After(5 * time.Second):
			t.Error("station shutdown timeout")
		}
	}()
	defer func() { go io.Copy(io.Discard, reader) }()
	dec := json.NewDecoder(reader)
	seen := map[string]bool{}
	for len(seen) < 3 {
		var v worker.Event
		if e := dec.Decode(&v); e != nil {
			t.Fatal(e)
		}
		if v.Type != "spot" {
			continue
		}
		if v.Channel == "" || v.ReceiverGeneration != 1 || v.RF != map[string]int64{"CW": 21035700, "FT8": 21074700, "FT4": 21080700}[v.Mode] {
			t.Fatal(v)
		}
		seen[v.Mode] = true
	}
	get := func(path string) string {
		req, _ := http.NewRequestWithContext(ctx, "GET", "http://"+cfg.WebAddr+path, nil)
		resp, e := http.DefaultClient.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != 200 {
			t.Fatal(resp.Status)
		}
		return string(b)
	}
	for !strings.Contains(get("/channels"), "15m-ft8") {
		time.Sleep(100 * time.Millisecond)
	}
	var before, after map[string]string
	if e = json.Unmarshal([]byte(get("/diag")), &before); e != nil {
		t.Fatal(e)
	}
	t.Log(before["receiver"])
	if r.Device == "tone" {
		if e = controlRequest(cfg, true); e != nil {
			t.Fatal(e)
		}
		for {
			var v worker.Event
			if e = dec.Decode(&v); e != nil {
				t.Fatal(e)
			}
			if v.Type == "spot" && v.ReceiverGeneration == 2 {
				if v.RF != 7074700 {
					t.Fatal(v)
				}
				break
			}
		}
		if e = json.Unmarshal([]byte(get("/diag")), &after); e != nil || strings.Split(before["receiver"], "·")[0] != strings.Split(after["receiver"], "·")[0] {
			t.Fatal("receiver restarted", e)
		}
	}
}
