package spyclient

import (
	"context"
	p "easyspyserv/pkg/spyproto"
	"fmt"
	"log"
	"math/rand/v2"
	"net"
	"skimmaster/internal/config"
	"sync/atomic"
	"time"
)

type Config = config.Config
type State int32

const (
	Disconnected State = iota
	Connecting
	Handshaking
	Streaming
	Backoff
	Stopped
)

func (s State) String() string {
	return [...]string{"disconnected", "connecting", "handshaking", "streaming", "backoff", "stopped"}[s]
}

type Connection struct {
	Generation uint64
	Done       <-chan struct{}
}

func (c *Client) Connection() *Connection { return c.active.Load() }

type Client struct {
	channel          *Channel
	connections      atomic.Uint64
	active           atomic.Pointer[Connection]
	cfg              Config
	mask             uint32
	iq, af, fft      *queue
	state            atomic.Int32
	started          atomic.Bool
	generation       uint64
	sequence         *atomic.Uint64
	scratch, discard []byte
	dial             func(context.Context, string, string) (net.Conn, error)
	jitter           func() float64
	wait             func(context.Context, time.Duration)
}

func New(cfg Config) (*Client, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	d := net.Dialer{Timeout: cfg.ConnectTimeout.Duration}
	c := &Client{cfg: cfg, iq: newQueue(cfg.IQQueue), af: newQueue(cfg.AFQueue), fft: newQueue(cfg.FFTQueue), dial: d.DialContext, jitter: rand.Float64, wait: wait}
	for _, s := range cfg.Streams {
		c.mask |= map[string]uint32{"IQ": p.IQ, "AF": p.AF, "FFT": p.FFT}[s]
	}
	return c, nil
}
func (c *Client) IQ() <-chan *Frame  { return c.iq.out }
func (c *Client) AF() <-chan *Frame  { return c.af.out }
func (c *Client) FFT() <-chan *Frame { return c.fft.out }
func (c *Client) Stats() Stats       { return Stats{c.iq.stats(), c.af.stats(), c.fft.stats()} }
func (c *Client) State() State       { return State(c.state.Load()) }
func (c *Client) transition(s State) {
	c.state.Store(int32(s))
	log.Printf("spyserver %s %s", c.cfg.Address, s)
}
func wait(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}
func (c *Client) retry(base, uptime time.Duration) (time.Duration, time.Duration) {
	if uptime >= 10*time.Second {
		base = c.cfg.InitialDelay.Duration
	}
	limit := c.cfg.MaxDelay.Duration
	delay := time.Duration(float64(base) * (0.8 + 0.4*c.jitter()))
	return min(limit, max(1, delay)), min(limit, 2*base)
}

// Run owns all three output channels and can be called once.
func (c *Client) Run(ctx context.Context) error {
	if !c.started.CompareAndSwap(false, true) {
		return fmt.Errorf("client already started")
	}
	defer func() { close(c.iq.out); close(c.af.out); close(c.fft.out); c.transition(Stopped) }()
	base := c.cfg.InitialDelay.Duration
	for ctx.Err() == nil {
		c.transition(Connecting)
		conn, err := c.dial(ctx, "tcp", c.cfg.Address)
		var uptime time.Duration
		if err == nil {
			uptime, err = c.session(ctx, conn)
			for _, q := range []*queue{c.iq, c.af, c.fft} {
				for q.evict() {
				}
			}
		}
		if ctx.Err() != nil {
			break
		}
		delay, next := c.retry(base, uptime)
		base = next
		c.transition(Backoff)
		log.Printf("spyserver: %v; retry in %s", err, delay)
		c.wait(ctx, delay)
	}
	return nil
}
func (c *Client) session(ctx context.Context, conn net.Conn) (time.Duration, error) {
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	c.transition(Handshaking)
	r := &p.Reader{Input: conn}
	if err := conn.SetDeadline(time.Now().Add(c.cfg.ConnectTimeout.Duration)); err != nil {
		return 0, err
	}
	if err := c.handshake(conn, r); err != nil {
		return 0, err
	}
	if c.sequence != nil {
		c.generation = c.sequence.Add(1)
	} else {
		c.generation++
	}
	disconnected := make(chan struct{})
	c.connections.Add(1)
	c.active.Store(&Connection{c.generation, disconnected})
	defer func() { close(disconnected); c.active.Store(nil) }()
	c.transition(Streaming)
	start := time.Now()
	for {
		if err := conn.SetReadDeadline(time.Now().Add(c.cfg.ReadTimeout.Duration)); err != nil {
			return 0, err
		}
		if err := c.dispatch(r); err != nil {
			return time.Since(start), err
		}
	}
}

// NewWithSequence keeps generation IDs unique across scheduled clients.
func NewWithSequence(cfg Config, seq *atomic.Uint64) (*Client, error) {
	c, err := New(cfg)
	if err == nil {
		c.sequence = seq
	}
	return c, err
}
