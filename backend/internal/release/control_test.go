package release

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func action(t *testing.T, c *Control, path string, want int) Status {
	t.Helper()
	r := httptest.NewRequest("POST", "http://localhost/"+path, nil)
	w := httptest.NewRecorder()
	c.handle(w, r)
	if w.Code != want {
		t.Fatalf("%s: %d %s", path, w.Code, w.Body)
	}
	var s Status
	if err := json.Unmarshal(w.Body.Bytes(), &s); err != nil {
		t.Fatal(err)
	}
	return s
}

func eventually(t *testing.T, c *Control, f func(Status) bool) {
	t.Helper()
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		if f(c.Status()) {
			return
		}
	}
	t.Fatalf("unexpected status: %+v", c.Status())
}

func serveTracked(t *testing.T, c *Control, h http.HandlerFunc) *httptest.Server {
	t.Helper()
	s := httptest.NewUnstartedServer(h)
	c.Track(s.Config)
	s.Listener = c.Wrap(s.Listener)
	s.Start()
	t.Cleanup(s.Close)
	return s
}

func TestDrainSSEAndDetachedBilling(t *testing.T) {
	var pending atomic.Int64
	control := New(Options{BillingPending: pending.Load})
	finish := make(chan struct{})
	srv := serveTracked(t, control, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			w.WriteHeader(200)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: starting\n\n")
		if err := http.NewResponseController(w).Flush(); err != nil {
			t.Error(err)
			return
		}
		select {
		case <-finish:
		case <-r.Context().Done():
			return
		}
		pending.Add(1)
		_, _ = io.WriteString(w, "data: done\n\n")
	})
	resp, err := srv.Client().Get(srv.URL + "/stream")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if s := action(t, control, "drain", 200); s.Active != 1 || s.Drained {
		t.Fatal(s)
	}
	for path, want := range map[string]int{"/health": 200, "/another": 503, "/status": 503} {
		res, err := srv.Client().Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != want {
			t.Fatalf("%s: %d", path, res.StatusCode)
		}
	}
	action(t, control, "release-pilot", 409)
	close(finish)
	data, err := io.ReadAll(resp.Body)
	if err != nil || string(data) != "data: starting\n\ndata: done\n\n" {
		t.Fatalf("SSE interrupted: %q %v", data, err)
	}
	eventually(t, control, func(s Status) bool { return s.Active == 0 && s.Busy == 0 })
	if s := action(t, control, "release-pilot", 409); s.BillingPending != 1 || s.Drained {
		t.Fatal(s)
	}
	pending.Add(-1)
	if s := action(t, control, "release-pilot", 200); !s.Drained || !s.PilotSuspended {
		t.Fatal(s)
	}
	action(t, control, "resume", 409)
	action(t, control, "acquire-pilot", 200)
	if s := action(t, control, "resume", 200); s.Draining || s.Drained {
		t.Fatal(s)
	}
}

