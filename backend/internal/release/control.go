// Package release coordinates admission, graceful drain and local release commands.
// Its management handler must only be served on the private Unix socket.
package release

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

type Options struct {
	Version, Commit string
	PilotMode       string
	Standby         bool
	Background      *Background
	BillingPending  func() int64
	PilotStatus     func() (required, ready bool)
	StartPilot      func() func()
	State           func() (listening bool, probe string)
	Pause, Activate func() error
}

type Control struct {
	opts Options
	// Serialize lifecycle changes. Never hold this lock for regular API requests.
	actions                     sync.Mutex
	reload                      func(context.Context) (any, error)
	stopPilot                   func()
	stopping                    bool
	suspended                   atomic.Bool
	draining                    atomic.Bool
	active                      atomic.Int64
	connMu                      sync.Mutex
	established, idle, hijacked int64
}

type Status struct {
	Version          string `json:"version"`
	Commit           string `json:"commit"`
	Draining         bool   `json:"draining"`
	Active           int64  `json:"active"`
	Hijacked         int64  `json:"hijacked"`
	Established      int64  `json:"established"`
	Idle             int64  `json:"idle"`
	Busy             int64  `json:"busy"`
	Listening        bool   `json:"listening"`
	Probe            string `json:"probe"`
	BillingPending   int64  `json:"billing_pending"`
	BackgroundActive int64  `json:"background_active"`
	Quiesced         bool   `json:"quiesced"`
	Drained          bool   `json:"drained"`
	PilotMode        string `json:"pilot_mode"`
	PilotRequired    bool   `json:"pilot_required"`
	PilotReady       bool   `json:"pilot_ready"`
	PilotSuspended   bool   `json:"pilot_suspended"`
}

func New(opts Options) *Control {
	if opts.Background == nil {
		opts.Background = &Background{}
	}
	c := &Control{opts: opts}
	if opts.Standby {
		opts.Background.Quiesce()
		c.suspended.Store(true)
		c.draining.Store(true)
	} else if opts.StartPilot != nil {
		c.stopPilot = opts.StartPilot()
	}
	return c
}

func (c *Control) Status() Status {
	// Read in producer order: a handler can hijack a connection and/or submit
	// billing work before it exits. Once draining, no new handlers are admitted.
	s := Status{PilotMode: c.opts.PilotMode, Version: c.opts.Version, Commit: c.opts.Commit, Draining: c.draining.Load(),
		Active: c.active.Load(), PilotReady: true, PilotSuspended: c.suspended.Load()}
	c.connMu.Lock()
	s.Established, s.Idle, s.Hijacked = c.established, c.idle, c.hijacked
	c.connMu.Unlock()
	s.Busy = s.Established - s.Idle - s.Hijacked
	s.Quiesced, s.BackgroundActive = c.opts.Background.state()
	if c.opts.State != nil {
		s.Listening, s.Probe = c.opts.State()
	}
	if c.opts.BillingPending != nil {
		s.BillingPending = c.opts.BillingPending()
	}
	if c.opts.PilotStatus != nil {
		s.PilotRequired, s.PilotReady = c.opts.PilotStatus()
	}
	s.Drained = s.Draining && s.Quiesced && s.BackgroundActive == 0 && s.Active == 0 && s.Hijacked == 0 && s.Busy == 0 && s.BillingPending == 0
	return s
}

