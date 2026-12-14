package sinks

import (
	"context"
	"fmt"
	"io"
	"net"
	"regexp"
	"skimmaster/internal/worker"
	"time"
)

var validCall = regexp.MustCompile("^[A-Za-z0-9/]{1,32}$").MatchString

func dx(station string, e worker.Event) string {
	info := e.Mode
	if e.SNR != nil {
		info += fmt.Sprintf(" %.0f dB", *e.SNR)
	}
	if e.WPM != nil {
		info += fmt.Sprintf(" %.0f WPM", *e.WPM)
	}
	return fmt.Sprintf("DX de %s-#: %.1f %s %s %sZ\r\n", station, float64(e.RF)/1000, e.Callsign, info, e.Timestamp.UTC().Format("1504"))
}
func (m *Manager) cluster(ctx context.Context) {
	ctx, cancel := context.WithCancel(ctx)
	ln := m.listener
	incoming := make(chan net.Conn)
	gone := make(chan net.Conn, 32)
	peers := map[net.Conn]chan string{}
	m.clients.Go(func() {
		defer close(incoming)
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			select {
			case incoming <- c:
			case <-ctx.Done():
				c.Close()
				return
			}
		}
	})
	defer func() {
		cancel()
		ln.Close()
		for c := range peers {
			c.Close()
		}
		m.clients.Wait()
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case c, ok := <-incoming:
			if !ok {
				m.telnet.failed.Store(true)
				return
			}
			if len(peers) >= 32 {
				c.Close()
				continue
			}
			ch := make(chan string, 32)
			peers[c] = ch
			// Reclaim idle disconnected clients without waiting for the next spot.
			disconnected := make(chan struct{})
			m.clients.Go(func() { io.Copy(io.Discard, c); close(disconnected) })
			m.clients.Go(func() {
				defer c.Close()
				defer func() {
					select {
					case gone <- c:
					case <-ctx.Done():
					}
				}()
				for {
					select {
					case <-ctx.Done():
						return
					case <-disconnected:
						return
					case line := <-ch:
						c.SetWriteDeadline(time.Now().Add(250 * time.Millisecond))
						if _, err := io.WriteString(c, line); err != nil {
							m.telnet.drops.Add(1)
							return
						}
					}
				}
			})
		case c := <-gone:
			delete(peers, c)
		case e := <-m.telnet.ch:
			if e.Callsign == "UNKNOWN" || !validCall(e.Callsign) {
				m.telnet.drops.Add(1)
				continue
			}
			line := dx(m.cfg.Station, e)
			for _, ch := range peers {
				select {
				case ch <- line:
				default:
					select {
					case <-ch:
						m.telnet.drops.Add(1)
					default:
					}
					ch <- line
				}
			}
		}
	}
}
