package engine

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	httpapi "github.com/Wei-Shaw/sub2api/internal/pilot/http"
	"github.com/Wei-Shaw/sub2api/internal/pilot/probe"
)

func TestIsolatedAccess(t *testing.T) {
	isolated := Config{Isolated: true, Dispatch: true, ManualChecks: true, Background: true, UpstreamReports: true}
	cases := []struct {
		cfg                Config
		method, path, body string
		allowed, trial     bool
	}{
		{isolated, "POST", "/v1/dispatch/select", "{}", true, true},
		{isolated, "GET", "/v1/admin/dashboard", "", true, false},
		{isolated, "PUT", "/v1/admin/channels/4/config", "{}", false, false},
		{isolated, "PUT", "/v1/admin/channels/4/dynamic-group", "{}", false, false},
		{isolated, "GET", "/v1/admin/price-review", "", true, false},
		{isolated, "POST", "/v1/admin/price-review", `{"action":"propose"}`, true, false},
		{isolated, "POST", "/v1/admin/price-review", `{"action":"approve"}`, true, false},
		{isolated, "POST", "/v1/admin/price-review", `{"action":"reject"}`, true, false},
		{isolated, "POST", "/v1/admin/price-review", `{"action":"settings"}`, true, false},
		{isolated, "POST", "/v1/admin/price-review", `{"action":"scan"}`, false, false},
		{isolated, "POST", "/v1/admin/price-review", `{"action":"approve"}{"action":"scan"}`, false, false},
		{isolated, "POST", "/v1/admin/channels/7/probe", "{}", false, false},
		{isolated, "PUT", "/v1/admin/channels/7/subscription", "{}", false, false},
		{isolated, "POST", "/v1/admin/channels/7/subscription/refresh", "{}", false, false},
		{isolated, "POST", "/v1/admin/channel-balances/accounts/refresh", "{}", false, false},
		{isolated, "GET", "/v1/admin/daily-profit/overview", "", false, false},
		{isolated, "POST", "/v1/admin/notification/test", "{}", false, false},
		{Config{}, "PUT", "/v1/admin/channels/7/dynamic-group", "{}", false, false},
		{Config{}, "PUT", "/v1/admin/channels/7/scheduling", "{}", false, false},
		{Config{}, "POST", "/v1/admin/groups", "{}", false, false},
		{Config{}, "PUT", "/v1/admin/groups/7/dynamic", "{}", false, false},
		{Config{AllowMembership: true}, "PUT", "/v1/admin/groups/7/dynamic", "{}", false, false},
		{Config{AllowMembership: true}, "POST", "/v1/admin/groups", "{}", false, false},
		{Config{AllowMembership: true}, "PUT", "/v1/admin/channels/7/scheduling", "{}", false, false},
		{Config{AllowMembership: true}, "PUT", "/v1/admin/channels/7/dynamic-group", "{}", false, false},
		{Config{AllowMembership: true}, "PUT", "/v1/admin/channels/7/config", "{}", false, false},
		{Config{}, "POST", "/v1/dispatch/select", "{}", false, false},
		{Config{Dispatch: true}, "POST", "/v1/dispatch/select", "{}", true, false},
		{Config{ManualChecks: true}, "POST", "/v1/admin/channels/7/probe", "{}", true, false},
		{Config{ManualChecks: true}, "POST", "/v1/admin/channels/7/iq-test", "{}", false, false},
		{Config{ManualChecks: true}, "POST", "/v1/admin/price-review", `{"action":"scan"}`, true, false},
		{Config{ManualChecks: true}, "PUT", "/v1/admin/cost-management/settings", "{}", false, false},
		{Config{ManualChecks: true}, "PUT", "/v1/admin/video-price-monitor/settings", "{}", false, false},
	}
	for _, c := range cases {
		called := false
		target := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			called = true
			if trial := r.Context().Value(trialKey{}) == true; trial != c.trial {
				t.Errorf("trial override for %s = %t", c.path, trial)
			}
			if body, err := io.ReadAll(r.Body); err != nil || string(body) != c.body {
				t.Errorf("body changed for %s", c.path)
			}
			w.WriteHeader(http.StatusNoContent)
		})
		r := httptest.NewRequest(c.method, c.path, strings.NewReader(c.body))
		r.Header.Set("X-SubPilot-Isolated-Trial", "1")
		w := httptest.NewRecorder()
		guard(handlerAccess(c.cfg), target).ServeHTTP(w, r)
		if called != c.allowed || (!called && w.Code < 400) {
			t.Errorf("unexpected access %s %s %s, status %d", c.method, c.path, c.body, w.Code)
		}
	}
}

type recordingProbe func(context.Context, probe.Result) error

func (fn recordingProbe) RecordProbeResult(ctx context.Context, r probe.Result) error {
	return fn(ctx, r)
}

func TestProbeEvidenceFollowsCommitOncePerAccount(t *testing.T) {
	rows, updates := 0, 0
	o := probeObserver{
		recorder: recordingProbe(func(_ context.Context, r probe.Result) error {
			if r.GroupID == "failed" {
				return errors.New("write failed")
			}
			rows++
			return nil
		}),
		observe: func(id string, ok bool, status int, typ, msg string) {
			updates++
			if rows < updates || !ok || status != 200 || id == "" {
				t.Error("probe evidence invalid or premature")
			}
		},
	}
	for _, r := range []probe.Result{
		{AccountID: "a", GroupID: "failed"},
		{AccountID: "a", GroupID: "1", Success: true, StatusCode: 200},
		{AccountID: "a", GroupID: "2", Success: true, StatusCode: 200},
		{AccountID: "b", GroupID: "1", Success: true, StatusCode: 200},
	} {
		if err := o.RecordProbeResult(context.Background(), r); (err != nil) != (r.GroupID == "failed") {
			t.Fatal("wrong write result")
		}
	}
	if rows != 3 || updates != 2 {
		t.Errorf("committed %d rows, applied %d health updates", rows, updates)
	}
}

func TestCloseCancelsAndDrainsRequests(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	entered := make(chan struct{})
	finished := make(chan struct{})
	e := &Engine{ctx: ctx, cancel: cancel, server: httpapi.NewServer(httpapi.ServerConfig{})}
	e.handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		<-r.Context().Done()
		close(finished)
	})
	h := e.Handler()
	go h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/healthz", nil))
	<-entered
	stopped := make(chan struct{})
	go func() { e.Close(); close(stopped) }()
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("Close did not finish")
	}
	select {
	case <-finished:
	default:
		t.Fatal("Close returned before the active request finished")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/healthz", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("new request admitted after Close, status %d", w.Code)
	}
	if !errors.Is(e.Refresh(context.Background()), context.Canceled) {
		t.Fatal("refresh admitted after Close")
	}
	e.Close()
}