// Track wraps the HTTP handler and TCP listener, leaving the exact ResponseWriter
// (Flusher, Hijacker, HTTP/2, ResponseController) available to the application.
func (c *Control) Track(srv *http.Server) {
	next := srv.Handler
	if next == nil {
		next = http.DefaultServeMux
	}
	srv.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if (r.Method == http.MethodGet || r.Method == http.MethodHead) && r.URL.Path == "/health" {
			next.ServeHTTP(w, r)
			return
		}
		// Count before checking the gate to avoid a gap between admission and drain.
		c.active.Add(1)
		defer c.active.Add(-1)
		if c.draining.Load() {
			w.Header().Set("Retry-After", "1")
			w.Header().Set("Connection", "close")
			http.Error(w, "server draining", http.StatusServiceUnavailable)
			return
		}
		next.ServeHTTP(w, r)
	})
	prev := srv.ConnState
	srv.ConnState = func(conn net.Conn, state http.ConnState) {
		if tc, ok := conn.(*trackedConn); ok {
			tc.setState(state)
		}
		if prev != nil {
			prev(conn, state)
		}
	}
}

func (c *Control) Wrap(ln net.Listener) net.Listener {
	return trackedListener{ln, c}
}

type trackedListener struct {
	net.Listener
	c *Control
}

func (l trackedListener) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	l.c.connMu.Lock()
	l.c.established++
	l.c.connMu.Unlock()
	tc := &trackedConn{Conn: conn, c: l.c}
	tc.watch.Store(true)
	return tc, nil
}

// net/http never sends StateClosed for an upgraded connection. A WebSocket
// may outlive its handler, so retain it until the underlying socket is closed.
type trackedConn struct {
	net.Conn
	c             *Control
	state         http.ConnState
	watch         atomic.Bool
	prefaceBytes  int
	h2c, expiring bool
	deadline      time.Time
}

const h2Preface = "PRI * HTTP/2.0\r\n\r\nSM\r\n\r\n"

// net/http reports StateActive only after reading a full HTTP/1.x header.
// Protect even a partial request on a reused connection. HTTP/2 has its own
// stream state machine, and frames while idle may be PINGs or SETTINGS.
func (tc *trackedConn) Read(b []byte) (int, error) {
	n, err := tc.Conn.Read(b)
	if n == 0 || !tc.watch.Load() {
		return n, err
	}
	tc.c.connMu.Lock()
	defer tc.c.connMu.Unlock()
	switch tc.state {
	case http.StateNew:
		for _, v := range b[:n] {
			if tc.prefaceBytes == len(h2Preface) || h2Preface[tc.prefaceBytes] != v {
				tc.watch.Store(false)
				break
			}
			tc.prefaceBytes++
			if tc.prefaceBytes == len(h2Preface) {
				tc.h2c = true
				tc.watch.Store(false)
				break
			}
		}
	case http.StateIdle:
		if !tc.h2c {
			tc.transition(http.StateActive)
		}
	}
	return n, err
}

// IdleClose expires the next idle read only. A concurrent successful read
// wins the race. Let h2c finish via protocol-level GOAWAY / idle timeout.
func (tc *trackedConn) IdleClose() {
	tc.c.connMu.Lock()
	defer tc.c.connMu.Unlock()
	if tc.state == http.StateIdle && !tc.h2c {
		tc.expiring = true
		_ = tc.Conn.SetReadDeadline(time.Now())
	}
}

// The HTTP server resets the idle deadline immediately after StateIdle.
// A pause that lands in that gap must not be lost.
func (tc *trackedConn) SetReadDeadline(d time.Time) error {
	if !tc.watch.Load() {
		return tc.Conn.SetReadDeadline(d)
	}
	tc.c.connMu.Lock()
	defer tc.c.connMu.Unlock()
	tc.deadline = d
	if tc.expiring {
		return nil
	}
	return tc.Conn.SetReadDeadline(d)
}

func (tc *trackedConn) setState(state http.ConnState) {
	tc.c.connMu.Lock()
	defer tc.c.connMu.Unlock()
	tc.transition(state)
}

