// Package livehandoff shares one TCP listening socket across worker generations.
// The manager holds a descriptor but never proxies or replays HTTP requests.
package livehandoff

import (
	"errors"
	"net"
	"net/http"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

type gate struct {
	net.Listener
	tcp                       *net.TCPListener
	cond                      *sync.Cond
	paused, accepting, closed bool
	idle                      map[net.Conn]struct{}
	probe                     string
}

var current atomic.Pointer[gate]

func Managed() bool { return os.Getenv("GAVIN_RELEASE_FD") == "3" }

func State() (bool, string) {
	g := current.Load()
	if g == nil {
		return false, ""
	}
	g.cond.L.Lock()
	defer g.cond.L.Unlock()
	return !g.paused && !g.closed, g.probe
}

func Pause() error    { return current.Load().set(true) }
func Activate() error { return current.Load().set(false) }

func (g *gate) set(paused bool) error {
	if g == nil {
		return errors.New("no public listener")
	}
	g.cond.L.Lock()
	defer g.cond.L.Unlock()
	if g.closed {
		return net.ErrClosed
	}
	if g.paused == paused {
		return nil
	}
	var deadline time.Time
	if paused {
		deadline = time.Now()
	}
	// Deadlines affect this process's Go poller only. Do not shutdown(2) the
	// inherited socket, even temporarily, because every generation shares it.
	if err := g.tcp.SetDeadline(deadline); err != nil {
		return err
	}
	g.paused = paused
	g.cond.Broadcast()
	if paused {
		for g.accepting {
			g.cond.Wait()
		}
		// Idle connections can be reused by a proxy. Never close a connection
		// reading its first request or serving a stream, upload or upgrade.
		for c := range g.idle {
			if idle, ok := c.(interface{ IdleClose() }); ok {
				idle.IdleClose()
			}
		}
	}
	return nil
}

func (g *gate) observe(c net.Conn, state http.ConnState) {
	g.cond.L.Lock()
	defer g.cond.L.Unlock()
	if state == http.StateIdle {
		g.idle[c] = struct{}{}
		if g.paused {
			if idle, ok := c.(interface{ IdleClose() }); ok {
				idle.IdleClose()
			}
		}
	} else {
		delete(g.idle, c)
	}
}

func (g *gate) Close() error {
	g.cond.L.Lock()
	g.closed = true
	g.cond.Broadcast()
	g.cond.L.Unlock()
	return g.Listener.Close()
}

func (g *gate) Accept() (net.Conn, error) {
	g.cond.L.Lock()
	defer g.cond.L.Unlock()
	for {
		for g.paused && !g.closed {
			g.cond.Wait()
		}
		if g.closed {
			return nil, net.ErrClosed
		}
		g.accepting = true
		g.cond.L.Unlock()
		c, err := g.Listener.Accept()
		g.cond.L.Lock()
		g.accepting = false
		g.cond.Broadcast()
		if err != nil && g.paused && !g.closed {
			continue
		}
		return c, err
	}
}

func Serve(s *http.Server, wrap func(net.Listener) net.Listener) error {
	if !Managed() {
		return errors.New("missing inherited socket")
	}
	f := os.NewFile(3, "public")
	if f == nil {
		return errors.New("invalid inherited socket")
	}
	ln, err := net.FileListener(f)
	_ = f.Close()
	if err != nil {
		return err
	}
	defer func() { _ = ln.Close() }()
	tcp, ok := ln.(*net.TCPListener)
	if !ok {
		return errors.New("TCP listener required")
	}
	addr, err := net.ResolveTCPAddr("tcp", s.Addr)
	bound, ok := tcp.Addr().(*net.TCPAddr)
	if err != nil || addr == nil || !ok || bound == nil {
		return errors.New("managed address differs from server config")
	}
	sameIP := addr.IP.Equal(bound.IP) || (addr.IP.IsUnspecified() && bound.IP.IsUnspecified())
	if addr.Port != bound.Port || !sameIP {
		return errors.New("managed address differs from server config")
	}
	probe, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer func() { _ = probe.Close() }()
	g := &gate{Listener: wrap(ln), tcp: tcp, cond: sync.NewCond(&sync.Mutex{}), paused: true, idle: map[net.Conn]struct{}{}, probe: probe.Addr().String()}
	prev := s.ConnState
	s.ConnState = func(c net.Conn, state http.ConnState) {
		if prev != nil {
			prev(c, state)
		}
		g.observe(c, state)
	}
	handler := s.Handler
	if handler == nil {
		handler = http.DefaultServeMux
	}
	id := os.Getenv("GAVIN_RELEASE_ID")
	s.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			w.Header().Set("X-Gavin-Release", id)
			w.Header().Set("Cache-Control", "no-store")
		}
		handler.ServeHTTP(w, r)
	})
	check := &http.Server{ReadHeaderTimeout: 3 * time.Second, IdleTimeout: 3 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/health" {
			http.NotFound(w, r)
			return
		}
		s.Handler.ServeHTTP(w, r)
	})}
	defer func() { _ = check.Close() }()
	go func() { _ = check.Serve(probe) }()
	current.Store(g)
	defer current.Store(nil)
	return s.Serve(g)
}
