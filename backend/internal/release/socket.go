package release

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

const SocketEnv = "GAVIN_RELEASE_SOCKET"

func listen(path string) (net.Listener, error) {
	if !filepath.IsAbs(path) {
		return nil, errors.New("release socket requires an absolute path")
	}
	if fi, err := os.Lstat(path); err == nil {
		if fi.Mode()&os.ModeSocket == 0 {
			return nil, errors.New("release socket path is occupied")
		}
		// A crash may leave a stale socket. Never unlink a listener that might
		// still be serving another process, or follow a symlink.
		conn, dialErr := net.DialTimeout("unix", path, time.Second)
		if dialErr == nil {
			_ = conn.Close()
			return nil, errors.New("release socket already in use")
		}
		if !errors.Is(dialErr, syscall.ECONNREFUSED) {
			return nil, dialErr
		}
		current, err := os.Lstat(path)
		if err != nil || !os.SameFile(fi, current) {
			return nil, errors.New("release socket changed during startup")
		}
		if err := os.Remove(path); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0600); err != nil {
		_ = ln.Close()
		return nil, err
	}
	return ln, nil
}

func (c *Control) Serve(path string, reload func(context.Context) (any, error)) (*http.Server, error) {
	ln, err := listen(path)
	if err != nil {
		return nil, err
	}
	c.reload = reload
	srv := &http.Server{Handler: http.HandlerFunc(c.handle), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 15 * time.Second}
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("Release control stopped: %v", err)
		}
	}()
	return srv, nil
}

// Command executes in a short-lived subprocess without bootstrapping the app,
// opening the database or consulting proxy settings.
func Command(path, action string, stdout io.Writer) error {
	if !filepath.IsAbs(path) {
		return fmt.Errorf("%s must name an absolute socket path", SocketEnv)
	}
	method := http.MethodPost
	switch action {
	case "status":
		method = http.MethodGet
	case "drain", "resume", "reload", "release-pilot", "acquire-pilot", "quiesce", "pause", "activate":
	default:
		return errors.New("unknown release command")
	}
	req, err := http.NewRequest(method, "http://localhost/"+action, nil)
	if err != nil {
		return err
	}
	dialer := net.Dialer{Timeout: 3 * time.Second}
	t := &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) { return dialer.DialContext(ctx, "unix", path) }}
	defer t.CloseIdleConnections()
	resp, err := t.RoundTrip(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if _, err := io.Copy(stdout, resp.Body); err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("release %s: %s", action, resp.Status)
	}
	return nil
}
