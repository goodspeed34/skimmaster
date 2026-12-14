package diagnostics

import (
	"encoding/binary"
	"net"
	"skimmaster/internal/spyclient"
	"skimmaster/internal/worker"
	"testing"
	"time"
)

func TestHealth(t *testing.T) {
	now := time.Now()
	var m Monitor
	m.Sample(now, spyclient.Stats{}, nil)
	h := m.Sample(now.Add(2*time.Second), spyclient.Stats{IQ: spyclient.Counters{Frames: 10}}, []worker.Stats{{WrittenBytes: 80, Dropped: 1, Received: 10, Malformed: 1}})
	if h.IQHz != 5 || h.DropPercent != 10 || h.BytesPerSecond != 40 || h.RejectedEvents != 1 {
		t.Fatal(h)
	}
}
func TestTimeReference(t *testing.T) {
	c, e := net.ListenPacket("udp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	go func() {
		var b [48]byte
		_, addr, e := c.ReadFrom(b[:])
		if e != nil {
			return
		}
		b[0] = 0x24
		b[1] = 2
		copy(b[24:], b[40:])
		binary.BigEndian.PutUint64(b[32:], stamp(time.Now().Add(3*time.Second)))
		copy(b[40:], b[32:40])
		c.WriteTo(b[:], addr)
	}()
	d, e := probe(t.Context(), c.LocalAddr().String())
	if e != nil || (d-3*time.Second).Abs() > 500*time.Millisecond {
		t.Fatal(d, e)
	}
}
