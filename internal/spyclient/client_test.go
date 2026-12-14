package spyclient

import (
	"bytes"
	"context"
	p "easyspyserv/pkg/spyproto"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"skimmaster/internal/config"
	"testing"
	"time"
)

func launch(t *testing.T, c *Client) func() {
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		if e := c.Run(ctx); e != nil {
			t.Error(e)
		}
	}()
	stop := func() {
		cancel()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("shutdown timed out")
		}
		if c.State() != Stopped {
			t.Fatal(c.State())
		}
	}
	t.Cleanup(stop)
	return stop
}
func receive(t *testing.T, ch <-chan *Frame, gen uint64) *Frame {
	t.Helper()
	timer := time.NewTimer(4 * time.Second)
	defer timer.Stop()
	for {
		select {
		case f := <-ch:
			if f == nil {
				t.Fatal("unexpected close")
			}
			if f.Generation < gen {
				f.Release()
				continue
			}
			if f.Generation != gen || len(f.Payload) == 0 {
				t.Fatal(f.Header, f.Generation)
			}
			return f
		case <-timer.C:
			t.Fatalf("no frame for generation %d", gen)
		}
	}
}
func TestStreamsReconnect(t *testing.T) {
	s := newFakeServer(t)
	for _, side := range []string{"USB", "LSB"} {
		cfg := config.Default()
		cfg.Address = s.addr
		cfg.Frequency += 1000
		cfg.Sideband = side
		cfg.IQQueue = 1
		cfg.InitialDelay.Duration = time.Millisecond
		c, e := New(cfg)
		if e != nil {
			t.Fatal(e)
		}
		stop := launch(t, c)
		for gen := uint64(1); gen <= 2; gen++ {
			var held []*Frame
			for range cap(c.iq.free) {
				held = append(held, receive(t, c.IQ(), gen))
			}
			saved := bytes.Clone(held[0].Payload)
			before := c.Stats().IQ.Drops
			for i := 0; i < 3 || c.Stats().IQ.Drops == before; i++ {
				if i > 50 {
					t.Fatal("IQ did not drop")
				}
				for id, ch := range map[uint32]<-chan *Frame{p.AF: c.AF(), p.FFT: c.FFT()} {
					f := receive(t, ch, gen)
					if f.Stream != id {
						t.Fatal(f.Header)
					}
					f.Release()
				}
			}
			if c.State() != Streaming || held[0].Stream != p.IQ || !bytes.Equal(saved, held[0].Payload) {
				t.Fatal("held frame changed")
			}
			for _, f := range held {
				f.Release()
			}
			if gen == 1 {
				s.disconnect()
			}
		}
		stop()
		for _, ch := range []<-chan *Frame{c.IQ(), c.AF(), c.FFT()} {
			if _, ok := <-ch; ok {
				t.Fatal("open channel")
			}
		}
	}
}
func TestRetry(t *testing.T) {
	c, _ := New(config.Default())
	c.jitter = func() float64 { return .5 }
	base := 250 * time.Millisecond
	for _, want := range []time.Duration{250, 500, 1000, 2000, 4000, 8000, 16000, 30000, 30000} {
		d, n := c.retry(base, 9*time.Second)
		if d != want*time.Millisecond {
			t.Fatal(d)
		}
		base = n
	}
	c.jitter = func() float64 { return 0 }
	if d, _ := c.retry(base, 10*time.Second); d != 200*time.Millisecond {
		t.Fatal(d)
	}
}
func TestCancel(t *testing.T) {
	for _, state := range []State{Connecting, Handshaking, Backoff} {
		c, _ := New(config.Default())
		ready := make(chan struct{})
		c.dial = func(ctx context.Context, _, _ string) (net.Conn, error) {
			switch state {
			case Connecting:
				close(ready)
				<-ctx.Done()
			case Handshaking:
				a, b := net.Pipe()
				go func() { defer b.Close(); io.ReadFull(b, make([]byte, 12)); close(ready); io.Copy(io.Discard, b) }()
				return a, nil
			}
			return nil, errors.New("offline")
		}
		c.wait = func(ctx context.Context, d time.Duration) { close(ready); wait(ctx, time.Hour) }
		stop := launch(t, c)
		select {
		case <-ready:
		case <-time.After(time.Second):
			t.Fatal("state timeout")
		}
		if c.State() != state {
			t.Fatal(c.State())
		}
		stop()
	}
}
func packet(h p.Header, b ...byte) []byte {
	var buf bytes.Buffer
	if err := binary.Write(&buf, binary.LittleEndian, h); err != nil {
		panic(err)
	}
	return append(buf.Bytes(), b...)
}
func TestFragments(t *testing.T) {
	good := p.Header{Version: p.Version, Stream: p.IQ, Kind: p.IQ16, Length: 4}
	large, bad, wrong := good, good, good
	large.Length = p.MaxPayload + 1
	bad.Version = 1
	wrong.Kind = p.AF16
	for i, data := range [][]byte{packet(good, 1, 2, 3, 4), packet(large), packet(bad), packet(good, 1), packet(good)[:10], packet(wrong)} {
		a, b := net.Pipe()
		a.SetDeadline(time.Now().Add(time.Second))
		go func() {
			defer b.Close()
			for j := range data {
				if _, e := b.Write(data[j : j+1]); e != nil {
					return
				}
			}
		}()
		c, _ := New(config.Default())
		err := c.dispatch(&p.Reader{Input: a})
		a.Close()
		if (err == nil) != (i == 0) {
			t.Fatal(i, err)
		}
		if i == 0 {
			f := <-c.IQ()
			if !bytes.Equal(f.Payload, []byte{1, 2, 3, 4}) {
				t.Fatal(f.Payload)
			}
			f.Release()
		}
	}
}
func TestBoundedQueue(t *testing.T) {
	q := newQueue(2)
	var scratch []byte
	var src bytes.Reader
	r := &p.Reader{Input: &src}
	seen := map[*byte]bool{}
	data := []byte{1}
	for i := range 10000 {
		src.Reset(data)
		if e := q.read(r, p.Header{Sequence: uint32(i), Length: 1}, 1, &scratch); e != nil {
			t.Fatal(e)
		}
		if i%100 == 99 {
			for _, seq := range []int{i - 1, i} {
				f := <-q.out
				if int(f.Sequence) != seq {
					t.Fatal(f.Sequence)
				}
				seen[&f.Payload[0]] = true
				f.Release()
			}
		}
	}
	if len(seen) > 4 || q.stats().Drops != 9800 || len(q.free) != 4 {
		t.Fatal(len(seen), q.stats())
	}
}
func BenchmarkDispatch(b *testing.B) {
	c, _ := New(config.Default())
	data := packet(p.Header{Version: p.Version, Stream: p.IQ, Kind: p.IQ16, Length: 32768}, make([]byte, 32768)...)
	src := bytes.NewReader(data)
	r := &p.Reader{Input: src}
	b.ReportAllocs()
	b.SetBytes(32768)
	for i := -cap(c.iq.free); i < b.N; i++ {
		if i == 0 {
			b.ResetTimer()
		}
		src.Reset(data)
		if e := c.dispatch(r); e != nil {
			b.Fatal(e)
		}
		(<-c.IQ()).Release()
	}
}
