//go:build linux

package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/livehandoff"
	"github.com/Wei-Shaw/sub2api/internal/release"
)

// Exercise inherited fd, worker controls and real TCP across process boundaries.
// Worker uses only an isolated HTTP handler and never connects to a live gateway.
func TestMain(m *testing.M) {
	if !livehandoff.Managed() {
		os.Exit(m.Run())
	}
	id := os.Getenv("GAVIN_RELEASE_ID")
	ctl := release.New(release.Options{Version: "test", Commit: id, Standby: os.Getenv("GAVIN_RELEASE_STANDBY") == "1", State: livehandoff.State, Pause: livehandoff.Pause, Activate: livehandoff.Activate,
		PilotStatus: func() (bool, bool) { return os.Getenv("TEST_SINGLETON") == "1", true }})
	s := &http.Server{Addr: os.Getenv("TEST_ADDR"), Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			_, _ = io.WriteString(w, `{"status":"ok"}`)
		case "/stream":
			w.Header().Set("Content-Type", "text/event-stream")
			if _, err := fmt.Fprintf(w, "data: %s\n\n", id); err != nil {
				return
			}
			if err := http.NewResponseController(w).Flush(); err != nil {
				return
			}
			for i := 0; i < 1200; i++ {
				if _, e := os.Stat(os.Getenv("TEST_DONE")); e == nil {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			_, _ = io.WriteString(w, "data: [DONE]\n\n")
		case "/ws":
			c, _, e := http.NewResponseController(w).Hijack()
			if e == nil {
				go func() {
					defer func() { _ = c.Close() }()
					if _, err := fmt.Fprintln(c, id); err == nil {
						_, _ = io.Copy(c, c)
					}
				}()
			}
		default:
			_, _ = io.WriteString(w, id)
		}
	})}
	ctl.Track(s)
	u, e := ctl.Serve(os.Getenv(release.SocketEnv), nil)
	if e != nil {
		panic(e)
	}
	done := make(chan os.Signal, 1)
	signal.Notify(done, syscall.SIGTERM)
	go func() {
		if e := livehandoff.Serve(s, ctl.Wrap); e != http.ErrServerClosed {
			panic(e)
		}
	}()
	<-done
	ctl.BeginShutdown()
	_ = u.Close()
	_ = s.Shutdown(context.Background())
	ctl.Wait()
}

func pair(t *testing.T, exclusive bool) (*manager, string, string) {
	t.Helper()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	must(t, err)
	addr := ln.Addr().String()
	tcp, ok := ln.(*net.TCPListener)
	if !ok {
		_ = ln.Close()
		t.Fatal("expected TCP listener")
	}
	fd, err := tcp.File()
	must(t, err)
	t.Cleanup(func() { _ = fd.Close() })
	must(t, ln.Close())
	dir := t.TempDir()
	done := filepath.Join(dir, "done")
	t.Setenv("TEST_ADDR", addr)
	t.Setenv("TEST_DONE", done)
	if exclusive {
		t.Setenv("TEST_SINGLETON", "1")
	}
	exe, err := os.Executable()
	must(t, err)
	start := func(id string, standby bool) *worker {
		w, e := spawn(fd, dir, exe, id, livehandoff.Manifest{Version: "test", Commit: id}, standby)
		must(t, e)
		t.Cleanup(func() {
			_ = os.WriteFile(done, nil, 0600)
			w.stop()
			select {
			case <-w.done:
			case <-time.After(4 * time.Second):
				t.Error("child failed to finish")
				_ = w.cmd.Process.Kill()
			}
		})
		s, e := w.wait(5*time.Second, func(s release.Status) bool { return s.Probe != "" })
		must(t, e)
		must(t, w.healthy(s))
		if !standby {
			must(t, w.startServing())
		}
		return w
	}
	return &manager{stable: record{Active: "old"}, live: start("old", false), prior: start("new", true)}, addr, done
}

func must(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}

func fetch(t *testing.T, addr, path string) *http.Response {
	c := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	r, e := c.Get("http://" + addr + path)
	must(t, e)
	if r.StatusCode != 200 {
		t.Fatalf("unexpected status %d", r.StatusCode)
	}
	t.Cleanup(func() { _ = r.Body.Close() })
	return r
}

func expect(t *testing.T, addr, id string) {
	t.Helper()
	p, e := io.ReadAll(fetch(t, addr, "/").Body)
	must(t, e)
	if string(p) != id {
		t.Fatalf("got %s, expected %s", p, id)
	}
}