func TestTracksIncompleteHeadersAndWebSocketAfterHandlerReturns(t *testing.T) {
	c := New(Options{})
	upgraded := make(chan net.Conn, 1)
	srv := serveTracked(t, c, func(w http.ResponseWriter, r *http.Request) {
		conn, _, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		upgraded <- conn
	})
	conn, err := net.DialTimeout("tcp", srv.Listener.Addr().String(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	_, _ = io.WriteString(conn, "GET /ws HTTP/1.1\r\nHost: localhost\r\n")
	eventually(t, c, func(s Status) bool { return s.Busy == 1 && s.Active == 0 })
	_, _ = io.WriteString(conn, "Upgrade: websocket\r\nConnection: Upgrade\r\n\r\n")
	var ws net.Conn
	select {
	case ws = <-upgraded:
	case <-time.After(3 * time.Second):
		t.Fatal("upgrade not received")
	}
	defer func() { _ = ws.Close() }()
	eventually(t, c, func(s Status) bool { return s.Hijacked == 1 && s.Busy == 0 && s.Active == 0 })
	if s := action(t, c, "drain", 200); s.Drained {
		t.Fatal(s)
	}
	action(t, c, "release-pilot", 409)
	// Shutdown does not own a hijacked connection. Its final data must still flow.
	if err := srv.Config.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(ws, "last message\n"); err != nil {
		t.Fatal(err)
	}
	if line, err := bufio.NewReader(conn).ReadString('\n'); err != nil || line != "last message\n" {
		t.Fatalf("last message %q %v", line, err)
	}
	_ = ws.Close()
	_ = ws.Close()
	if s := c.Status(); !s.Drained || s.Established != 0 || s.Hijacked != 0 {
		t.Fatal(s)
	}
}

func TestStandbyReleaseAndRollback(t *testing.T) {
	var starts, stops int
	var ready, listening bool
	c := New(Options{
		Standby:     true,
		StartPilot:  func() func() { starts++; return func() { stops++; ready = false } },
		PilotStatus: func() (bool, bool) { return true, ready },
		State:       func() (bool, string) { return listening, "127.0.0.1:1234" },
		Pause:       func() error { listening = false; return nil },
		Activate:    func() error { listening = true; return nil },
	})
	if !c.Status().PilotSuspended || starts != 0 {
		t.Fatal("standby acquired ownership")
	}
	action(t, c, "resume", 409)
	action(t, c, "activate", 409)
	action(t, c, "acquire-pilot", 200)
	action(t, c, "acquire-pilot", 200)
	if starts != 1 {
		t.Fatal("duplicate supervisor")
	}
	action(t, c, "resume", 409)
	ready = true
	action(t, c, "resume", 200)
	if s := action(t, c, "activate", 200); !s.Listening || s.Probe == "" {
		t.Fatal(s)
	}
	action(t, c, "release-pilot", 409)
	action(t, c, "pause", 409)
	if !c.opts.Background.Begin() {
		t.Fatal("background still suspended")
	}
	if s := action(t, c, "quiesce", 200); !s.Quiesced || s.BackgroundActive != 1 || c.opts.Background.Begin() {
		t.Fatal(s)
	}
	action(t, c, "pause", 409)
	action(t, c, "drain", 409)
	c.opts.Background.Done()
	action(t, c, "pause", 200)
	action(t, c, "drain", 200)
	action(t, c, "release-pilot", 200)
	action(t, c, "release-pilot", 200)
	if stops != 1 || ready || listening {
		t.Fatal("release failed")
	}
	action(t, c, "acquire-pilot", 200)
	ready = true
	action(t, c, "resume", 200)
	action(t, c, "activate", 200)
	if starts != 2 || !listening {
		t.Fatal("rollback failed")
	}
	c.BeginShutdown()
	action(t, c, "resume", 409)
	c.ClosePilot()
	if stops != 2 {
		t.Fatal("supervisor was not stopped")
	}
}

func TestPausePreservesPartialKeepAliveHeader(t *testing.T) {
	c := New(Options{})
	a, b := net.Pipe()
	defer func() { _ = a.Close() }()
	defer func() { _ = b.Close() }()
	c.established = 1
	tc := &trackedConn{Conn: a, c: c}
	tc.setState(http.StateIdle)
	_ = tc.SetReadDeadline(time.Now().Add(time.Second))
	go func() { _, _ = io.WriteString(b, "GET "); _, _ = io.WriteString(b, "/") }()
	var buf [4]byte
	if _, err := io.ReadFull(tc, buf[:]); err != nil {
		t.Fatal(err)
	}
	if s := c.Status(); s.Busy != 1 || s.Idle != 0 {
		t.Fatal(s)
	}
	tc.IdleClose()
	if _, err := io.ReadFull(tc, buf[:1]); err != nil {
		t.Fatalf("lost partial request: %v", err)
	}
	tc.setState(http.StateIdle)
	tc.IdleClose()
	_ = tc.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := tc.Read(buf[:]); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("idle deadline lost: %v", err)
	}
}

func TestPauseLeavesHTTP2ControlFramesAlone(t *testing.T) {
	c := New(Options{})
	a, b := net.Pipe()
	defer func() { _ = a.Close() }()
	defer func() { _ = b.Close() }()
	c.established = 1
	tc := &trackedConn{Conn: a, c: c}
	tc.watch.Store(true)
	_ = tc.SetReadDeadline(time.Now().Add(time.Second))
	go func() { _, _ = io.WriteString(b, h2Preface); _, _ = io.WriteString(b, "ping") }()
	var buf [len(h2Preface)]byte
	if _, err := io.ReadFull(tc, buf[:2]); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(tc, buf[2:]); err != nil {
		t.Fatal(err)
	}
	tc.setState(http.StateActive)
	tc.setState(http.StateIdle)
	tc.IdleClose()
	if _, err := io.ReadFull(tc, buf[:4]); err != nil {
		t.Fatalf("closed h2c before first stream: %v", err)
	}
	if s := c.Status(); s.Busy != 0 || s.Idle != 1 {
		t.Fatal(s)
	}
}

func TestPrivateSocketCLI(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Linux file mode and Unix socket lifecycle")
	}
	dir, err := os.MkdirTemp("", "rl-")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := os.Remove(dir); err != nil {
			t.Error(err)
		}
	}()
	path := filepath.Join(dir, "ctrl")
	if err := os.WriteFile(path, []byte("must stay"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := listen(path); err == nil {
		t.Fatal("overwrote ordinary file")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	c := New(Options{Version: "example"})
	srv, err := c.Serve(path, func(context.Context) (any, error) { return "sanitized", errors.New("sensitive") })
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := srv.Shutdown(context.Background()); err != nil {
			t.Error(err)
		}
	}()
	fi, err := os.Stat(path)
	if err != nil || fi.Mode().Perm() != 0600 {
		t.Fatalf("unsafe release socket: %v %v", fi, err)
	}
	if _, err := listen(path); err == nil {
		t.Fatal("overwrote active socket")
	}
	var out bytes.Buffer
	if err := Command(path, "status", &out); err != nil || !strings.Contains(out.String(), "example") {
		t.Fatalf("status: %s %v", out.String(), err)
	}
	out.Reset()
	if err := Command(path, "reload", &out); err == nil || !strings.Contains(out.String(), "sanitized") || strings.Contains(out.String(), "sensitive") {
		t.Fatalf("reload: %s %v", out.String(), err)
	}
	if err := Command(path, "../drain", &out); err == nil || c.Status().Draining {
		t.Fatal("unexpected CLI action")
	}
	if err := Command(path, "drain", &out); err != nil || !c.Status().Drained {
		t.Fatal("drain failed")
	}
}
