package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pilot/runtime"
)

func TestDailyProfitOverviewRequiresAdminToken(t *testing.T) {
	api := NewServer(ServerConfig{
		AdminToken:       "secret-token",
		Runtime:          runtime.NewMemoryStore(),
		SnapshotProvider: staticSnapshot{},
		EventSink:        &recordingSink{},
		AdminStore:       &recordingAdminStore{},
	})

	resp := httptest.NewRecorder()
	api.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/v1/admin/daily-profit/overview", nil))

	if resp.Code != http.StatusUnauthorized {
		t.Fatalf("status without token = %d", resp.Code)
	}
}

func TestDailyProfitCacheSeparatesSummaryAndExpiresEntries(t *testing.T) {
	cache := newDailyProfitCache()
	now := time.Date(2026, 8, 16, 12, 0, 0, 0, time.UTC)
	full := DailyProfitOverviewDTO{Date: "2026-08-16", Complete: true}
	summary := DailyProfitOverviewDTO{Date: "2026-08-16", Complete: false}
	cache.put(full.Date, false, full, now)
	cache.put(summary.Date, true, summary, now)
	if got, ok := cache.get(full.Date, false, now.Add(time.Second)); !ok || got.Complete != full.Complete {
		t.Fatalf("full cache hit=%+v ok=%v", got, ok)
	}
	if got, ok := cache.get(summary.Date, true, now.Add(time.Second)); !ok || got.Complete != summary.Complete {
		t.Fatalf("summary cache hit=%+v ok=%v", got, ok)
	}
	if _, ok := cache.get(full.Date, false, now.Add(dailyProfitCacheTTL)); ok {
		t.Fatal("cache entry should expire at TTL boundary")
	}
	if got, ok := cache.getStale(full.Date, false, now.Add(dailyProfitCacheTTL)); !ok || got.Date != full.Date {
		t.Fatalf("expired fresh entry should remain available during stale window: %+v, %v", got, ok)
	}
	if _, ok := cache.getStale(full.Date, false, now.Add(dailyProfitStaleTTL)); ok {
		t.Fatal("stale cache entry should expire at stale TTL boundary")
	}
}

type blockingDailyProfitStore struct {
	AdminStore
	started chan struct{}
	release chan struct{}
	calls   atomic.Int32
}

func (s *blockingDailyProfitStore) DailyProfitIncome(ctx context.Context, _ DailyProfitQueryDTO) (DailyProfitIncomeDTO, error) {
	s.calls.Add(1)
	select {
	case s.started <- struct{}{}:
	default:
	}
	select {
	case <-s.release:
		return DailyProfitIncomeDTO{
			NewAPI:        DailyProfitIncomeSourceDTO{Name: "NewAPI", Status: "ok"},
			Sub2APIDirect: DailyProfitIncomeSourceDTO{Name: "Sub2API 直连下游", Status: "ok"},
		}, nil
	case <-ctx.Done():
		return DailyProfitIncomeDTO{}, ctx.Err()
	}
}

func TestDailyProfitOverviewAggregatesAsynchronouslyAndCoalescesColdRequests(t *testing.T) {
	store := &blockingDailyProfitStore{
		AdminStore: &recordingAdminStore{},
		started:    make(chan struct{}, 1),
		release:    make(chan struct{}),
	}
	api := NewServer(ServerConfig{AdminToken: "secret-token", AdminStore: store})
	path := "/v1/admin/daily-profit/overview?date=2026-08-16"

	first := authed(api, http.MethodGet, path, "")
	if first.Code != http.StatusAccepted || first.Header().Get("Retry-After") != "2" {
		t.Fatalf("cold response = %d retry=%q body=%s", first.Code, first.Header().Get("Retry-After"), first.Body.String())
	}
	select {
	case <-store.started:
	case <-time.After(time.Second):
		t.Fatal("background aggregation did not start")
	}

	second := authed(api, http.MethodGet, path, "")
	if second.Code != http.StatusAccepted {
		t.Fatalf("coalesced response = %d body=%s", second.Code, second.Body.String())
	}
	if calls := store.calls.Load(); calls != 1 {
		t.Fatalf("daily profit calls = %d, want one in-flight aggregation", calls)
	}

	close(store.release)
	ready := awaitDailyProfit(t, api, path)
	if ready.Code != http.StatusOK {
		t.Fatalf("ready response = %d body=%s", ready.Code, ready.Body.String())
	}
}

