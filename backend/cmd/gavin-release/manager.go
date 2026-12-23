package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/livehandoff"
	"github.com/Wei-Shaw/sub2api/internal/release"
)

type record struct {
	Active   string `json:"active"`
	Previous string `json:"previous,omitempty"`
}

func load(path string) (record, error) {
	var r record
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return record{Active: base}, nil
	}
	if err != nil {
		return r, err
	}
	if err = json.Unmarshal(data, &r); err != nil {
		return r, err
	}
	if r.Active == "" {
		return r, errors.New("empty active release")
	}
	return r, nil
}

func (r record) save(path string) error {
	dir := filepath.Dir(path)
	f, e := os.CreateTemp(dir, ".current-")
	if e != nil {
		return e
	}
	defer func() {
		if err := os.Remove(f.Name()); err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Printf("release state temporary file cleanup failed: %v", err)
		}
	}()
	if e = json.NewEncoder(f).Encode(r); e == nil {
		e = f.Sync()
	}
	closeErr := f.Close()
	if e != nil {
		return e
	}
	if closeErr != nil {
		return closeErr
	}
	if e = os.Rename(f.Name(), path); e != nil {
		return e
	}
	d, err := os.Open(dir)
	if err == nil {
		defer func() { _ = d.Close() }()
		err = d.Sync()
	}
	if err != nil {
		log.Printf("release committed but directory sync failed: %v", err)
	}
	return nil
}

type manager struct {
	fd                    *os.File
	dir                   string
	schema                string
	stable                record
	live, prior, retiring *worker
	expires               time.Time
	undo                  bool
}

type request struct {
	ID      string `json:"id"`
	Version string `json:"version"`
	Commit  string `json:"commit"`
}

func (m *manager) prepare(req request, standby bool) (*worker, error) {
	path, err := binaryPath(req.ID)
	if err != nil {
		return nil, err
	}
	meta, err := metadata(path)
	if err != nil {
		return nil, err
	}
	if meta.Schema != m.schema {
		return nil, errors.New("SQL migration set changed: separate migration release required")
	}
	if req.Version != "" && (req.Version != meta.Version || req.Commit != meta.Commit) {
		return nil, errors.New("image version or commit mismatch")
	}
	w, err := spawn(m.fd, m.dir, path, req.ID, meta, standby)
	if err != nil {
		return nil, err
	}
	s, err := w.wait(90*time.Second, func(s release.Status) bool { return s.Probe != "" && (standby || s.PilotReady) })
	if err == nil && (s.Listening || s.Draining != standby || s.PilotSuspended != standby || s.Quiesced != standby) {
		err = errors.New("worker started outside expected gate")
	}
	if err == nil {
		err = w.healthy(s)
	}
	if err != nil {
		w.stop()
		return nil, err
	}
	return w, nil
}

func quiet(s release.Status) bool {
	return s.Active == 0 && s.Busy == 0 && s.Hijacked == 0 && s.BackgroundActive == 0 && s.BillingPending == 0
}

// Freeze intake. With a singleton Pilot the existing generation must keep
// serving until it becomes idle naturally. Never close streams to force this.
// Without the singleton, existing connections can drain alongside the new worker.
func freeze(w *worker, exclusive bool, wait time.Duration) error {
	if w.dead() {
		return nil
	}
	if _, err := w.act("quiesce"); err != nil {
		return err
	}
	_, err := w.wait(wait, func(s release.Status) bool {
		return s.Quiesced && s.BackgroundActive == 0 && (!exclusive || quiet(s))
	})
	if err != nil {
		return err
	}
	if _, err = w.act("pause"); err != nil {
		return err
	}
	if !exclusive {
		return nil
	}
	return seal(w)
}

// Recheck after accept() acknowledged the pause. A late request aborts a
// singleton handoff, leaving the existing owner intact.
func seal(w *worker) error {
	s, err := w.act("status")
	if err != nil {
		return err
	}
	if quiet(s) && !s.Listening && s.Established != 0 {
		s, err = w.wait(250*time.Millisecond, func(s release.Status) bool { return !quiet(s) || s.Established == 0 })
		if err != nil {
			return err
		}
	}
	if !quiet(s) || s.Established != 0 || s.Listening || !s.Quiesced {
		return errors.New("worker still busy")
	}
	if !s.Draining {
		s, err = w.act("drain")
		if err != nil {
			return err
		}
	}
	if !s.Drained {
		return errors.New("accounting pending")
	}
	if !s.PilotSuspended {
		_, err = w.act("release-pilot")
	}
	return err
}

