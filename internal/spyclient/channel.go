package spyclient

import (
	"context"
	p "easyspyserv/pkg/spyproto"
	"fmt"
	"net"
	"skimmaster/internal/coverage"
	"skimmaster/internal/router"
	"sync/atomic"
	"time"
)

type Channel struct {
	coverage.Input
	Center, RateHz uint32
}

func NewChannel(cfg Config, ch Channel, sequence *atomic.Uint64) (*Client, error) {
	cfg.Receiver = nil
	cfg.Profiles = nil
	cfg.Schedule = nil
	cfg.Decoders = nil
	cfg.Streams = []string{ch.Type}
	c, e := NewWithSequence(cfg, sequence)
	if e == nil {
		c.channel = &ch
	}
	return c, e
}
func (c *Client) Connections() uint64 { return c.connections.Load() }
func Probe(ctx context.Context, cfg Config) (uint32, uint32, error) {
	d := net.Dialer{Timeout: cfg.ConnectTimeout.Duration}
	conn, e := d.DialContext(ctx, "tcp", cfg.Address)
	if e != nil {
		return 0, 0, e
	}
	defer conn.Close()
	cancel := context.AfterFunc(ctx, func() { conn.Close() })
	defer cancel()
	conn.SetDeadline(time.Now().Add(cfg.ConnectTimeout.Duration))
	if e = (p.Command{ID: p.Hello, Body: []uint32{p.Version}}).Write(conn); e != nil {
		return 0, 0, e
	}
	c := Client{}
	r := p.Reader{Input: conn}
	var dev p.Device
	var sync p.ClientSync
	if e = c.status(&r, p.DeviceInfo, &dev); e == nil {
		e = c.status(&r, p.Sync, &sync)
	}
	return sync.Center, min(dev.Rate, dev.Bandwidth), e
}
func (c *Client) configure(send func(uint32, ...uint32) error, r *p.Reader, dev p.Device, sync p.ClientSync) error {
	ch := c.channel
	if ch.Center != sync.Center || ch.RateHz != dev.Rate || ch.Type != "FFT" && ch.Match(sync.Center, min(dev.Rate, dev.Bandwidth)) != "in range" {
		return fmt.Errorf("receiver coverage changed")
	}
	set := func(k, v uint32) error {
		if e := send(p.Set, k, v); e != nil {
			return e
		}
		if k == p.IQRate || k == p.IQCenter {
			if e := c.status(r, p.Sync, &sync); e != nil {
				return e
			}
			if sync.Center != ch.Center || k == p.IQCenter && sync.IQCenter != v {
				return fmt.Errorf("digital tuning rejected")
			}
		}
		if e := send(p.Get, k); e != nil {
			return e
		}
		var reply [2]uint32
		if e := c.status(r, p.Setting, &reply); e != nil {
			return e
		}
		if reply != [2]uint32{k, v} {
			return fmt.Errorf("setting %d rejected", k)
		}
		return nil
	}
	var settings [][2]uint32
	switch ch.Type {
	case "IQ":
		if sync.Control != 0 && ch.Frequency != ch.Center {
			return fmt.Errorf("shared mode required for DDC")
		}
		settings = [][2]uint32{{p.IQFormat, p.I16}, {p.IQRate, ch.Rate}}
		if sync.Control == 0 {
			settings = append(settings, [2]uint32{p.IQCenter, ch.Frequency})
		}
	case "AF":
		side := uint32(p.USB)
		if ch.Side == "LSB" {
			side = p.LSB
		}
		settings = [][2]uint32{{p.AFFormat, p.I16}, {p.AFRate, ch.Rate}, {p.AFSideband, side}, {p.AFOffset, router.CarrierOffset(ch.Frequency, sync.Center)}, {p.AFBandwidth, ch.Width}}
	}
	for _, kv := range settings {
		if e := set(kv[0], kv[1]); e != nil {
			return e
		}
	}
	if e := send(p.Set, p.StreamMask, c.mask); e != nil {
		return e
	}
	return send(p.Set, p.Enable, 1)
}