func awaitDailyProfit(t *testing.T, api http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		resp := authed(api, http.MethodGet, path, "")
		if resp.Code != http.StatusAccepted {
			return resp
		}
		if time.Now().After(deadline) {
			t.Fatalf("daily profit aggregation timed out: %s", resp.Body.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestDailyProfitOverviewUsesActualUpstreamUsageCost(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/auth/login":
			writeJSON(w, http.StatusOK, map[string]any{
				"success": true,
				"data":    map[string]any{"access_token": "upstream-token"},
			})
		case "/api/v1/usage/stats":
			if got := r.Header.Get("Authorization"); got != "Bearer upstream-token" {
				t.Fatalf("Authorization = %q", got)
			}
			if got := r.URL.Query().Get("start_date"); got != "2026-07-02" {
				t.Fatalf("start_date = %q", got)
			}
			if got := r.URL.Query().Get("timezone"); got != "Asia/Shanghai" {
				t.Fatalf("timezone = %q", got)
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"success": true,
				"data": map[string]any{
					"total_requests":    14454,
					"total_cost":        622.72891665,
					"total_actual_cost": 42.9524462529,
					"total_tokens":      484071490,
				},
			})
		default:
			t.Fatalf("unexpected upstream path %s", r.URL.Path)
		}
	}))
	defer upstream.Close()

	store := &recordingAdminStore{
		dailyProfitIncome: DailyProfitIncomeDTO{
			NewAPI: DailyProfitIncomeSourceDTO{
				Name:     "NewAPI",
				Status:   "ok",
				Amount:   65.0511,
				Requests: 6500,
				Tokens:   120000,
			},
			Sub2APIDirect: DailyProfitIncomeSourceDTO{
				Name:     "Sub2API 直连下游",
				Status:   "ok",
				Amount:   1.2505,
				Requests: 88,
				Tokens:   9000,
			},
		},
		balanceAccount: ChannelBalanceAccountDTO{
			ID:                 6,
			Name:               "启元AI",
			Type:               "sub2api",
			BaseURL:            upstream.URL,
			Sub2APIEmail:       "ops@example.com",
			Sub2APIPassword:    "secret",
			RechargeMultiplier: 0.1,
			Enabled:            true,
		},
	}
	api := NewServer(ServerConfig{
		AdminToken:       "secret-token",
		Runtime:          runtime.NewMemoryStore(),
		SnapshotProvider: staticSnapshot{},
		EventSink:        &recordingSink{},
		AdminStore:       store,
	})

	resp := awaitDailyProfit(t, api, "/v1/admin/daily-profit/overview?date=2026-07-02")
	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", resp.Code, resp.Body.String())
	}

	var overview DailyProfitOverviewDTO
	if err := json.Unmarshal(resp.Body.Bytes(), &overview); err != nil {
		t.Fatalf("decode overview: %v", err)
	}
	if !overview.Complete {
		t.Fatalf("overview should be complete: %+v", overview)
	}
	if overview.Date != "2026-07-02" || overview.Timezone != "Asia/Shanghai" {
		t.Fatalf("date/timezone = %s %s", overview.Date, overview.Timezone)
	}
	if overview.Summary.NewAPIIncome != 65.0511 || overview.Summary.Sub2APIDirectIncome != 1.2505 {
		t.Fatalf("income summary = %+v", overview.Summary)
	}
	if overview.Summary.UpstreamCost != 4.2952 {
		t.Fatalf("upstream cost = %.4f, want total_actual_cost*recharge_multiplier rounded", overview.Summary.UpstreamCost)
	}
	if overview.Summary.Profit != 62.0064 {
		t.Fatalf("profit = %.4f", overview.Summary.Profit)
	}
	if len(overview.UpstreamCosts) != 1 || overview.UpstreamCosts[0].StandardCost != 622.72891665 {
		t.Fatalf("upstream costs = %+v", overview.UpstreamCosts)
	}
	if overview.Warnings == nil {
		t.Fatalf("warnings should be an empty array instead of null: %+v", overview)
	}
	if len(overview.Warnings) != 0 {
		t.Fatalf("warnings should be empty: %+v", overview.Warnings)
	}
}