// Recover failed admission before returning to the publisher. A timeout is
// ambiguous: the target could already be serving. Keep it alive until drained.
func (m *manager) transfer(from, to *worker, limit time.Duration) error {
	target, err := to.act("status")
	if err != nil {
		return err
	}
	if err = to.healthy(target); err != nil {
		return err
	}
	if !from.dead() {
		s, e := from.act("status")
		if e != nil {
			return e
		}
		if s.PilotRequired != target.PilotRequired || s.PilotMode != target.PilotMode {
			return errors.New("pilot ownership mode changed")
		}
		if e = freeze(from, s.PilotRequired, limit); e != nil {
			if !from.dead() {
				if re := from.startServing(); re != nil {
					return fmt.Errorf("could not resume current generation: %w", re)
				}
			}
			return e
		}
	}
	if err = to.startServing(); err != nil {
		if !to.dead() {
			if e := freeze(to, target.PilotRequired, 2*time.Second); e != nil && !to.dead() {
				return fmt.Errorf("target admission uncertain: %w", e)
			}
		}
		if !from.dead() {
			if e := from.startServing(); e != nil {
				return fmt.Errorf("failed to resume previous generation: %w", e)
			}
		}
		return err
	}
	return nil
}

func (m *manager) begin(req request) error {
	if m.prior != nil || m.retiring != nil {
		return errors.New("pending release or drain")
	}
	if req.ID == m.live.id {
		return errors.New("release already live")
	}
	if req.ID != m.stable.Previous && (!sha.MatchString(req.ID) || req.Version == "" || req.Commit == "") {
		return errors.New("expected release identity required")
	}
	w, e := m.prepare(req, true)
	if e != nil {
		return e
	}
	old := m.live
	before, e1 := old.act("status")
	after, e2 := w.act("status")
	if e1 != nil || e2 != nil || !before.Listening || !before.PilotReady || before.PilotRequired != after.PilotRequired || before.PilotMode != after.PilotMode {
		w.stop()
		return errors.New("incompatible or unavailable scheduling owner")
	}
	m.live, m.prior = w, old
	if e = m.transfer(old, w, 45*time.Second); e != nil {
		m.undo = true
		if re := m.abort(); re != nil {
			log.Printf("release recovery pending: %v", re)
		}
		return e
	}
	m.expires = time.Now().Add(3 * time.Minute)
	return nil
}

func (m *manager) abort() error {
	if m.prior == nil {
		return nil
	}
	m.undo = true
	if m.prior.dead() {
		w, e := m.prepare(request{ID: m.stable.Active}, true)
		if e != nil {
			return e
		}
		m.prior = w
	}
	previous, pe := m.prior.act("status")
	candidate, ce := m.live.act("status")
	// Pre-admission failure: the original process may never have relinquished ownership.
	untouched := pe == nil && previous.Listening && !previous.Draining && !previous.Quiesced && previous.PilotReady &&
		(m.live.dead() || (ce == nil && !candidate.Listening && candidate.Draining && candidate.PilotSuspended))
	if !untouched {
		if err := m.transfer(m.live, m.prior, 2*time.Second); err != nil {
			return err
		}
	}
	m.live, m.retiring, m.prior = m.prior, m.live, nil
	m.undo = false
	m.reap()
	log.Printf("rollback to %s", m.live.id)
	return nil
}

func (m *manager) check() error {
	s, e := m.live.act("status")
	if e != nil {
		return e
	}
	if !s.Listening || s.Draining || s.Quiesced || !s.PilotReady || s.PilotSuspended {
		return errors.New("worker not ready for traffic")
	}
	return m.live.healthy(s)
}

func (m *manager) confirm(id string) error {
	if m.prior == nil || m.undo || time.Now().After(m.expires) || id != m.live.id {
		return errors.New("no matching trial")
	}
	if e := m.check(); e != nil {
		return e
	}
	r := record{m.live.id, m.stable.Active}
	if e := r.save(stateFile); e != nil {
		return e
	}
	m.stable, m.retiring, m.prior = r, m.prior, nil
	m.reap()
	log.Printf("committed %s", id)
	return nil
}

func (m *manager) reap() {
	w := m.retiring
	if w == nil {
		return
	}
	if w.dead() {
		m.retiring = nil
		return
	}
	if seal(w) == nil {
		w.stop()
	}
}

func (m *manager) tick() error {
	m.reap()
	if m.prior != nil {
		if m.undo || time.Now().After(m.expires) || m.check() != nil {
			if e := m.abort(); e != nil {
				log.Printf("waiting for safe rollback: %v", e)
			}
		}
	} else if m.live.dead() {
		// Do not exit PID 1 while a previous worker still owns active streams.
		if m.retiring != nil {
			w, e := m.prepare(request{ID: m.stable.Active}, true)
			if e != nil {
				log.Printf("restart pending: %v", e)
				return nil
			}
			if e = w.startServing(); e != nil {
				w.stop()
				return nil
			}
			m.live = w
		} else {
			return errors.New("confirmed worker exited")
		}
	}
	return nil
}

func (m *manager) status() (any, error) {
	s, err := m.live.act("status")
	if err != nil {
		return nil, err
	}
	return struct {
		record
		Serving    string               `json:"serving"`
		Pending    bool                 `json:"pending"`
		Recovering bool                 `json:"recovering"`
		Retiring   bool                 `json:"retiring"`
		Worker     release.Status       `json:"worker"`
		Metadata   livehandoff.Manifest `json:"metadata"`
	}{m.stable, m.live.id, m.prior != nil, m.undo, m.retiring != nil, s, m.live.meta}, nil
}
