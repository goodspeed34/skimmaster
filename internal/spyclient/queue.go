package spyclient

import (
	p "easyspyserv/pkg/spyproto"
	"sync/atomic"
)

type Frame struct {
	p.Header
	Payload    []byte
	Generation uint64
	Ordinal    uint64 // Local stream order, including frames discarded under pressure.
	pool       chan *Frame
}

// Release returns the frame and its payload. Neither may be used afterwards.
func (f *Frame) Release() { f.pool <- f }

type Counters struct{ Frames, Bytes, Drops uint64 }
type Stats struct{ IQ, AF, FFT Counters }
type queue struct {
	out, free            chan *Frame
	frames, bytes, drops atomic.Uint64
}

func newQueue(n int) *queue {
	q := &queue{out: make(chan *Frame, n), free: make(chan *Frame, n+2)}
	for i := 0; i < cap(q.free); i++ {
		q.free <- &Frame{pool: q.free}
	}
	return q
}
func (q *queue) stats() Counters { return Counters{q.frames.Load(), q.bytes.Load(), q.drops.Load()} }
func (q *queue) evict() bool {
	select {
	case f := <-q.out:
		f.Release()
		q.drops.Add(1)
		return true
	default:
		return false
	}
}

// Only the connection reader produces frames. An eviction guarantees space.
func (q *queue) read(r *p.Reader, h p.Header, gen uint64, discard *[]byte) error {
	var f *Frame
	select {
	case f = <-q.free:
	default:
		q.evict()
		select {
		case f = <-q.free:
		default:
		}
	}
	dst := discard
	if f != nil {
		dst = &f.Payload
	}
	var err error
	*dst, err = r.ReadPayload(h, *dst)
	if err != nil {
		if f != nil {
			f.Release()
		}
		return err
	}
	ordinal := q.frames.Add(1)
	q.bytes.Add(uint64(h.Length))
	if f == nil {
		q.drops.Add(1)
		return nil
	}
	f.Header = h
	f.Generation = gen
	f.Ordinal = ordinal
	select {
	case q.out <- f:
	default:
		q.evict()
		q.out <- f
	}
	return nil
}

// OutstandingFrames includes queued and consumer-held frames. After shutdown
// and consumer drain it must be zero.
func (c *Client) OutstandingFrames() int {
	n := 0
	for _, q := range []*queue{c.iq, c.af, c.fft} {
		n += cap(q.free) - len(q.free)
	}
	return n
}