func TestDailyProfitOverviewUsesNewAPIUsageCost(t *testing.T) {
	var statCalled bool
	var logsCalled bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer newapi-access-token" {
			t.Fatalf("Authorization = %q", got)
		}
		if r.URL.Path != "/api/status" {
			if got := r.Header.Get("New-Api-User"); got != "1487" {
				t.Fatalf("New-Api-User = %q", got)
			}
		}
		switch r.URL.Path {
		case "/api/status":
			writeJSON(w, http.StatusOK, map[string]any{
				"success": true,
				"data":    map[string]any{"quota_per_unit": 500000},
			})
		case "/api/log/self/stat":
			statCalled = true
			if got := r.URL.Query().Get("type"); got != "2" {
				t.Fatalf("stat type = %q", got)
			}
			if got := r.URL.Query().Get("start_timestamp"); got != "1782921600" {
				t.Fatalf("stat start_timestamp = %q", got)
			}
			if got := r.URL.Query().Get("end_timestamp"); got != "1783007999" {
				t.Fatalf("stat end_timestamp = %q", got)
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"success": true,
				"data": map[string]any{
					"quota": 250000,
					"rpm":   0,
					"tpm":   0,
				},
			})
		case "/api/log/self":
			logsCalled = true
			if got := r.URL.Query().Get("p"); got != "1" {
				t.Fatalf("logs page = %q", got)
			}
			if got := r.URL.Query().Get("page_size"); got != "100" {
				t.Fatalf("logs page_size = %q", got)
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"success": true,
				"data": map[string]any{
					"total": 2,
					"items": []map[string]any{
						{"prompt_tokens": 10, "completion_tokens": 20},
						{"prompt_tokens": 30, "completion_tokens": 40},
					},
				},
			})
		default:
			t.Fatalf("unexpected upstream path %s", r.URL.Path)
		}
	}))
	defer upstream.Close()

	store := &recordingAdminStore{
		dailyProfitIncome: DailyProfitIncomeDTO{
			NewAPI:        DailyProfitIncomeSourceDTO{Name: "NewAPI", Status: "ok", Amount: 10},
			Sub2APIDirect: DailyProfitIncomeSourceDTO{Name: "Sub2API 直连下游", Status: "ok"},
		},
		balanceAccount: ChannelBalanceAccountDTO{
			ID:                 11,
			Name:               "一二",
			Type:               "newapi",
			BaseURL:            upstream.URL,
			Key:                "newapi-access-token",
			UpstreamUserID:     1487,
			RechargeMultiplier: 0.1,
			Enabled:            true,
		},
	}
	api := NewServer(ServerConfig{
		AdminToken:       "secret-token",
		Runtime:          runtime.NewMemoryStore(),
		SnapshotProvider: staticSnapshot{},
		EventSink:        &recordingSink{},
		AdminStore:       store,
	})

	resp := awaitDailyProfit(t, api, "/v1/admin/daily-profit/overview?date=2026-07-02")
	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", resp.Code, resp.Body.String())
	}

	var overview DailyProfitOverviewDTO
	if err := json.Unmarshal(resp.Body.Bytes(), &overview); err != nil {
		t.Fatalf("decode overview: %v", err)
	}
	if !statCalled || !logsCalled {
		t.Fatalf("newapi usage endpoints called stat=%v logs=%v", statCalled, logsCalled)
	}
	if !overview.Complete {
		t.Fatalf("overview should be complete: %+v", overview)
	}
	if len(overview.UpstreamCosts) != 1 || overview.UpstreamCosts[0].Status != "ok" {
		t.Fatalf("upstream costs = %+v", overview.UpstreamCosts)
	}
	if overview.UpstreamCosts[0].ActualCost != 0.5 || overview.UpstreamCosts[0].ConvertedCost != 0.05 {
		t.Fatalf("newapi cost = %+v", overview.UpstreamCosts[0])
	}
	if overview.UpstreamCosts[0].Requests != 2 || overview.UpstreamCosts[0].Tokens != 100 {
		t.Fatalf("newapi usage = %+v", overview.UpstreamCosts[0])
	}
	if overview.Summary.UpstreamCost != 0.05 || overview.Summary.UpstreamRequests != 2 || overview.Summary.UpstreamTokens != 100 {
		t.Fatalf("summary = %+v", overview.Summary)
	}
}