func TestTrialTimeoutPreservesSSEAndHijackedConnection(t *testing.T) {
	m, addr, done := pair(t, false)
	old, new := m.live, m.prior
	expect(t, addr, "old")
	stream := bufio.NewReader(fetch(t, addr, "/stream").Body)
	first, e := stream.ReadString('\n')
	must(t, e)
	if first != "data: old\n" {
		t.Fatal(first)
	}
	must(t, m.transfer(old, new, time.Second))
	m.live, m.prior = new, old
	expect(t, addr, "new")
	c, e := net.DialTimeout("tcp", addr, 2*time.Second)
	must(t, e)
	defer func() { _ = c.Close() }()
	must(t, c.SetDeadline(time.Now().Add(5*time.Second)))
	_, e = io.WriteString(c, "GET /ws HTTP/1.1\r\nHost: local\r\n\r\n")
	must(t, e)
	rd := bufio.NewReader(c)
	id, e := rd.ReadString('\n')
	must(t, e)
	if id != "new\n" {
		t.Fatal(id)
	}
	// Simulate an abandoned publisher. Both the previous stream and the new
	// generation's upgraded connection must still work across rollback.
	m.expires = time.Now().Add(-time.Second)
	must(t, m.tick())
	expect(t, addr, "old")
	if m.prior != nil || m.retiring != new || new.dead() {
		t.Fatal("early retirement")
	}
	_, e = fmt.Fprintln(c, "still alive")
	must(t, e)
	echo, e := rd.ReadString('\n')
	must(t, e)
	if echo != "still alive\n" {
		t.Fatal(echo)
	}
	must(t, c.Close())
	must(t, os.WriteFile(done, nil, 0600))
	tail, e := io.ReadAll(stream)
	must(t, e)
	if !strings.Contains(string(tail), "[DONE]") {
		t.Fatal("SSE truncated")
	}
	for i := 0; i < 60 && m.retiring != nil; i++ {
		m.reap()
		time.Sleep(25 * time.Millisecond)
	}
	if m.retiring != nil {
		t.Fatal("worker never retired")
	}
}

func TestSingletonDefersUntilStreamDone(t *testing.T) {
	m, addr, done := pair(t, true)
	stream := fetch(t, addr, "/stream")
	if e := m.transfer(m.live, m.prior, 100*time.Millisecond); e == nil {
		t.Fatal("switched during an active singleton request")
	}
	expect(t, addr, "old")
	must(t, os.WriteFile(done, nil, 0600))
	data, e := io.ReadAll(stream.Body)
	must(t, e)
	if !strings.Contains(string(data), "[DONE]") {
		t.Fatal("stream lost")
	}
	must(t, m.transfer(m.live, m.prior, 2*time.Second))
	expect(t, addr, "new")
}

func TestTrialExitRollsBackToPreviousProcess(t *testing.T) {
	m, addr, _ := pair(t, false)
	must(t, m.transfer(m.live, m.prior, time.Second))
	m.live, m.prior = m.prior, m.live
	m.expires = time.Now().Add(time.Minute)
	m.live.stop()
	<-m.live.done
	must(t, m.tick())
	expect(t, addr, "old")
}

func TestReleaseRecordAfterProcessRestart(t *testing.T) {
	// Start a fresh process (no inherited manager memory) with the same
	// persistent directory, as on a container restart after a trial.
	if path := os.Getenv("TEST_RELEASE_STATE"); path != "" {
		state, err := load(path)
		must(t, err)
		if state.Active != strings.Repeat("a", 64) || state.Previous != base {
			t.Fatal("stable release or rollback point lost")
		}
		return
	}
	path := filepath.Join(t.TempDir(), "current.json")
	stable := record{Active: strings.Repeat("a", 64), Previous: base}
	must(t, stable.save(path))
	// A partially written candidate never replaces the confirmed pointer.
	must(t, os.WriteFile(filepath.Join(filepath.Dir(path), ".current-interrupted"), []byte("{"), 0600))
	cmd := exec.Command(os.Args[0], "-test.run=^TestReleaseRecordAfterProcessRestart$")
	cmd.Env = append(os.Environ(), "TEST_RELEASE_STATE="+path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}

func TestCommitRecord(t *testing.T) {
	path := filepath.Join(t.TempDir(), "current.json")
	initial, e := load(path)
	must(t, e)
	if initial.Active != base {
		t.Fatal(initial)
	}
	rec := record{Active: strings.Repeat("a", 64), Previous: base}
	must(t, rec.save(path))
	restored, e := load(path)
	must(t, e)
	if restored != rec {
		t.Fatal(restored)
	}
	must(t, os.WriteFile(path, []byte("{"), 0600))
	if _, e = load(path); e == nil {
		t.Fatal("invalid state accepted")
	}
}

func TestUnixRejectsInvalidActionsBeforeDial(t *testing.T) {
	for _, action := range []string{"", "../drain", "status?x=1", "//other", "serve"} {
		if _, err := unix("", action, nil, time.Second); err == nil || err.Error() != "unknown release command" {
			t.Errorf("action %q was not rejected before dial: %v", action, err)
		}
	}
}