// Caller holds c.connMu.
func (tc *trackedConn) transition(state http.ConnState) {
	c := tc.c
	if tc.state == http.StateClosed || tc.state == state {
		return
	}
	switch tc.state {
	case http.StateIdle:
		c.idle--
		if tc.expiring && state != http.StateClosed {
			_ = tc.Conn.SetReadDeadline(tc.deadline)
		}
		tc.expiring = false
	case http.StateHijacked:
		c.hijacked--
	}
	tc.state = state
	tc.watch.Store(state == http.StateIdle && !tc.h2c)
	switch state {
	case http.StateIdle:
		tc.deadline = time.Time{}
		c.idle++
	case http.StateHijacked:
		c.hijacked++
	case http.StateClosed:
		c.established--
	}
}

func (tc *trackedConn) Close() error {
	err := tc.Conn.Close()
	tc.setState(http.StateClosed)
	return err
}

func (c *Control) BeginShutdown() {
	c.actions.Lock()
	defer c.actions.Unlock()
	c.stopping = true
	// Some paid probes call the loopback HTTP listener. Let claimed work
	// finish while it can still reach that listener.
	c.opts.Background.Quiesce()
	c.opts.Background.wait()
	c.draining.Store(true)
}

// Wait for upgraded connections and detached accounting after Server.Shutdown.
// There is no grace-period cutoff that would discard a live request.
func (c *Control) Wait() {
	for !c.Status().Drained {
		time.Sleep(100 * time.Millisecond)
	}
}

func (c *Control) ClosePilot() {
	c.actions.Lock()
	defer c.actions.Unlock()
	c.suspendPilot()
}

func (c *Control) suspendPilot() {
	if c.stopPilot != nil {
		c.stopPilot()
		c.stopPilot = nil
	}
	c.suspended.Store(true)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func (c *Control) handle(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet && r.URL.Path == "/status" {
		writeJSON(w, http.StatusOK, c.Status())
		return
	}
	if r.Method != http.MethodPost {
		http.NotFound(w, r)
		return
	}
	c.actions.Lock()
	defer c.actions.Unlock()
	if c.stopping || r.Context().Err() != nil {
		writeJSON(w, http.StatusConflict, c.Status())
		return
	}
	switch r.URL.Path {
	case "/quiesce":
		c.opts.Background.Quiesce()
	case "/pause":
		if s := c.Status(); !s.Quiesced || s.BackgroundActive != 0 || c.opts.Pause == nil || c.opts.Pause() != nil {
			writeJSON(w, http.StatusConflict, c.Status())
			return
		}
	case "/activate":
		if s := c.Status(); s.Draining || s.PilotSuspended || !s.PilotReady || c.opts.Activate == nil || (!s.Listening && c.opts.Activate() != nil) {
			writeJSON(w, http.StatusConflict, s)
			return
		}
		c.opts.Background.resume()
	case "/drain":
		if s := c.Status(); c.opts.State != nil && (s.Listening || !s.Quiesced || s.BackgroundActive != 0 || s.Active != 0 || s.Hijacked != 0 || s.Busy != 0) {
			writeJSON(w, http.StatusConflict, s)
			return
		}
		c.opts.Background.Quiesce()
		c.draining.Store(true)
	case "/resume":
		if s := c.Status(); s.PilotSuspended || (s.PilotRequired && !s.PilotReady) {
			writeJSON(w, http.StatusConflict, s)
			return
		}
		c.draining.Store(false)
		if c.opts.State == nil {
			c.opts.Background.resume()
		}
	case "/release-pilot":
		if s := c.Status(); !s.Drained {
			writeJSON(w, http.StatusConflict, s)
			return
		}
		c.suspendPilot()
	case "/acquire-pilot":
		if c.suspended.Load() {
			if c.opts.StartPilot != nil {
				c.stopPilot = c.opts.StartPilot()
			}
			c.suspended.Store(false)
		}
	case "/reload":
		if c.draining.Load() || c.reload == nil {
			writeJSON(w, http.StatusConflict, c.Status())
			return
		}
		result, err := c.reload(r.Context())
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "reload failed", "result": result})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"result": result})
		return
	default:
		http.NotFound(w, r)
		return
	}
	writeJSON(w, http.StatusOK, c.Status())
}