func TestDailyProfitTrendReturnsRecentSevenDays(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/auth/login":
			writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": map[string]any{"access_token": "upstream-token"}})
		case "/api/v1/usage/stats":
			day, err := strconv.Atoi(strings.TrimPrefix(r.URL.Query().Get("start_date"), "2026-07-"))
			if err != nil {
				t.Fatalf("unexpected date query %q", r.URL.Query().Get("start_date"))
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"success": true,
				"data": map[string]any{
					"total_requests":    day,
					"total_actual_cost": float64(day),
					"total_tokens":      day * 100,
				},
			})
		default:
			t.Fatalf("unexpected upstream path %s", r.URL.Path)
		}
	}))
	defer upstream.Close()

	store := &recordingAdminStore{
		dailyProfitIncome: DailyProfitIncomeDTO{
			NewAPI:        DailyProfitIncomeSourceDTO{Name: "NewAPI", Status: "ok", Amount: 20},
			Sub2APIDirect: DailyProfitIncomeSourceDTO{Name: "Sub2API 直连下游", Status: "ok", Amount: 5},
		},
		balanceAccount: ChannelBalanceAccountDTO{
			ID:                 6,
			Name:               "启元AI",
			Type:               "sub2api",
			BaseURL:            upstream.URL,
			Sub2APIEmail:       "ops@example.com",
			Sub2APIPassword:    "secret",
			RechargeMultiplier: 0.1,
			Enabled:            true,
		},
	}
	api := NewServer(ServerConfig{
		AdminToken:       "secret-token",
		Runtime:          runtime.NewMemoryStore(),
		SnapshotProvider: staticSnapshot{},
		EventSink:        &recordingSink{},
		AdminStore:       store,
	})

	resp := awaitDailyProfit(t, api, "/v1/admin/daily-profit/trend?date=2026-07-07&days=7")
	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", resp.Code, resp.Body.String())
	}

	var trend DailyProfitTrendDTO
	if err := json.Unmarshal(resp.Body.Bytes(), &trend); err != nil {
		t.Fatalf("decode trend: %v", err)
	}
	if len(trend.Points) != 7 {
		t.Fatalf("trend points = %d", len(trend.Points))
	}
	if trend.Points[0].Date != "2026-07-01" || trend.Points[6].Date != "2026-07-07" {
		t.Fatalf("trend date range = %s..%s", trend.Points[0].Date, trend.Points[6].Date)
	}
	if trend.Points[6].Income != 25 || trend.Points[6].UpstreamCost != 0.7 || trend.Points[6].Profit != 24.3 {
		t.Fatalf("last point = %+v", trend.Points[6])
	}
	if trend.Points[6].ProfitRate != 97.2 {
		t.Fatalf("profit rate = %.4f", trend.Points[6].ProfitRate)
	}
}

