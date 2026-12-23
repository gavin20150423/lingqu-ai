// gavin-release is an opt-in PID 1 for the Linux application container.
// It retains the listening socket across worker changes and never reads traffic.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/livehandoff"
	"github.com/Wei-Shaw/sub2api/internal/release"
)

const (
	base          = "embedded"
	app           = "/app/sub2api"
	releaseDir    = "/app/releases"
	stateFile     = "/app/data/.release/current.json"
	managerSocket = "/tmp/gavin-manager.sock"
)

var sha = regexp.MustCompile("^[0-9a-f]{64}$")

func binaryPath(id string) (string, error) {
	if id == base {
		return app, nil
	}
	if !sha.MatchString(id) {
		return "", errors.New("invalid release id")
	}
	path := filepath.Join(releaseDir, id)
	fi, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !fi.Mode().IsRegular() || fi.Mode().Perm() != 0555 || fi.Mode()&(os.ModeSetuid|os.ModeSetgid) != 0 {
		return "", errors.New("unsafe release file")
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return "", err
	}
	if hex.EncodeToString(h.Sum(nil)) != id {
		return "", errors.New("release digest mismatch")
	}
	return path, nil
}

func metadata(path string) (livehandoff.Manifest, error) {
	var m livehandoff.Manifest
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "-release-manifest")
	cmd.Env = []string{"GOMAXPROCS=1"}
	output, e := cmd.Output()
	if e != nil {
		return m, fmt.Errorf("worker metadata unavailable: %w", e)
	}
	if json.Unmarshal(output, &m) != nil || m.ABI != livehandoff.ABI || !sha.MatchString(m.Schema) || m.Commit == "" || m.Version == "" {
		return m, errors.New("incompatible worker metadata")
	}
	return m, nil
}

type worker struct {
	id, socket string
	cmd        *exec.Cmd
	done       chan struct{}
	meta       livehandoff.Manifest
}

func spawn(fd *os.File, dir, path, id string, meta livehandoff.Manifest, standby bool) (*worker, error) {
	w := &worker{id: id, meta: meta, cmd: exec.Command(path), done: make(chan struct{})}
	w.socket = filepath.Join(dir, fmt.Sprintf("worker-%d.sock", time.Now().UnixNano()))
	cmd := w.cmd
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	cmd.ExtraFiles = []*os.File{fd}
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "GAVIN_RELEASE_") && !strings.HasPrefix(v, "SUB2API_SKIP_DATABASE_MIGRATIONS=") {
			cmd.Env = append(cmd.Env, v)
		}
	}
	cmd.Env = append(cmd.Env, "GAVIN_RELEASE_ID="+id, "GAVIN_RELEASE_FD=3", release.SocketEnv+"="+w.socket)
	// The initial bootstrap runs the normal migrations. Every hot candidate
	// was matched against the *entire* embedded migration tree before spawn.
	if standby {
		cmd.Env = append(cmd.Env, "GAVIN_RELEASE_STANDBY=1", "SUB2API_SKIP_DATABASE_MIGRATIONS=true")
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	go func() { _ = cmd.Wait(); close(w.done) }()
	return w, nil
}

func (w *worker) dead() bool {
	select {
	case <-w.done:
		return true
	default:
		return false
	}
}
func (w *worker) stop() {
	if !w.dead() {
		_ = w.cmd.Process.Signal(syscall.SIGTERM)
	}
}

func unix(path, action string, data any, timeout time.Duration) ([]byte, error) {
	method := http.MethodPost
	switch action {
	case "status":
		method = http.MethodGet
	case "reload", "begin", "confirm", "abort", "rollback",
		"acquire-pilot", "release-pilot", "quiesce", "pause", "drain", "resume", "activate":
	default:
		return nil, errors.New("unknown release command")
	}
	b, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	tr := &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", path)
	}}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, "http://local/", bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	// Only the path varies. Use one exchange on the private Unix socket, never follow redirects.
	req.URL.Path = "/" + action
	res, err := tr.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 65536))
	if err != nil {
		return nil, err
	}
	if res.StatusCode != 200 {
		return raw, fmt.Errorf("%s rejected (%d)", action, res.StatusCode)
	}
	return raw, nil
}

func (w *worker) act(action string) (release.Status, error) {
	var s release.Status
	if w.dead() {
		return s, errors.New("worker exited")
	}
	timeout := 30 * time.Second
	if action == "status" {
		timeout = 2 * time.Second
	}
	data, e := unix(w.socket, action, nil, timeout)
	if e != nil {
		return s, e
	}
	if err := json.Unmarshal(data, &s); err != nil {
		return s, err
	}
	if s.Commit != w.meta.Commit || s.Version != w.meta.Version {
		return s, errors.New("unexpected worker identity")
	}
	return s, nil
}

func (w *worker) wait(d time.Duration, accept func(release.Status) bool) (release.Status, error) {
	deadline := time.Now().Add(d)
	for {
		s, e := w.act("status")
		if e == nil && accept(s) {
			return s, nil
		}
		if w.dead() {
			return s, errors.New("worker exited")
		}
		if time.Now().After(deadline) {
			return s, fmt.Errorf("worker %s readiness timeout", w.id)
		}
		time.Sleep(80 * time.Millisecond)
	}
}

func (w *worker) healthy(s release.Status) error {
	host, _, err := net.SplitHostPort(s.Probe)
	if err != nil || host != "127.0.0.1" {
		return errors.New("private health endpoint missing")
	}
	c := http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r, err := c.Get("http://" + s.Probe + "/health")
	if err != nil {
		return err
	}
	defer func() { _ = r.Body.Close() }()
	var body struct {
		Status string `json:"status"`
	}
	if r.StatusCode != 200 || r.Header.Get("X-Gavin-Release") != w.id || json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&body) != nil || body.Status != "ok" {
		return errors.New("unexpected health response")
	}
	return nil
}

func (w *worker) startServing() error {
	s, err := w.act("acquire-pilot")
	if err != nil {
		return err
	}
	if !s.PilotReady {
		if _, err = w.wait(8*time.Second, func(s release.Status) bool { return s.PilotReady }); err != nil {
			return err
		}
	}
	if _, err = w.act("resume"); err != nil {
		return err
	}
	s, err = w.act("activate")
	if err != nil {
		return err
	}
	if !s.Listening || s.Draining || !s.PilotReady {
		return errors.New("traffic not enabled")
	}
	return nil
}
