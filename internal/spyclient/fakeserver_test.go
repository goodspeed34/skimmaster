package spyclient

import (
	"easyspyserv/pkg/spyproto"
	"encoding/binary"
	"errors"
	"net"
	"sync"
	"testing"
	"time"
)

type fakeServer struct {
	addr   string
	mu     sync.Mutex
	active net.Conn
	closed bool
}

func newFakeServer(t *testing.T) *fakeServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &fakeServer{addr: ln.Addr().String()}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			s.mu.Lock()
			if s.closed {
				s.mu.Unlock()
				c.Close()
				return
			}
			s.active = c
			s.mu.Unlock()
			spyproto.ServeTone(c, 7100000)
			s.mu.Lock()
			s.active = nil
			s.mu.Unlock()
		}
	}()
	t.Cleanup(func() {
		ln.Close()
		s.mu.Lock()
		s.closed = true
		if s.active != nil {
			s.active.Close()
		}
		s.mu.Unlock()
		<-done
	})
	return s
}

// disconnect drops the current session while keeping the listener available.
func (s *fakeServer) disconnect() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active != nil {
		s.active.Close()
	}
}

func TestFakeServer(t *testing.T) {
	s := newFakeServer(t)
	for side := uint32(1); side <= 2; side++ {
		c, err := net.DialTimeout("tcp", s.addr, time.Second*3)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(5 * time.Second))
		send := func(id uint32, args ...uint32) {
			t.Helper()
			if err := (spyproto.Command{ID: id, Body: args}).Write(c); err != nil {
				t.Fatal(err)
			}
		}
		read := func() spyproto.Frame {
			t.Helper()
			f, err := spyproto.ReadFrame(c, 1<<20)
			if err != nil {
				t.Fatal(err)
			}
			return f
		}
		send(0, 2<<24|1700)
		if f := read(); f.Kind != 0 || f.Length != 48 {
			t.Fatal(f.Header)
		}
		if f := read(); f.Kind != 1 || f.Length != 36 {
			t.Fatal(f.Header)
		}
		send(2, 101, 7101000)
		if f := read(); f.Kind != 1 || binary.LittleEndian.Uint32(f.Payload[12:]) != 7101000 {
			t.Fatal(f.Header)
		}
		send(2, 0x45530003, side)
		send(1, 0x45530003)
		if f := read(); f.Kind != 3 || binary.LittleEndian.Uint32(f.Payload[4:]) != side {
			t.Fatal(f.Header)
		}
		send(2, 0, 7)
		send(2, 1, 1)
		want := map[uint32]uint32{1: 100, 2: 201, 4: 301}
		for len(want) > 0 {
			f := read()
			if kind, ok := want[f.Stream]; ok {
				if f.Kind != kind || f.Length == 0 {
					t.Fatal(f.Header)
				}
				delete(want, f.Stream)
			}
		}
		s.disconnect()
		for {
			_, err := spyproto.ReadFrame(c, 1<<20)
			if err != nil {
				var ne net.Error
				if errors.As(err, &ne) && ne.Timeout() {
					t.Fatal(err)
				}
				break
			}
		}
	}
}