func TestDailyProfitTrendUsesNewAPISummariesWithoutScanningLogs(t *testing.T) {
	var statusCalls atomic.Int32
	var statCalls atomic.Int32
	var logCalls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/status":
			statusCalls.Add(1)
			writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": map[string]any{"quota_per_unit": 500000}})
		case "/api/log/self/stat":
			statCalls.Add(1)
			writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": map[string]any{"quota": 250000}})
		case "/api/log/self":
			logCalls.Add(1)
			t.Error("trend must not scan paginated NewAPI logs")
		default:
			t.Errorf("unexpected upstream path %s", r.URL.Path)
		}
	}))
	defer upstream.Close()

	store := &recordingAdminStore{
		dailyProfitIncome: DailyProfitIncomeDTO{
			NewAPI:        DailyProfitIncomeSourceDTO{Name: "NewAPI", Status: "ok", Amount: 10},
			Sub2APIDirect: DailyProfitIncomeSourceDTO{Name: "Sub2API 直连下游", Status: "ok"},
		},
		balanceAccount: ChannelBalanceAccountDTO{
			ID: 11, Name: "大量日志 NewAPI", Type: "newapi", BaseURL: upstream.URL,
			Key: "newapi-access-token", UpstreamUserID: 1487, RechargeMultiplier: 0.1, Enabled: true,
		},
	}
	api := NewServer(ServerConfig{AdminToken: "secret-token", AdminStore: store})

	resp := awaitDailyProfit(t, api, "/v1/admin/daily-profit/trend?date=2026-07-07&days=7")
	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", resp.Code, resp.Body.String())
	}
	if calls := statusCalls.Load(); calls != 1 {
		t.Fatalf("quota config should be cached, status calls = %d", calls)
	}
	if stats, logs := statCalls.Load(), logCalls.Load(); stats != 7 || logs != 0 {
		t.Fatalf("trend calls stat=%d logs=%d", stats, logs)
	}
}

func TestDailyProfitOverviewMarksIncompleteWhenRealSourceFails(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/auth/login" {
			writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{"access_token": "token"}})
			return
		}
		http.Error(w, "stats unavailable", http.StatusBadGateway)
	}))
	defer upstream.Close()

	store := &recordingAdminStore{
		dailyProfitIncome: DailyProfitIncomeDTO{
			NewAPI:        DailyProfitIncomeSourceDTO{Name: "NewAPI", Status: "unconfigured", Message: "NewAPI 数据库未配置"},
			Sub2APIDirect: DailyProfitIncomeSourceDTO{Name: "Sub2API 直连下游", Status: "ok", Amount: 2.5, Requests: 10},
		},
		balanceAccount: ChannelBalanceAccountDTO{
			ID: 1, Name: "失败上游", Type: "sub2api", BaseURL: upstream.URL,
			Sub2APIEmail: "ops@example.com", Sub2APIPassword: "secret", RechargeMultiplier: 1, Enabled: true,
		},
	}
	api := NewServer(ServerConfig{
		AdminToken:       "secret-token",
		Runtime:          runtime.NewMemoryStore(),
		SnapshotProvider: staticSnapshot{},
		EventSink:        &recordingSink{},
		AdminStore:       store,
	})

	resp := awaitDailyProfit(t, api, "/v1/admin/daily-profit/overview?date=2026-07-02")
	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", resp.Code, resp.Body.String())
	}
	var overview DailyProfitOverviewDTO
	if err := json.Unmarshal(resp.Body.Bytes(), &overview); err != nil {
		t.Fatalf("decode overview: %v", err)
	}
	if overview.Complete {
		t.Fatalf("overview should be incomplete: %+v", overview)
	}
	if len(overview.Warnings) == 0 || !strings.Contains(strings.Join(overview.Warnings, "\n"), "NewAPI") || !strings.Contains(strings.Join(overview.Warnings, "\n"), "失败上游") {
		t.Fatalf("warnings = %+v", overview.Warnings)
	}
	if overview.Summary.Sub2APIDirectIncome != 2.5 || overview.Summary.UpstreamCost != 0 {
		t.Fatalf("summary = %+v", overview.Summary)
	}
}

