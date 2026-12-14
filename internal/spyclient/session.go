package spyclient

import (
	p "easyspyserv/pkg/spyproto"
	"fmt"
	"net"
	"skimmaster/internal/router"
)

func (c *Client) status(r *p.Reader, kind uint32, v any) error {
	h, e := r.ReadHeader()
	if e != nil {
		return e
	}
	if h.Stream != p.Status || h.Kind != kind {
		return fmt.Errorf("expected status %d, got %+v", kind, h)
	}
	c.scratch, e = r.ReadPayload(h, c.scratch)
	if e != nil {
		return e
	}
	return p.DecodeStatus(c.scratch, v)
}
func (c *Client) handshake(conn net.Conn, r *p.Reader) error {
	send := func(id uint32, b ...uint32) error { return (p.Command{ID: id, Body: b}).Write(conn) }
	if e := send(p.Hello, p.Version); e != nil {
		return e
	}
	var dev p.Device
	var sync p.ClientSync
	if e := c.status(r, p.DeviceInfo, &dev); e != nil {
		return e
	}
	if e := c.status(r, p.Sync, &sync); e != nil {
		return e
	}
	hz := c.cfg.Frequency
	if c.channel != nil {
		hz = c.channel.Center
	}
	if dev.Rate == 0 || hz < dev.Low || hz > dev.High || sync.Control > 1 || sync.IQLow > sync.IQHigh || sync.FFTLow > sync.FFTHigh {
		return fmt.Errorf("invalid device or tuning limits for %d Hz: %+v %+v", hz, dev, sync)
	}
	if c.mask&p.IQ != 0 && dev.ForcedFormat != 0 && dev.ForcedFormat != p.I16 {
		return fmt.Errorf("unsupported forced IQ format %d", dev.ForcedFormat)
	}
	if c.channel != nil {
		return c.configure(send, r, dev, sync)
	}
	tune := func(key uint32) error {
		if e := send(p.Set, key, hz); e != nil {
			return e
		}
		if e := c.status(r, p.Sync, &sync); e != nil {
			return e
		}
		if key == p.IQCenter && sync.IQCenter != hz || key == p.FFTCenter && sync.FFTCenter != hz {
			return fmt.Errorf("tuning rejected: %+v", sync)
		}
		return nil
	}
	if sync.Control == 1 {
		if e := tune(p.IQCenter); e != nil {
			return e
		}
	} else {
		if c.mask&p.IQ != 0 {
			if hz < sync.IQLow || hz > sync.IQHigh {
				return fmt.Errorf("outside shared IQ range")
			}
			if e := tune(p.IQCenter); e != nil {
				return e
			}
		}
		if c.mask&p.FFT != 0 {
			if hz < sync.FFTLow || hz > sync.FFTHigh {
				return fmt.Errorf("outside shared FFT range")
			}
			if e := tune(p.FFTCenter); e != nil {
				return e
			}
		}
	}
	if c.mask&p.IQ != 0 {
		if e := send(p.Set, p.IQFormat, p.I16); e != nil {
			return e
		}
	}
	if c.mask&p.AF != 0 {
		side := uint32(p.USB)
		if c.cfg.Sideband == "LSB" {
			side = p.LSB
		}
		offset, err := router.AFOffset(hz, sync.Center, dev.Rate, side == p.LSB)
		if err != nil {
			return err
		}
		for _, kv := range [][2]uint32{{p.AFFormat, p.I16}, {p.AFRate, c.cfg.AFRate}, {p.AFSideband, side}, {p.AFOffset, uint32(offset)}} {
			if e := send(p.Set, kv[0], kv[1]); e != nil {
				return e
			}
		}
		if e := send(p.Get, p.AFSideband); e != nil {
			return e
		}
		var reply [2]uint32
		if e := c.status(r, p.Setting, &reply); e != nil {
			return e
		}
		if reply != [2]uint32{p.AFSideband, side} {
			return fmt.Errorf("sideband rejected: %v", reply)
		}
	}
	if e := send(p.Set, p.StreamMask, c.mask); e != nil {
		return e
	}
	return send(p.Set, p.Enable, 1)
}
func (c *Client) dispatch(r *p.Reader) error {
	h, e := r.ReadHeader()
	if e != nil {
		return e
	}
	if h.Stream == p.Status {
		c.scratch, e = r.ReadPayload(h, c.scratch)
		if e != nil {
			return e
		}
		switch h.Kind {
		case p.Sync:
			var v p.ClientSync
			if err := p.DecodeStatus(c.scratch, &v); err != nil {
				return err
			}
			if c.channel != nil && v.Center != c.channel.Center {
				return fmt.Errorf("capture changed")
			}
			return nil
		case p.Setting:
			return p.DecodeStatus(c.scratch, new([2]uint32))
		case p.Pong:
			return nil
		default:
			return fmt.Errorf("unexpected status %+v", h)
		}
	}
	var q *queue
	switch {
	case h.Stream == p.IQ && h.Kind == p.IQ16 && h.Length%4 == 0:
		q = c.iq
	case h.Stream == p.AF && h.Kind == p.AF16 && h.Length%2 == 0:
		q = c.af
	case h.Stream == p.FFT && h.Kind == p.FFT8:
		q = c.fft
	}
	if q == nil || h.Length == 0 || c.mask&h.Stream == 0 {
		return fmt.Errorf("unexpected data header %+v", h)
	}
	return q.read(r, h, c.generation, &c.discard)
}
