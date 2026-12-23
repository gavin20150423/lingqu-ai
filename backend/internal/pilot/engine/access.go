package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	httpapi "github.com/Wei-Shaw/sub2api/internal/pilot/http"
	pilotsync "github.com/Wei-Shaw/sub2api/internal/pilot/sync"
)

// A per-request context value prevents a simulation from changing a global
// dispatch switch or leaking its override into concurrent admin reads.
type trialKey struct{}
type trialSnapshot struct{ *pilotsync.SnapshotCache }

func (s trialSnapshot) Snapshot(ctx context.Context, q httpapi.SnapshotQuery) (httpapi.ChannelSnapshot, error) {
	snap, err := s.SnapshotCache.Snapshot(ctx, q)
	if ctx.Value(trialKey{}) == true {
		snap.DispatchDisabled = false
	}
	return snap, err
}

type offlineNotifier struct{}

func (offlineNotifier) Send(context.Context, httpapi.NotificationConfigDTO, httpapi.NotificationMessage) error {
	return errors.New("notifications disabled in isolated preview")
}

type access struct{ dispatch, isolated, external, reports bool }

func handlerAccess(cfg Config) access {
	return access{
		dispatch: cfg.Dispatch,
		isolated: cfg.Isolated,
		external: !cfg.Isolated && cfg.ManualChecks,
		reports:  !cfg.Isolated && cfg.UpstreamReports,
	}
}

// Keep this second authorization boundary independent of Gin. Even internal
// transports cannot start the legacy bulk reprice tasks or issue live checks
// with an offline configuration. No catch-all admin or dispatch proxy.
func guard(a access, server http.Handler) http.Handler {
	mux := http.NewServeMux()
	add := func(patterns ...string) {
		for _, p := range patterns {
			mux.Handle(p, server)
		}
	}
	add("GET /healthz", "GET /readyz", "GET /build-info")
	if a.dispatch {
		add("GET /v1/dispatch/runtime-config", "POST /v1/dispatch/release-lease",
			"POST /v1/dispatch/report-success", "POST /v1/dispatch/report-failure")
		mux.HandleFunc("POST /v1/dispatch/select", func(w http.ResponseWriter, r *http.Request) {
			if a.isolated && r.Header.Get("X-SubPilot-Isolated-Trial") == "1" {
				r = r.WithContext(context.WithValue(r.Context(), trialKey{}, true))
			}
			server.ServeHTTP(w, r)
		})
	}
	add("GET /v1/admin/dashboard", "GET /v1/admin/dashboard/summary",
		"GET /v1/admin/dashboard/groups/{group_id}/timelines", "GET /v1/admin/dashboard/channels/{account_id}/cache-metrics",
		"GET /v1/admin/dispatch-records", "GET /v1/admin/runtime/config", "PUT /v1/admin/runtime/config",
		"GET /v1/admin/system/diagnostics", "GET /v1/admin/snapshot/status",
		"GET /v1/admin/groups/{group_id}/config", "GET /v1/admin/groups/{group_id}/candidates", "PUT /v1/admin/groups/{group_id}/config",
		"GET /v1/admin/channels/{account_id}/config",
		"GET /v1/admin/channel-balances/overview", "PUT /v1/admin/channel-balances/settings",
		"POST /v1/admin/channel-balances/accounts", "PUT /v1/admin/channel-balances/accounts/{id}", "DELETE /v1/admin/channel-balances/accounts/{id}",
		"GET /v1/admin/cost-management/overview", "GET /v1/admin/cost-management/history", "GET /v1/admin/video-price-monitor/overview",
		"GET /v1/admin/notification/config", "PUT /v1/admin/notification/config", "GET /v1/admin/price-review")
	// Account and group membership writes go through host-side transactions.
	if a.reports {
		add("GET /v1/admin/daily-profit/overview", "GET /v1/admin/daily-profit/trend")
	}
	if a.external {
		add("POST /v1/admin/channels/{account_id}/probe",
			"POST /v1/admin/channel-balances/accounts/{id}/refresh", "POST /v1/admin/channel-balances/accounts/refresh",
			"POST /v1/admin/notification/test", "POST /v1/admin/price-review")
	} else {
		mux.HandleFunc("POST /v1/admin/price-review", func(w http.ResponseWriter, r *http.Request) {
			var op struct {
				Action string `json:"action"`
			}
			body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
			if err != nil || json.Unmarshal(body, &op) != nil {
				http.Error(w, "invalid price review", http.StatusBadRequest)
				return
			}
			switch op.Action {
			case "propose", "approve", "reject", "settings":
				r.Body = io.NopCloser(bytes.NewReader(body))
				server.ServeHTTP(w, r)
			default:
				http.Error(w, "external price checks disabled", http.StatusForbidden)
			}
		})
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawPath != "" || strings.ContainsAny(r.URL.Path, "\\%") {
			http.NotFound(w, r)
			return
		}
		mux.ServeHTTP(w, r)
	})
}
