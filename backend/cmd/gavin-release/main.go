package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"
)

func (m *manager) command(action string, r request) (any, error) {
	var err error
	switch action {
	case "/status":
		return m.status()
	case "/reload":
		if m.prior != nil || m.retiring != nil {
			return nil, errors.New("release in progress")
		}
		raw, e := unix(m.live.socket, "reload", nil, 60*time.Second)
		var response struct {
			Result json.RawMessage `json:"result"`
		}
		if json.Unmarshal(raw, &response) == nil && len(response.Result) > 0 {
			return response, e
		}
		if e == nil {
			e = errors.New("invalid reload acknowledgement")
		}
		return nil, e
	case "/begin":
		err = m.begin(r)
	case "/rollback":
		if m.stable.Previous == "" {
			return nil, errors.New("no previous release")
		}
		err = m.begin(request{ID: m.stable.Previous})
	case "/abort":
		err = m.abort()
	case "/confirm":
		err = m.confirm(r.ID)
	default:
		return nil, errors.New("unknown release action")
	}
	if err != nil {
		return nil, err
	}
	return map[string]string{"serving": m.live.id}, nil
}

func (m *manager) shutdown() {
	// The orchestrator must never apply an external kill deadline during a
	// release. This is the operator shutdown path, not how a worker is retired.
	workers := []*worker{m.live, m.prior, m.retiring}
	for _, w := range workers {
		if w != nil {
			w.stop()
		}
	}
	for _, w := range workers {
		if w != nil {
			<-w.done
		}
	}
}

func serve() error {
	if os.Getenv("GAVIN_MANAGED_RELEASE") != "1" {
		return errors.New("managed release is not enabled")
	}
	if err := os.MkdirAll("/app/data/.release", 0700); err != nil {
		return err
	}
	rec, err := load(stateFile)
	if err != nil {
		return err
	}
	if _, err = os.Stat(releaseDir); err != nil {
		return err
	}
	baseline, err := metadata(app)
	if err != nil {
		return err
	}
	host, port := os.Getenv("SERVER_HOST"), os.Getenv("SERVER_PORT")
	if host == "" {
		host = "0.0.0.0"
	}
	if port == "" {
		port = "8080"
	}
	ln, err := net.Listen("tcp", net.JoinHostPort(host, port))
	if err != nil {
		return err
	}
	tcp, ok := ln.(*net.TCPListener)
	if !ok {
		_ = ln.Close()
		return errors.New("release manager requires a TCP listener")
	}
	fd, err := tcp.File()
	_ = ln.Close()
	if err != nil {
		return err
	}
	defer func() { _ = fd.Close() }()
	dir, err := os.MkdirTemp("/tmp", "gavin-workers-")
	if err != nil {
		return err
	}
	defer func() {
		if err := os.RemoveAll(dir); err != nil {
			log.Printf("worker socket directory cleanup failed: %v", err)
		}
	}()
	// The descriptor is held across worker exits. During a handoff the kernel
	// queues new connections until the admitted generation begins accepting.
	m := manager{fd: fd, stable: rec, dir: dir, schema: baseline.Schema}
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(quit)
	m.live, err = m.prepare(request{ID: rec.Active}, false)
	if err != nil {
		return err
	}
	defer m.shutdown()
	if err = m.live.startServing(); err != nil {
		return err
	}
	if fi, e := os.Lstat(managerSocket); e == nil {
		if fi.Mode()&os.ModeSocket == 0 {
			return errors.New("control path occupied")
		}
		if e = os.Remove(managerSocket); e != nil {
			return e
		}
	}
	sock, err := net.Listen("unix", managerSocket)
	if err != nil {
		return err
	}
	defer func() { _ = sock.Close() }()
	if err = os.Chmod(managerSocket, 0600); err != nil {
		return err
	}
	var lock sync.Mutex
	control := &http.Server{ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, IdleTimeout: 5 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		var req request
		if r.URL.Path != "/status" && (r.Method != "POST" || json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req) != nil) {
			http.Error(w, "invalid command", http.StatusBadRequest)
			return
		}
		if !lock.TryLock() {
			http.Error(w, "manager busy", http.StatusConflict)
			return
		}
		defer lock.Unlock()
		reply, e := m.command(r.URL.Path, req)
		if e != nil {
			w.WriteHeader(http.StatusConflict)
			if reply == nil {
				reply = map[string]string{"error": e.Error()}
			}
		}
		_ = json.NewEncoder(w).Encode(reply)
	})}
	go func() {
		if e := control.Serve(sock); e != nil && e != http.ErrServerClosed {
			log.Printf("release socket stopped: %v", e)
		}
	}()
	defer func() { _ = control.Close() }()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-quit:
			lock.Lock()
			return nil
		case <-tick.C:
			if !lock.TryLock() {
				continue
			}
			err = m.tick()
			lock.Unlock()
			if err != nil {
				return err
			}
		}
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New("use serve, status, reload, begin ID VERSION COMMIT, confirm ID, abort or rollback")
	}
	var req request
	switch args[0] {
	case "serve":
		return serve()
	case "begin":
		if len(args) != 4 {
			return errors.New("expected begin ID VERSION COMMIT")
		}
		req = request{args[1], args[2], args[3]}
	case "confirm":
		if len(args) != 2 {
			return errors.New("expected confirm ID")
		}
		req.ID = args[1]
	case "status", "reload", "abort", "rollback":
		if len(args) != 1 {
			return errors.New("unexpected arguments")
		}
	default:
		return errors.New("unknown action")
	}
	data, e := unix(managerSocket, args[0], req, 5*time.Minute)
	if len(data) > 0 {
		fmt.Println(string(data))
	}
	return e
}

func main() {
	if e := run(os.Args[1:]); e != nil {
		log.Fatal(e)
	}
}
