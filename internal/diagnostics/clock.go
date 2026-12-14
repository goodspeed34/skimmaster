package diagnostics

import (
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"sync/atomic"
	"time"
)

// Reference optionally compares UTC with an operator-selected SNTP server.
// No time adjustments are made. This is an estimate, not authenticated time.
type Reference struct{ status atomic.Pointer[string] }

func (r *Reference) Status() string {
	if p := r.status.Load(); p != nil {
		return *p
	}
	return ""
}
func (r *Reference) Run(ctx context.Context, addr string) {
	if addr == "" {
		return
	}
	for ctx.Err() == nil {
		delta, err := probe(ctx, addr)
		result := "reference unavailable"
		if err == nil {
			result = fmt.Sprintf("offset %+.0f ms", delta.Seconds()*1000)
			if delta.Abs() >= time.Second {
				result = "check clock · " + result
			}
		}
		r.status.Store(&result)
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Minute):
		}
	}
}

func stamp(t time.Time) uint64 {
	seconds := uint64(t.Unix() + 2208988800)
	return seconds<<32 | (uint64(t.Nanosecond())<<32)/1e9
}
func difference(x, y uint64) time.Duration {
	return time.Duration(float64(int64(x-y)) * 1e9 / (1 << 32))
}
func probe(ctx context.Context, address string) (time.Duration, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	conn, err := new(net.Dialer).DialContext(ctx, "udp", address)
	if err != nil {
		return 0, err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	var b [48]byte
	b[0] = 0x23
	sent := stamp(time.Now())
	binary.BigEndian.PutUint64(b[40:], sent)
	if _, err = conn.Write(b[:]); err != nil {
		return 0, err
	}
	n, err := conn.Read(b[:])
	end := stamp(time.Now())
	if err != nil {
		return 0, err
	}
	read := binary.BigEndian.Uint64
	if n < 48 || b[0]&7 != 4 || b[0]>>6 == 3 || b[1] == 0 || b[1] > 15 || read(b[24:]) != sent || read(b[32:]) == 0 || read(b[40:]) == 0 {
		return 0, fmt.Errorf("invalid time reply")
	}
	return difference(read(b[32:]), sent)/2 + difference(read(b[40:]), end)/2, nil
}