func TestDailyProfitOverviewDeduplicatesSameBillingIdentity(t *testing.T) {
	statsCalls := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/auth/login":
			writeJSON(w, http.StatusOK, map[string]any{
				"success": true,
				"data":    map[string]any{"access_token": "upstream-token"},
			})
		case "/api/v1/usage/stats":
			statsCalls++
			writeJSON(w, http.StatusOK, map[string]any{
				"success": true,
				"data": map[string]any{
					"total_requests":    100,
					"total_actual_cost": 10,
					"total_tokens":      1000,
				},
			})
		default:
			t.Fatalf("unexpected upstream path %s", r.URL.Path)
		}
	}))
	defer upstream.Close()

	store := &recordingAdminStore{
		dailyProfitIncome: DailyProfitIncomeDTO{
			NewAPI:        DailyProfitIncomeSourceDTO{Name: "NewAPI", Status: "ok", Amount: 50},
			Sub2APIDirect: DailyProfitIncomeSourceDTO{Name: "Sub2API 直连下游", Status: "ok"},
		},
		balanceAccounts: []ChannelBalanceAccountDTO{
			{
				ID:                 1,
				Name:               "uoou直连一",
				Type:               "sub2api",
				BaseURL:            upstream.URL,
				Sub2APIEmail:       "same-billing@example.com",
				BillingIdentity:    "uoou",
				Sub2APIPassword:    "secret",
				RechargeMultiplier: 0.1,
				Enabled:            true,
			},
			{
				ID:                 2,
				Name:               "uoou直连二",
				Type:               "sub2api",
				BaseURL:            upstream.URL + "/edge2",
				Sub2APIEmail:       "same-billing@example.com",
				BillingIdentity:    "uoou",
				Sub2APIPassword:    "secret",
				RechargeMultiplier: 0.1,
				Enabled:            true,
			},
		},
	}
	api := NewServer(ServerConfig{
		AdminToken:       "secret-token",
		Runtime:          runtime.NewMemoryStore(),
		SnapshotProvider: staticSnapshot{},
		EventSink:        &recordingSink{},
		AdminStore:       store,
	})

	resp := awaitDailyProfit(t, api, "/v1/admin/daily-profit/overview?date=2026-07-02")
	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", resp.Code, resp.Body.String())
	}
	var overview DailyProfitOverviewDTO
	if err := json.Unmarshal(resp.Body.Bytes(), &overview); err != nil {
		t.Fatalf("decode overview: %v", err)
	}
	if statsCalls != 1 {
		t.Fatalf("stats calls = %d, want one call for same billing identity", statsCalls)
	}
	if overview.Summary.UpstreamCost != 1 {
		t.Fatalf("upstream cost = %.4f, want one deduplicated converted cost", overview.Summary.UpstreamCost)
	}
	if overview.Summary.UpstreamRequests != 100 || overview.Summary.UpstreamTokens != 1000 {
		t.Fatalf("upstream usage = requests %d tokens %d", overview.Summary.UpstreamRequests, overview.Summary.UpstreamTokens)
	}
	if len(overview.UpstreamCosts) != 2 {
		t.Fatalf("upstream costs len = %d", len(overview.UpstreamCosts))
	}
	if overview.UpstreamCosts[1].Status != "duplicate" || overview.UpstreamCosts[1].ConvertedCost != 0 {
		t.Fatalf("duplicate cost row = %+v", overview.UpstreamCosts[1])
	}
}

