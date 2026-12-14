package worker

import (
	"bytes"
	"context"
	"io"
	"log"
	"skimmaster/internal/config"
	"skimmaster/internal/router"
	"strings"
	"testing"
	"time"
)

func fixture(out io.Writer) *Worker {
	cfg := config.Default()
	cfg.Decoders = []config.Decoder{{ID: "test", Mode: "CW", Enabled: true, QueueCapacity: 2, WriteTimeout: config.Duration{Duration: 100 * time.Millisecond}}}
	m := New(cfg, log.New(out, "", 0))
	m.initial = 10 * time.Millisecond
	m.grace = 100 * time.Millisecond
	return m.Workers[0]
}
func TestRecovery(t *testing.T) {
	w := fixture(io.Discard)
	w.src = router.Source{Generation: 1}
	w.id = 1
	s := session{w, w.src, 1, 123}
	r, writer := io.Pipe()
	go func() {
		defer writer.Close()
		io.WriteString(writer, `{"type":"spot","callsign":"K1ABC","offset_hz":-5,"rf_hz":999,"session_id":99}`+"\n")
		io.WriteString(writer, strings.Repeat("x", 3<<20)+"\n")
		io.WriteString(writer, `{"type":"status","message":"ok"}
{
{} {}
{"type":"noise","db":-95}`)
	}()
	s.read(r, false)
	st := w.Stats()
	if st.Valid != 3 || st.Malformed != 2 || st.Oversized != 1 {
		t.Fatal(st)
	}
	for _, kind := range []string{"spot", "status", "noise"} {
		e := <-w.manager.events
		if e.Type != kind || e.SessionID != 1 || kind == "spot" && e.RF != 7099995 {
			t.Fatal(e)
		}
	}
}
func TestLineLimits(t *testing.T) {
	for _, size := range []int{65535, 65536, 65537, 2 << 20} {
		for _, end := range []string{"\n", "\r\n", ""} {
			prefix := `{"type":"status","message":"ok"}`
			data := " \n" + prefix + strings.Repeat(" ", size-len(prefix)) + end
			calls := 0
			err := lines(strings.NewReader(data), func(b []byte, over bool) {
				calls++
				if over != (size > 65536) {
					t.Fatal(size, len(b), over)
				}
				if !over {
					if _, err := parse(b); err != nil {
						t.Fatal(err)
					}
				}
			})
			if err != nil || calls != 1 {
				t.Fatal(err, calls)
			}
		}
	}
	for _, bad := range []string{`{"type":"status","message":"ok"} extra`, `{"type":"status","message":null}`, `{"type":"spot","callsign":"x","offset_hz":1.1}`, `{"type":"spot","offset_hz":1}`, `{"type":"noise","db":1e999}`, `{"type":"noise"}`, `{"type":"bad"}`, "null", "[]", "{}{}"} {
		if _, err := parse([]byte(bad)); err == nil {
			t.Fatal(bad)
		}
	}
}
func TestQueueAndStaleEvents(t *testing.T) {
	w := fixture(io.Discard)
	src := router.Source{Generation: 1}
	data := []byte{0}
	for i := range 1000 {
		data[0] = byte(i)
		w.Offer(src, data)
	}
	data[0] = 0
	for _, want := range []byte{998 % 256, 999 % 256} {
		b := <-w.queue
		if b[0] != want {
			t.Fatal(b)
		}
		w.free <- b
	}
	if w.dropped.Load() != 998 {
		t.Fatal(w.Stats())
	}
	w.id = 1
	old := Event{owner: w, Generation: 1, SessionID: 1}
	for range 260 {
		w.manager.publish(old)
	}
	if w.eventDrops.Load() != 4 {
		t.Fatal(w.Stats())
	}
	w.id = 2
	w.manager.publish(old)
	w.Offer(src, data)
	w.Offer(router.Source{Generation: 2}, []byte{10})
	w.Offer(src, data)
	if len(w.queue) != 1 {
		t.Fatal("queue depth")
	}
	b := <-w.queue
	w.free <- b
	if b[0] != 10 || len(w.free) != cap(w.free) {
		t.Fatal("generation leak")
	}
	var output bytes.Buffer
	close(w.manager.events)
	if err := w.manager.WriteEvents(&output); err != nil || output.Len() != 0 || w.stale.Load() != 257 {
		t.Fatal(err, w.Stats())
	}
}
func TestMissingCommand(t *testing.T) {
	w := fixture(io.Discard)
	w.cfg.Command = t.TempDir() + "/missing"
	w.manager.initial = time.Hour
	cancel := start(t, w)
	until(t, func() bool { return w.Stats().State == "backoff" })
	cancel()
}
func start(t *testing.T, w *Worker) func() {
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); w.manager.Run(ctx) }()
	stop := func() {
		cancel()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Fatal("shutdown timed out")
		}
		if st := w.Stats(); st.Starts != st.Exits || st.PID != 0 || len(w.free) != cap(w.free) {
			t.Fatal(st, len(w.free))
		}
	}
	t.Cleanup(stop)
	w.Offer(router.Source{Generation: 1}, []byte{1})
	return stop
}
func until(t *testing.T, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal("condition timed out")
		}
		time.Sleep(5 * time.Millisecond)
	}
}
func BenchmarkOffer(b *testing.B) {
	w := fixture(io.Discard)
	data := make([]byte, 32768)
	src := router.Source{Generation: 1}
	for range 8 {
		w.Offer(src, data)
	}
	b.SetBytes(32768)
	for b.Loop() {
		w.Offer(src, data)
	}
}