func TestDailyProfitOverviewDeduplicatesSameIPWithoutBillingIdentity(t *testing.T) {
	statsCalls := 0
	upstreamOne := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/auth/login":
			writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": map[string]any{"access_token": "token-one"}})
		case "/api/v1/usage/stats":
			statsCalls++
			writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": map[string]any{"total_requests": 10, "total_actual_cost": 10, "total_tokens": 100}})
		default:
			t.Fatalf("unexpected upstream one path %s", r.URL.Path)
		}
	}))
	defer upstreamOne.Close()
	upstreamTwo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/auth/login":
			writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": map[string]any{"access_token": "token-two"}})
		case "/api/v1/usage/stats":
			statsCalls++
			writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": map[string]any{"total_requests": 20, "total_actual_cost": 20, "total_tokens": 200}})
		default:
			t.Fatalf("unexpected upstream two path %s", r.URL.Path)
		}
	}))
	defer upstreamTwo.Close()

	store := &recordingAdminStore{
		dailyProfitIncome: DailyProfitIncomeDTO{
			NewAPI:        DailyProfitIncomeSourceDTO{Name: "NewAPI", Status: "ok", Amount: 50},
			Sub2APIDirect: DailyProfitIncomeSourceDTO{Name: "Sub2API 直连下游", Status: "ok"},
		},
		balanceAccounts: []ChannelBalanceAccountDTO{
			{
				ID:                 1,
				Name:               "上游一",
				Type:               "sub2api",
				BaseURL:            upstreamOne.URL,
				Sub2APIEmail:       "same-login@example.com",
				Sub2APIPassword:    "secret",
				RechargeMultiplier: 0.1,
				Enabled:            true,
			},
			{
				ID:                 2,
				Name:               "上游二",
				Type:               "sub2api",
				BaseURL:            upstreamTwo.URL,
				Sub2APIEmail:       "same-login@example.com",
				Sub2APIPassword:    "secret",
				RechargeMultiplier: 0.1,
				Enabled:            true,
			},
		},
	}
	api := NewServer(ServerConfig{
		AdminToken:       "secret-token",
		Runtime:          runtime.NewMemoryStore(),
		SnapshotProvider: staticSnapshot{},
		EventSink:        &recordingSink{},
		AdminStore:       store,
	})

	resp := awaitDailyProfit(t, api, "/v1/admin/daily-profit/overview?date=2026-07-02")
	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", resp.Code, resp.Body.String())
	}
	var overview DailyProfitOverviewDTO
	if err := json.Unmarshal(resp.Body.Bytes(), &overview); err != nil {
		t.Fatalf("decode overview: %v", err)
	}
	if statsCalls != 1 {
		t.Fatalf("stats calls = %d, want same IP endpoints deduplicated", statsCalls)
	}
	if overview.Summary.UpstreamCost != 1 {
		t.Fatalf("upstream cost = %.4f, want one deduplicated converted cost", overview.Summary.UpstreamCost)
	}
	if overview.UpstreamCosts[0].Status != "ok" || overview.UpstreamCosts[1].Status != "duplicate" {
		t.Fatalf("cost rows = %+v", overview.UpstreamCosts)
	}
}

func TestDailyProfitBillingKeyDeduplicatesSameIPWithDifferentPorts(t *testing.T) {
	first := dailyProfitBillingKey(ChannelBalanceAccountDTO{Type: "sub2api", BaseURL: "http://38.58.179.36:10151"})
	second := dailyProfitBillingKey(ChannelBalanceAccountDTO{Type: "sub2api", BaseURL: "http://38.58.179.36:10152"})
	if first == "" || second == "" {
		t.Fatalf("billing keys should not be empty: %q %q", first, second)
	}
	if first != second {
		t.Fatalf("same IP with different ports should use same billing key: %q != %q", first, second)
	}
}

func TestDailyProfitBillingKeyKeepsDomainsWithDifferentPortsSeparate(t *testing.T) {
	first := dailyProfitBillingKey(ChannelBalanceAccountDTO{Type: "sub2api", BaseURL: "https://example.com:10151"})
	second := dailyProfitBillingKey(ChannelBalanceAccountDTO{Type: "sub2api", BaseURL: "https://example.com:10152"})
	if first == second {
		t.Fatalf("domain base URLs with different ports should stay separate: %q", first)
	}
}

func (s *recordingAdminStore) DailyProfitIncome(_ context.Context, _ DailyProfitQueryDTO) (DailyProfitIncomeDTO, error) {
	return s.dailyProfitIncome, nil
}
