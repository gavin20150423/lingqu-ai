package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pilot/runtime"
)

func TestAdminTokenMiddlewareProtectsAdminRoutes(t *testing.T) {
	api := NewServer(ServerConfig{
		AdminToken:       "secret-token",
		Runtime:          runtime.NewMemoryStore(),
		SnapshotProvider: staticSnapshot{},
		EventSink:        &recordingSink{},
		AdminStore:       &recordingAdminStore{},
	})

	resp := httptest.NewRecorder()
	api.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/v1/admin/dashboard/summary", nil))
	if resp.Code != http.StatusUnauthorized {
		t.Fatalf("status without token = %d", resp.Code)
	}

	resp = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/admin/dashboard/summary", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	api.ServeHTTP(resp, req)
	if resp.Code != http.StatusOK {
		t.Fatalf("status with token = %d body=%s", resp.Code, resp.Body.String())
	}
}

func TestAdminGroupAndChannelConfigHandlersUseInjectedStore(t *testing.T) {
	store := &recordingAdminStore{}
	api := NewServer(ServerConfig{
		AdminToken:       "secret-token",
		Runtime:          runtime.NewMemoryStore(),
		SnapshotProvider: staticSnapshot{},
		EventSink:        &recordingSink{},
		AdminStore:       store,
	})

	groupBody := `{"enabled":true,"forced_account_id":"acct_forced","forced_fallback":"reject","sticky_ttl_ms":60000,"max_acceptable_ttft_ms":1800,"probe_interval_seconds":45,"dispatch_strategy":"cost_first"}`
	resp := authed(api, http.MethodPut, "/v1/admin/groups/speed/config", groupBody)
	if resp.Code != http.StatusOK {
		t.Fatalf("put group status = %d body=%s", resp.Code, resp.Body.String())
	}
	if store.group.GroupID != "speed" || store.group.ForcedAccountID != "acct_forced" || store.group.MaxAcceptableTTFTMS != 1800 || store.group.ProbeIntervalSeconds != 45 || store.group.DispatchStrategy != "cost_first" || !store.group.IncludeNonStreamUsage {
		t.Fatalf("stored group = %+v", store.group)
	}

	resp = authed(api, http.MethodGet, "/v1/admin/groups/speed/config", "")
	var group GroupConfigDTO
	if err := json.Unmarshal(resp.Body.Bytes(), &group); err != nil {
		t.Fatalf("decode group: %v", err)
	}
	if group.GroupID != "speed" || group.ForcedFallback != "reject" || group.MaxAcceptableTTFTMS != 1800 || group.ProbeIntervalSeconds != 45 || group.DispatchStrategy != "cost_first" {
		t.Fatalf("group response = %+v", group)
	}

	policyBody := `{"dispatch_max_attempts":4,"dispatch_retry_budget_ms":9000,"dispatch_adaptive_timeout":true,"dispatch_adaptive_timeout_min_ms":1200,"dispatch_adaptive_timeout_max_ms":15000,"dispatch_adaptive_timeout_factor":1.8,"dispatch_model_policies":[{"pattern":"claude-*","max_attempts":2,"retry_budget_ms":5000}]}`
	resp = authed(api, http.MethodPut, "/v1/admin/groups/speed/config", policyBody)
	if resp.Code != http.StatusOK {
		t.Fatalf("put group policy status = %d body=%s", resp.Code, resp.Body.String())
	}
	if store.group.ForcedAccountID != "acct_forced" || store.group.DispatchStrategy != "cost_first" || store.group.DispatchMaxAttempts != 4 || store.group.DispatchRetryBudgetMS != 9000 || !store.group.DispatchAdaptiveTimeout || len(store.group.DispatchModelPolicies) != 1 {
		t.Fatalf("stored group policy = %+v", store.group)
	}

	channelBody := `{"enabled":false,"manual_priority":42,"max_concurrency":7,"cost_cny_per_official_usd":0.12,"probe_interval_seconds":30,"probe_model":"gpt-5-mini","probe_prompt":"reply only READY","probe_as_claude_code":true}`
	resp = authed(api, http.MethodPut, "/v1/admin/channels/acct_1/config", channelBody)
	if resp.Code != http.StatusOK {
		t.Fatalf("put channel status = %d body=%s", resp.Code, resp.Body.String())
	}
	if store.channel.AccountID != "acct_1" || store.channel.ManualPriority != 42 || store.channel.CostCNYPerOfficialUSD == nil || *store.channel.CostCNYPerOfficialUSD != 0.12 || store.channel.ProbeIntervalSeconds != 30 || store.channel.ProbeModel != "gpt-5-mini" || store.channel.ProbePrompt != "reply only READY" || !store.channel.ProbeAsClaudeCode {
		t.Fatalf("stored channel = %+v", store.channel)
	}

	resp = authed(api, http.MethodGet, "/v1/admin/channels/acct_1/config", "")
	var channel ChannelConfigDTO
	if err := json.Unmarshal(resp.Body.Bytes(), &channel); err != nil {
		t.Fatalf("decode channel: %v", err)
	}
	if channel.AccountID != "acct_1" || channel.CostCNYPerOfficialUSD == nil || *channel.CostCNYPerOfficialUSD != 0.12 || channel.ProbeModel != "gpt-5-mini" || channel.ProbePrompt != "reply only READY" || !channel.ProbeAsClaudeCode {
		t.Fatalf("channel response = %+v", channel)
	}

	resp = authed(api, http.MethodPut, "/v1/admin/channels/acct_1/scheduling", `{"enabled":true}`)
	if resp.Code != http.StatusOK {
		t.Fatalf("put scheduling status = %d body=%s", resp.Code, resp.Body.String())
	}
	if store.channel.AccountID != "acct_1" || !store.channel.Enabled {
		t.Fatalf("stored scheduling = %+v", store.channel)
	}
}

func TestAdminDynamicGroupHandlersUseInjectedStore(t *testing.T) {
	store := &recordingAdminStore{}
	api := NewServer(ServerConfig{
		AdminToken:       "secret-token",
		Runtime:          runtime.NewMemoryStore(),
		SnapshotProvider: staticSnapshot{},
		EventSink:        &recordingSink{},
		AdminStore:       store,
	})

	create := authed(api, http.MethodPost, "/v1/admin/groups", `{"name":"低价 OpenAI","platform":"openai","rateMultiplier":1,"autoAssignAccountsByRate":true,"autoAssignMaxRate":0.05}`)
	if create.Code != http.StatusCreated {
		t.Fatalf("create dynamic group status = %d body=%s", create.Code, create.Body.String())
	}
	if store.dynamicGroupInput.Name != "低价 OpenAI" || store.dynamicGroupInput.Platform != "openai" || !store.dynamicGroupInput.AutoAssignAccountsByRate || store.dynamicGroupInput.AutoAssignMaxRate == nil || *store.dynamicGroupInput.AutoAssignMaxRate != 0.05 {
		t.Fatalf("create input = %+v", store.dynamicGroupInput)
	}

	update := authed(api, http.MethodPut, "/v1/admin/groups/group-a/dynamic", `{"name":"低价 OpenAI 2","platform":"openai","rateMultiplier":1.1,"autoAssignAccountsByRate":false}`)
	if update.Code != http.StatusOK {
		t.Fatalf("update dynamic group status = %d body=%s", update.Code, update.Body.String())
	}
	if store.dynamicGroupID != "group-a" || store.dynamicGroupInput.Name != "低价 OpenAI 2" || store.dynamicGroupInput.AutoAssignMaxRate != nil {
		t.Fatalf("update id/input = %s/%+v", store.dynamicGroupID, store.dynamicGroupInput)
	}
}

func TestAdminRuntimeConfigHandlersUseInjectedStore(t *testing.T) {
	store := &recordingAdminStore{}
	api := NewServer(ServerConfig{
		AdminToken:       "secret-token",
		Runtime:          runtime.NewMemoryStore(),
		SnapshotProvider: staticSnapshot{},
		EventSink:        &recordingSink{},
		AdminStore:       store,
	})

	store.runtime = RuntimeConfigDTO{ProbeEnabled: true, ProbeIntervalSeconds: 900, ProbeImageIntervalSeconds: 1200, ProbeJitterSeconds: 15, DataRetentionDays: 7}
	resp := authed(api, http.MethodPut, "/v1/admin/runtime/config", `{"dispatchEnabled":true}`)
	if resp.Code != http.StatusOK {
		t.Fatalf("put runtime status = %d body=%s", resp.Code, resp.Body.String())
	}
	if !store.runtime.DispatchEnabled || !store.runtime.ProbeEnabled || store.runtime.ProbeIntervalSeconds != 900 || store.runtime.ProbeImageIntervalSeconds != 1200 || store.runtime.ProbeJitterSeconds != 15 || store.runtime.DataRetentionDays != 7 {
		t.Fatalf("stored runtime = %+v", store.runtime)
	}

	resp = authed(api, http.MethodPut, "/v1/admin/runtime/config", `{"probeEnabled":false,"probeIntervalSeconds":120,"probeImageIntervalSeconds":1800,"probeJitterSeconds":30,"dataRetentionDays":3}`)
	if resp.Code != http.StatusOK {
		t.Fatalf("put probe runtime status = %d body=%s", resp.Code, resp.Body.String())
	}
	if !store.runtime.DispatchEnabled || store.runtime.ProbeEnabled || store.runtime.ProbeIntervalSeconds != 120 || store.runtime.ProbeImageIntervalSeconds != 1800 || store.runtime.ProbeJitterSeconds != 30 || store.runtime.DataRetentionDays != 3 {
		t.Fatalf("stored runtime after probe toggle = %+v", store.runtime)
	}

	resp = authed(api, http.MethodGet, "/v1/admin/runtime/config", "")
	if resp.Code != http.StatusOK {
		t.Fatalf("get runtime status = %d body=%s", resp.Code, resp.Body.String())
	}
	var runtimeConfig RuntimeConfigDTO
	if err := json.Unmarshal(resp.Body.Bytes(), &runtimeConfig); err != nil {
		t.Fatalf("decode runtime: %v", err)
	}
	if !runtimeConfig.DispatchEnabled || runtimeConfig.ProbeEnabled || runtimeConfig.ProbeIntervalSeconds != 120 || runtimeConfig.ProbeImageIntervalSeconds != 1800 || runtimeConfig.ProbeJitterSeconds != 30 || runtimeConfig.DataRetentionDays != 3 {
		t.Fatalf("runtime response = %+v", runtimeConfig)
	}

	resp = authed(api, http.MethodPut, "/v1/admin/runtime/config", `{"dataRetentionDays":2}`)
	if resp.Code != http.StatusBadRequest {
		t.Fatalf("invalid retention status = %d body=%s", resp.Code, resp.Body.String())
	}

	resp = authed(api, http.MethodPut, "/v1/admin/runtime/config", `{"probeJitterSeconds":-1}`)
	if resp.Code != http.StatusBadRequest {
		t.Fatalf("invalid jitter status = %d body=%s", resp.Code, resp.Body.String())
	}

	resp = authed(api, http.MethodPut, "/v1/admin/runtime/config", `{"probeImageIntervalSeconds":30}`)
	if resp.Code != http.StatusBadRequest {
		t.Fatalf("invalid image interval status = %d body=%s", resp.Code, resp.Body.String())
	}
}

func TestAdminSnapshotStatusHandlerUsesInjectedProvider(t *testing.T) {
	refreshedAt := time.Date(2026, 6, 22, 8, 30, 0, 0, time.UTC)
	api := NewServer(ServerConfig{
		AdminToken: "secret-token",
		Runtime:    runtime.NewMemoryStore(),
		SnapshotProvider: statusSnapshotProvider{status: SnapshotStatusDTO{
			Ready:       true,
			RefreshedAt: refreshedAt,
			GroupCount:  3,
		}},
		EventSink:  &recordingSink{},
		AdminStore: &recordingAdminStore{},
	})

	resp := authed(api, http.MethodGet, "/v1/admin/snapshot/status", "")
	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", resp.Code, resp.Body.String())
	}
	var status SnapshotStatusDTO
	if err := json.Unmarshal(resp.Body.Bytes(), &status); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if !status.Ready || !status.RefreshedAt.Equal(refreshedAt) || status.GroupCount != 3 {
		t.Fatalf("snapshot status = %+v", status)
	}
}

func TestSystemDiagnosticsAndDispatchRuntimeConfigHandlers(t *testing.T) {
	store := &recordingAdminStore{
		runtime: RuntimeConfigDTO{
			DispatchEnabled: true, DispatchFailOpen: true, DispatchSelectTimeoutMS: 120,
			DispatchAutoBypassFailures: 4, DispatchAutoRecover: true,
		},
		systemDiagnostics: SystemDiagnosticsDTO{
			LastBalanceSyncAt: 100, LastCostSyncAt: 200, LastProbeAt: 300,
			LatestFailure: "倍率同步：upstream timeout",
		},
	}
	api := NewServer(ServerConfig{
		AdminToken: "secret-token", Sub2APIProbeSecret: "shared-secret",
		Runtime: runtime.NewMemoryStore(), SnapshotProvider: staticSnapshot{}, EventSink: &recordingSink{}, AdminStore: store,
	})

	resp := authed(api, http.MethodGet, "/v1/admin/system/diagnostics", "")
	if resp.Code != http.StatusOK || !strings.Contains(resp.Body.String(), "upstream timeout") {
		t.Fatalf("diagnostics status=%d body=%s", resp.Code, resp.Body.String())
	}

	req := httptest.NewRequest(http.MethodGet, "/v1/dispatch/runtime-config", nil)
	req.Header.Set("X-SubPilot-Secret", "shared-secret")
	configResp := httptest.NewRecorder()
	api.ServeHTTP(configResp, req)
	if configResp.Code != http.StatusOK || !strings.Contains(configResp.Body.String(), `"dispatchSelectTimeoutMs":120`) {
		t.Fatalf("runtime config status=%d body=%s", configResp.Code, configResp.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/v1/dispatch/runtime-config", nil)
	configResp = httptest.NewRecorder()
	api.ServeHTTP(configResp, req)
	if configResp.Code != http.StatusUnauthorized {
		t.Fatalf("missing shared secret status=%d", configResp.Code)
	}
}

func TestCostManagementHandlersUseStore(t *testing.T) {
	store := &recordingAdminStore{
		costOverview: CostManagementOverviewDTO{
			Settings: CostManagementSettingsDTO{IntervalMinutes: 15, AlertEnabled: true, AlertThresholdPercent: 20},
			Upstreams: []CostManagementUpstreamDTO{{
				BalanceAccountID:   1,
				BalanceAccountName: "上游A",
				BaseURL:            "https://sub.example.com",
				RechargeMultiplier: 1,
				Accounts: []CostManagementAccountDTO{{
					BalanceAccountID:    1,
					AccountID:           "acct_1",
					AccountName:         "线路1",
					NormalMultiplier:    floatPtr(0.1),
					EffectiveMultiplier: 0.1,
					MultiplierSource:    "normal",
					CalculatedCost:      0.1,
					Status:              "ok",
				}},
			}},
		},
		costHistory: []CostManagementHistoryDTO{{
			ID: 1, BalanceAccountID: 1, AccountID: "acct_1", Status: "cost_increased", Notified: true,
		}},
	}
	api := NewServer(ServerConfig{
		AdminToken:       "secret-token",
		Runtime:          runtime.NewMemoryStore(),
		SnapshotProvider: staticSnapshot{},
		EventSink:        &recordingSink{},
		AdminStore:       store,
	})

	resp := authed(api, http.MethodGet, "/v1/admin/cost-management/overview", "")
	if resp.Code != http.StatusOK {
		t.Fatalf("overview status = %d body=%s", resp.Code, resp.Body.String())
	}
	var overview CostManagementOverviewDTO
	if err := json.Unmarshal(resp.Body.Bytes(), &overview); err != nil {
		t.Fatalf("decode overview: %v", err)
	}
	if len(overview.Upstreams) != 1 || overview.Upstreams[0].Accounts[0].CalculatedCost != 0.1 {
		t.Fatalf("overview = %+v", overview)
	}

	resp = authed(api, http.MethodPut, "/v1/admin/cost-management/settings", `{"interval_minutes":30,"alert_enabled":true,"alert_threshold_percent":25}`)
	if resp.Code != http.StatusOK {
		t.Fatalf("settings status = %d body=%s", resp.Code, resp.Body.String())
	}
	if store.costSettings.IntervalMinutes != 30 || !store.costSettings.AlertEnabled || store.costSettings.AlertThresholdPercent != 25 {
		t.Fatalf("cost settings = %+v", store.costSettings)
	}

	resp = authed(api, http.MethodGet, "/v1/admin/cost-management/history?balance_account_id=1&account_id=acct_1&limit=10", "")
	if resp.Code != http.StatusOK {
		t.Fatalf("history status = %d body=%s", resp.Code, resp.Body.String())
	}
	var history []CostManagementHistoryDTO
	if err := json.Unmarshal(resp.Body.Bytes(), &history); err != nil {
		t.Fatalf("decode history: %v", err)
	}
	if len(history) != 1 || !history[0].Notified {
		t.Fatalf("history = %+v", history)
	}
}

func floatPtr(value float64) *float64 {
	return &value
}

func TestAdminDashboardSummaryHandlerUsesInjectedStore(t *testing.T) {
	api := NewServer(ServerConfig{
		AdminToken:       "secret-token",
		Runtime:          runtime.NewMemoryStore(),
		SnapshotProvider: staticSnapshot{},
		EventSink:        &recordingSink{},
		AdminStore: &recordingAdminStore{summary: DashboardSummaryDTO{
			TotalChannels:   2,
			HealthyChannels: 1,
			Inflight:        3,
		}},
	})

	resp := authed(api, http.MethodGet, "/v1/admin/dashboard/summary", "")
	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", resp.Code, resp.Body.String())
	}
	var summary DashboardSummaryDTO
	if err := json.Unmarshal(resp.Body.Bytes(), &summary); err != nil {
		t.Fatalf("decode summary: %v", err)
	}
	if summary.TotalChannels != 2 || summary.HealthyChannels != 1 || summary.Inflight != 3 {
		t.Fatalf("summary = %+v", summary)
	}
}

func TestAdminDashboardHandlerUsesInjectedStore(t *testing.T) {
	store := &recordingAdminStore{dashboard: DashboardDataDTO{
		Groups: []DashboardGroupDTO{{
			ID:               "group-a",
			Name:             "GPT PLUS",
			Mode:             "smart",
			ProbeIntervalSec: 60,
		}},
		Providers: []string{"openai"},
		Channels: []DashboardChannelDTO{{
			ID:               "acct-1",
			Name:             "primary",
			Provider:         "openai",
			ProviderLabel:    "OpenAI",
			Model:            "gpt-4.1",
			ProbeModel:       "gpt-4.1-mini",
			Group:            DashboardGroupDTO{ID: "group-a", Name: "GPT PLUS", Mode: "smart", ProbeIntervalSec: 60},
			Status:           "healthy",
			StatusText:       "正常",
			TTFTMS:           intPtr(321),
			PingMS:           intPtr(42),
			Availability7d:   98.5,
			CostCNYPerUSD:    0.72,
			ManualPriority:   10,
			Request24h:       12,
			OfficialUSD24h:   3.5,
			CompositeCost24h: 0.72,
			Score:            913,
			ScoreParts:       []DashboardScorePartDTO{{Label: "稳定性", Value: 985, Max: 1000, Tone: "good"}},
			ErrorTrend:       map[string]int{"rate_limited": 1},
			RequestTrend:     []DashboardTrendPointDTO{{Label: "12", Success: 9, Failed: 1}},
			ProbeLogs:        []DashboardProbeLogDTO{{Time: "2026-06-13T12:00:00Z", Status: "healthy", Model: "gpt-4.1-mini", LatencyMS: intPtr(321), Message: "probe ok"}},
			Timeline:         []DashboardTimelinePointDTO{{Status: "healthy", TTFTMS: intPtr(321), PingMS: intPtr(42), CheckedAt: "2026-06-13T12:00:00Z"}},
		}},
		UpdatedAt: "2026-06-13T12:00:00Z",
	}}
	api := NewServer(ServerConfig{
		AdminToken:       "secret-token",
		Runtime:          runtime.NewMemoryStore(),
		SnapshotProvider: staticSnapshot{},
		EventSink:        &recordingSink{},
		AdminStore:       store,
	})

	resp := httptest.NewRecorder()
	api.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/api/admin/dashboard", nil))
	if resp.Code != http.StatusUnauthorized {
		t.Fatalf("status without token = %d", resp.Code)
	}

	resp = authed(api, http.MethodGet, "/api/admin/dashboard", "")
	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", resp.Code, resp.Body.String())
	}
	var dashboard DashboardDataDTO
	if err := json.Unmarshal(resp.Body.Bytes(), &dashboard); err != nil {
		t.Fatalf("decode dashboard: %v", err)
	}
	if len(dashboard.Groups) != 1 || dashboard.Groups[0].ID != "group-a" || len(dashboard.Channels) != 1 || dashboard.Channels[0].Timeline[0].Status != "healthy" || dashboard.Runtime.DispatchEnabled {
		t.Fatalf("dashboard = %+v", dashboard)
	}
}

func TestAdminDashboardGroupTimelinesHandlerUsesInjectedStore(t *testing.T) {
	store := &recordingAdminStore{groupTimelines: DashboardGroupTimelinesDTO{
		GroupID: "group-a",
		Channels: []DashboardChannelTimelineDTO{{
			AccountID: "acct-1",
			Loaded:    true,
			Timeline:  []DashboardTimelinePointDTO{{Status: "healthy", CheckedAt: "2026-07-21T12:00:00Z"}},
		}},
		UpdatedAt: "2026-07-21T12:00:01Z",
	}}
	api := NewServer(ServerConfig{
		AdminToken:       "secret-token",
		Runtime:          runtime.NewMemoryStore(),
		SnapshotProvider: staticSnapshot{},
		EventSink:        &recordingSink{},
		AdminStore:       store,
	})

	resp := httptest.NewRecorder()
	api.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/v1/admin/dashboard/groups/group-a/timelines", nil))
	if resp.Code != http.StatusUnauthorized {
		t.Fatalf("status without token = %d", resp.Code)
	}

	resp = authed(api, http.MethodGet, "/v1/admin/dashboard/groups/group-a/timelines", "")
	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", resp.Code, resp.Body.String())
	}
	var details DashboardGroupTimelinesDTO
	if err := json.Unmarshal(resp.Body.Bytes(), &details); err != nil {
		t.Fatalf("decode timelines: %v", err)
	}
	if store.groupTimelinesID != "group-a" || details.GroupID != "group-a" || len(details.Channels) != 1 || !details.Channels[0].Loaded {
		t.Fatalf("details=%+v requested_group=%q", details, store.groupTimelinesID)
	}
}

func TestAdminDashboardHandlerServesCachedDashboardAfterFirstLoad(t *testing.T) {
	store := &recordingAdminStore{dashboard: DashboardDataDTO{
		Groups:    []DashboardGroupDTO{{ID: "group-a", Name: "GPT PLUS"}},
		Providers: []string{"openai"},
		UpdatedAt: "first",
	}}
	api := NewServer(ServerConfig{
		AdminToken:       "secret-token",
		Runtime:          runtime.NewMemoryStore(),
		SnapshotProvider: staticSnapshot{},
		EventSink:        &recordingSink{},
		AdminStore:       store,
	})

	resp := authed(api, http.MethodGet, "/api/admin/dashboard", "")
	if resp.Code != http.StatusOK {
		t.Fatalf("first status = %d body=%s", resp.Code, resp.Body.String())
	}
	store.dashboard.UpdatedAt = "second"

	resp = authed(api, http.MethodGet, "/api/admin/dashboard", "")
	if resp.Code != http.StatusOK {
		t.Fatalf("second status = %d body=%s", resp.Code, resp.Body.String())
	}
	var dashboard DashboardDataDTO
	if err := json.Unmarshal(resp.Body.Bytes(), &dashboard); err != nil {
		t.Fatalf("decode dashboard: %v", err)
	}
	if dashboard.UpdatedAt != "first" {
		t.Fatalf("dashboard updated_at = %q, want cached first", dashboard.UpdatedAt)
	}
	if store.dashboardCalls != 1 {
		t.Fatalf("dashboard calls = %d, want 1", store.dashboardCalls)
	}
}

func TestAdminDashboardCacheInvalidatesAfterChannelConfigSave(t *testing.T) {
	store := &recordingAdminStore{dashboard: DashboardDataDTO{
		Groups:    []DashboardGroupDTO{{ID: "group-a", Name: "GPT PLUS"}},
		Providers: []string{"openai"},
		UpdatedAt: "first",
	}}
	api := NewServer(ServerConfig{
		AdminToken:       "secret-token",
		Runtime:          runtime.NewMemoryStore(),
		SnapshotProvider: staticSnapshot{},
		EventSink:        &recordingSink{},
		AdminStore:       store,
	})

	resp := authed(api, http.MethodGet, "/api/admin/dashboard", "")
	if resp.Code != http.StatusOK {
		t.Fatalf("first dashboard status = %d body=%s", resp.Code, resp.Body.String())
	}
	store.dashboard.UpdatedAt = "second"

	resp = authed(api, http.MethodPut, "/v1/admin/channels/acct-a/config", `{"probe_model":"claude-sonnet-4-6"}`)
	if resp.Code != http.StatusOK {
		t.Fatalf("put channel config status = %d body=%s", resp.Code, resp.Body.String())
	}
	resp = authed(api, http.MethodGet, "/api/admin/dashboard", "")
	if resp.Code != http.StatusOK {
		t.Fatalf("second dashboard status = %d body=%s", resp.Code, resp.Body.String())
	}
	var dashboard DashboardDataDTO
	if err := json.Unmarshal(resp.Body.Bytes(), &dashboard); err != nil {
		t.Fatalf("decode dashboard: %v", err)
	}
	if dashboard.UpdatedAt != "second" {
		t.Fatalf("dashboard updated_at = %q, want refreshed second", dashboard.UpdatedAt)
	}
}

func TestChannelBalanceHandlersRequireAdminTokenAndUseStore(t *testing.T) {
	store := &recordingAdminStore{}
	api := NewServer(ServerConfig{
		AdminToken:       "secret-token",
		Runtime:          runtime.NewMemoryStore(),
		SnapshotProvider: staticSnapshot{},
		EventSink:        &recordingSink{},
		AdminStore:       store,
	})

	resp := httptest.NewRecorder()
	api.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/v1/admin/channel-balances/overview", nil))
	if resp.Code != http.StatusUnauthorized {
		t.Fatalf("overview without token status = %d", resp.Code)
	}

	createBody := `{"name":"Sub2API 主池","type":"sub2api","base_url":"https://sub2api.example.com/","recharge_url":"https://pay.example.com","key":"secret-key","enabled":true,"threshold":20,"balance_exchange_rate":10,"alert_enabled":true,"alert_cooldown_hours":6,"contact_channel":"wechat","contact_info":"ops-wechat","remark":"主池","billing_identity":"sub-main"}`
	resp = authed(api, http.MethodPost, "/v1/admin/channel-balances/accounts", createBody)
	if resp.Code != http.StatusOK {
		t.Fatalf("create status = %d body=%s", resp.Code, resp.Body.String())
	}
	if store.balanceAccount.Name != "Sub2API 主池" || store.balanceAccount.BaseURL != "https://sub2api.example.com" || store.balanceAccount.Key != "secret-key" || store.balanceAccount.ContactChannel != "wechat" || store.balanceAccount.ContactInfo != "ops-wechat" || store.balanceAccount.BillingIdentity != "sub-main" || store.balanceAccount.BalanceExchangeRate != 10 {
		t.Fatalf("stored balance account = %+v", store.balanceAccount)
	}
	var created ChannelBalanceAccountDTO
	if err := json.Unmarshal(resp.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created: %v", err)
	}
	if !created.HasKey || created.Key != "" || created.ContactChannel != "wechat" {
		t.Fatalf("created response should hide key and include contact: %+v", created)
	}

	updateBody := `{"name":"Sub2API 主池 2","type":"sub2api","base_url":"https://sub2api.example.com","key":"","enabled":false,"contact_channel":"telegram","contact_info":"@ops"}`
	resp = authed(api, http.MethodPut, "/v1/admin/channel-balances/accounts/1", updateBody)
	if resp.Code != http.StatusOK {
		t.Fatalf("update status = %d body=%s", resp.Code, resp.Body.String())
	}
	if store.balanceAccount.ID != 1 || store.balanceAccount.Name != "Sub2API 主池 2" || store.balanceAccount.Key != "secret-key" || store.balanceAccount.ContactChannel != "telegram" {
		t.Fatalf("updated balance account = %+v", store.balanceAccount)
	}

	resp = authed(api, http.MethodGet, "/v1/admin/channel-balances/overview", "")
	if resp.Code != http.StatusOK {
		t.Fatalf("overview status = %d body=%s", resp.Code, resp.Body.String())
	}
	var overview ChannelBalanceOverviewDTO
	if err := json.Unmarshal(resp.Body.Bytes(), &overview); err != nil {
		t.Fatalf("decode overview: %v", err)
	}
	if overview.Summary.Total != 1 || overview.Summary.Monitored != 0 || len(overview.Items) != 1 || overview.Items[0].Key != "" {
		t.Fatalf("overview = %+v", overview)
	}

	resp = authed(api, http.MethodPut, "/v1/admin/channel-balances/settings", `{"auto_refresh_minutes":15}`)
	if resp.Code != http.StatusOK {
		t.Fatalf("settings status = %d body=%s", resp.Code, resp.Body.String())
	}
	if store.balanceSettings.AutoRefreshMinutes != 15 {
		t.Fatalf("settings = %+v", store.balanceSettings)
	}

	resp = authed(api, http.MethodPut, "/v1/admin/channel-balances/settings", `{"auto_refresh_minutes":15,"cost_sync_interval_minutes":10081}`)
	if resp.Code != http.StatusBadRequest {
		t.Fatalf("invalid cost sync settings status = %d body=%s", resp.Code, resp.Body.String())
	}

	resp = authed(api, http.MethodDelete, "/v1/admin/channel-balances/accounts/1", "")
	if resp.Code != http.StatusOK {
		t.Fatalf("delete status = %d body=%s", resp.Code, resp.Body.String())
	}
	if !store.balanceDeleted {
		t.Fatal("account was not deleted")
	}
}

func TestChannelBalanceHandlerAcceptsLargeNewAPIUserID(t *testing.T) {
	store := &recordingAdminStore{}
	api := NewServer(ServerConfig{
		AdminToken:       "secret-token",
		Runtime:          runtime.NewMemoryStore(),
		SnapshotProvider: staticSnapshot{},
		EventSink:        &recordingSink{},
		AdminStore:       store,
	})

	createBody := `{"name":"NewAPI 大用户","type":"newapi","base_url":"https://newapi.example.com","key":"system-token","upstream_user_id":8892911149,"enabled":true}`
	resp := authed(api, http.MethodPost, "/v1/admin/channel-balances/accounts", createBody)
	if resp.Code != http.StatusOK {
		t.Fatalf("create newapi status = %d body=%s", resp.Code, resp.Body.String())
	}
	if store.balanceAccount.Type != "newapi" || store.balanceAccount.UpstreamUserID != 8892911149 {
		t.Fatalf("stored newapi balance account = %+v", store.balanceAccount)
	}
}

func TestChannelBalanceFutureAPILoginRefreshesWalletBalance(t *testing.T) {
	var loginCalled bool
	var meCalled bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/auth/login":
			loginCalled = true
			if r.Method != http.MethodPost {
				t.Fatalf("login method = %s", r.Method)
			}
			var payload map[string]string
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Fatalf("decode login payload: %v", err)
			}
			if payload["email"] != "user@example.com" || payload["password"] != "secret-password" {
				t.Fatalf("login payload = %+v", payload)
			}
			writeJSON(w, http.StatusOK, map[string]any{"token": "future-jwt", "refresh_token": "future-refresh"})
		case "/api/v1/auth/me":
			meCalled = true
			if r.Header.Get("Authorization") != "Bearer future-jwt" {
				t.Fatalf("authorization = %q", r.Header.Get("Authorization"))
			}
			writeJSON(w, http.StatusOK, map[string]any{"id": 123, "balance": 48.99})
		default:
			t.Fatalf("unexpected path = %s", r.URL.Path)
		}
	}))
	defer upstream.Close()

	store := &recordingAdminStore{balanceAccount: ChannelBalanceAccountDTO{
		ID: 7, Name: "Future API", Type: "futureapi", BaseURL: upstream.URL,
		Sub2APIEmail: "user@example.com", Sub2APIPassword: "secret-password",
		Enabled: true, Unit: "USD", BalanceExchangeRate: 1,
	}}
	api := NewServer(ServerConfig{AdminToken: "secret-token", AdminStore: store})

	resp := authed(api, http.MethodPost, "/v1/admin/channel-balances/accounts/7/refresh", "")
	if resp.Code != http.StatusOK {
		t.Fatalf("refresh futureapi status = %d body=%s", resp.Code, resp.Body.String())
	}
	if !loginCalled || !meCalled {
		t.Fatalf("futureapi calls login=%v me=%v", loginCalled, meCalled)
	}
	if store.balanceAccount.Balance != 48.99 {
		t.Fatalf("futureapi balance = %+v", store.balanceAccount)
	}
}

func TestChannelBalanceHandlerCreatesFutureAPIWithLoginCredentials(t *testing.T) {
	store := &recordingAdminStore{}
	api := NewServer(ServerConfig{AdminToken: "secret-token", AdminStore: store})

	body := `{"name":"Future API","type":"futureapi","base_url":"https://www.futureapi.cc","sub2api_email":"user@example.com","sub2api_password":"secret-password","enabled":true}`
	resp := authed(api, http.MethodPost, "/v1/admin/channel-balances/accounts", body)
	if resp.Code != http.StatusOK {
		t.Fatalf("create futureapi status = %d body=%s", resp.Code, resp.Body.String())
	}
	if store.balanceAccount.Type != "futureapi" || store.balanceAccount.Key != "" || store.balanceAccount.Sub2APIEmail != "user@example.com" || store.balanceAccount.Sub2APIPassword != "secret-password" {
		t.Fatalf("stored futureapi account = %+v", store.balanceAccount)
	}
}

func TestChannelBalanceRefreshQueriesUpstreamAndStoresBalance(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/usage" {
			t.Fatalf("path = %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer secret-key" {
			t.Fatalf("authorization = %q", r.Header.Get("Authorization"))
		}
		writeJSON(w, http.StatusOK, map[string]any{"remaining": 42.5, "unit": "USD"})
	}))
	defer upstream.Close()

	store := &recordingAdminStore{balanceAccount: ChannelBalanceAccountDTO{
		ID: 1, Name: "Sub2API", Type: "sub2api", BaseURL: upstream.URL, Key: "secret-key", Enabled: true, Unit: "USD", BalanceExchangeRate: 10,
	}}
	api := NewServer(ServerConfig{
		AdminToken:       "secret-token",
		Runtime:          runtime.NewMemoryStore(),
		SnapshotProvider: staticSnapshot{},
		EventSink:        &recordingSink{},
		AdminStore:       store,
	})

	resp := authed(api, http.MethodPost, "/v1/admin/channel-balances/accounts/1/refresh", "")
	if resp.Code != http.StatusOK {
		t.Fatalf("refresh status = %d body=%s", resp.Code, resp.Body.String())
	}
	if store.balanceAccount.Balance != 42.5 || store.balanceAccount.BalanceUpdatedTime == 0 {
		t.Fatalf("stored refreshed account = %+v", store.balanceAccount)
	}
	var result ChannelBalanceRefreshResultDTO
	if err := json.Unmarshal(resp.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode refresh: %v", err)
	}
	if !result.Success || result.Balance != 42.5 || result.ConvertedBalance != 4.25 || result.Unit != "USD" {
		t.Fatalf("refresh result = %+v", result)
	}
}

func TestNotificationConfigHandlersAndTestPushUseConfiguredChannels(t *testing.T) {
	var barkPayload string
	var dingPayload string
	notifyUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/bark/push":
			if r.Method != http.MethodPost {
				t.Fatalf("bark method = %s", r.Method)
			}
			if r.Header.Get("Content-Type") != "application/json" {
				t.Fatalf("bark content-type = %q", r.Header.Get("Content-Type"))
			}
			barkPayload = readTestBody(t, r)
			if !strings.Contains(barkPayload, `"device_key":"device-1"`) || !strings.Contains(barkPayload, `"group":"SubPilot"`) {
				t.Fatalf("bark payload = %s", barkPayload)
			}
			writeJSON(w, http.StatusOK, map[string]any{"code": 200, "message": "success"})
		case "/dingtalk":
			if r.URL.Query().Get("timestamp") == "" || r.URL.Query().Get("sign") == "" {
				t.Fatalf("dingtalk url missing sign: %s", r.URL.String())
			}
			dingPayload = readTestBody(t, r)
			if !strings.Contains(dingPayload, `"msgtype":"markdown"`) || !strings.Contains(dingPayload, "SubPilot 测试通知") {
				t.Fatalf("dingtalk payload = %s", dingPayload)
			}
			writeJSON(w, http.StatusOK, map[string]any{"errcode": 0, "errmsg": "ok"})
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer notifyUpstream.Close()

	store := &recordingAdminStore{}
	api := NewServer(ServerConfig{
		AdminToken: "secret-token",
		AdminStore: store,
		Notifier:   NewHTTPNotifier(notifyUpstream.Client()),
	})

	body := `{"bark_enabled":true,"bark_server_url":"` + notifyUpstream.URL + `/bark","bark_device_key":"device-1","bark_group":"SubPilot","dingtalk_enabled":true,"dingtalk_webhook":"` + notifyUpstream.URL + `/dingtalk?access_token=token-1","dingtalk_secret":"ding-secret"}`
	resp := authed(api, http.MethodPut, "/v1/admin/notification/config", body)
	if resp.Code != http.StatusOK {
		t.Fatalf("save notification config status = %d body=%s", resp.Code, resp.Body.String())
	}
	if store.notificationConfig.BarkDeviceKey != "device-1" || store.notificationConfig.DingTalkSecret != "ding-secret" {
		t.Fatalf("stored notification config = %+v", store.notificationConfig)
	}

	resp = authed(api, http.MethodGet, "/v1/admin/notification/config", "")
	if resp.Code != http.StatusOK {
		t.Fatalf("get notification config status = %d body=%s", resp.Code, resp.Body.String())
	}
	var got NotificationConfigDTO
	if err := json.Unmarshal(resp.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode config: %v", err)
	}
	if got.BarkDeviceKey != "" || got.DingTalkSecret != "" || !got.BarkEnabled || !got.DingTalkEnabled {
		t.Fatalf("sanitized notification config = %+v", got)
	}

	resp = authed(api, http.MethodPost, "/v1/admin/notification/test", "")
	if resp.Code != http.StatusOK {
		t.Fatalf("test notification status = %d body=%s", resp.Code, resp.Body.String())
	}
	if barkPayload == "" || dingPayload == "" {
		t.Fatalf("expected both channels to receive test push, bark=%q ding=%q", barkPayload, dingPayload)
	}
	if !store.notificationConfig.LastTestSucceeded || store.notificationConfig.LastTestTime == 0 {
		t.Fatalf("test status not stored: %+v", store.notificationConfig)
	}
}

func TestNotificationConfigSavePreservesMaskedSecrets(t *testing.T) {
	store := &recordingAdminStore{
		notificationConfig: NotificationConfigDTO{
			BarkEnabled: true, BarkServerURL: "https://api.day.app", BarkDeviceKey: "existing-device", BarkGroup: "SubPilot",
			DingTalkEnabled: true, DingTalkWebhook: "https://oapi.dingtalk.com/robot/send?access_token=old", DingTalkSecret: "existing-secret",
		},
	}
	api := NewServer(ServerConfig{
		AdminToken: "secret-token",
		AdminStore: store,
	})

	body := `{"bark_enabled":true,"bark_server_url":"https://api.day.app","bark_device_key":"","bark_group":"余额提醒","dingtalk_enabled":true,"dingtalk_webhook":"https://oapi.dingtalk.com/robot/send?access_token=new","dingtalk_secret":""}`
	resp := authed(api, http.MethodPut, "/v1/admin/notification/config", body)
	if resp.Code != http.StatusOK {
		t.Fatalf("save notification config status = %d body=%s", resp.Code, resp.Body.String())
	}
	if store.notificationConfig.BarkDeviceKey != "existing-device" || store.notificationConfig.DingTalkSecret != "existing-secret" {
		t.Fatalf("secret fields should be preserved, got %+v", store.notificationConfig)
	}
	if store.notificationConfig.BarkGroup != "余额提醒" || !strings.Contains(store.notificationConfig.DingTalkWebhook, "access_token=new") {
		t.Fatalf("editable fields were not updated: %+v", store.notificationConfig)
	}
}

func TestChannelBalanceRefreshSendsLowBalanceAlertAndRespectsCooldown(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"remaining": 32, "unit": "USD"})
	}))
	defer upstream.Close()

	sink := &recordingNotifier{}
	store := &recordingAdminStore{
		balanceAccount: ChannelBalanceAccountDTO{
			ID: 1, Name: "低余额 NewAPI", Type: "sub2api", BaseURL: upstream.URL, Key: "secret-key",
			Enabled: true, Unit: "USD", Threshold: 5, BalanceExchangeRate: 10, AlertEnabled: true, AlertCooldownHours: 6,
			ContactChannel: "wechat", ContactInfo: "ops-wechat", RechargeURL: "https://pay.example.com",
		},
		notificationConfig: NotificationConfigDTO{BarkEnabled: true, BarkServerURL: "https://api.day.app", BarkDeviceKey: "device-1"},
	}
	api := NewServer(ServerConfig{
		AdminToken: "secret-token",
		AdminStore: store,
		Notifier:   sink,
	})

	resp := authed(api, http.MethodPost, "/v1/admin/channel-balances/accounts/1/refresh", "")
	if resp.Code != http.StatusOK {
		t.Fatalf("refresh status = %d body=%s", resp.Code, resp.Body.String())
	}
	var first ChannelBalanceRefreshResultDTO
	if err := json.Unmarshal(resp.Body.Bytes(), &first); err != nil {
		t.Fatalf("decode refresh: %v", err)
	}
	if !first.LowBalanceAlertSent || len(sink.messages) != 1 {
		t.Fatalf("first refresh result=%+v messages=%+v", first, sink.messages)
	}
	if !strings.Contains(sink.messages[0].Title, "余额不足") || !strings.Contains(sink.messages[0].Body, "低余额 NewAPI") || !strings.Contains(sink.messages[0].Body, "折算余额：3.2000 USD") || !strings.Contains(sink.messages[0].Body, "上游余额：32.0000 USD（汇率 1:10.0000）") {
		t.Fatalf("alert message = %+v", sink.messages[0])
	}
	if store.balanceAccount.LastAlertTime == 0 {
		t.Fatalf("last alert time not marked: %+v", store.balanceAccount)
	}

	resp = authed(api, http.MethodPost, "/v1/admin/channel-balances/accounts/1/refresh", "")
	if resp.Code != http.StatusOK {
		t.Fatalf("second refresh status = %d body=%s", resp.Code, resp.Body.String())
	}
	if len(sink.messages) != 1 {
		t.Fatalf("cooldown should suppress second alert, messages=%+v", sink.messages)
	}
}

func TestChannelBalanceAutoRefresherUsesServerSideInterval(t *testing.T) {
	upstreamHits := make(chan struct{}, 4)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamHits <- struct{}{}
		writeJSON(w, http.StatusOK, map[string]any{"remaining": 8.8, "unit": "USD"})
	}))
	defer upstream.Close()

	store := &recordingAdminStore{
		balanceSettings: ChannelBalanceSettingsDTO{AutoRefreshMinutes: 1},
		balanceAccount: ChannelBalanceAccountDTO{
			ID: 1, Name: "服务端刷新账户", Type: "sub2api", BaseURL: upstream.URL, Key: "secret-key",
			Enabled: true, Unit: "USD", Threshold: 5,
		},
		balanceUpdated: make(chan struct{}, 1),
	}
	api := NewServer(ServerConfig{
		AdminToken: "secret-token",
		AdminStore: store,
		Notifier:   &recordingNotifier{},
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ticker := make(chan time.Time, 2)
	done := make(chan error, 1)
	go func() {
		done <- api.RunChannelBalanceAutoRefresher(ctx, ChannelBalanceAutoRefreshConfig{
			CheckInterval: 10 * time.Millisecond,
			NewTicker: func(time.Duration) balanceRefreshTicker {
				return fakeBalanceRefreshTicker{ch: ticker}
			},
			Logger: log.New(io.Discard, "", 0),
		})
	}()

	ticker <- time.Now()

	select {
	case <-upstreamHits:
	case <-time.After(time.Second):
		t.Fatal("server-side balance refresh did not call upstream")
	}
	select {
	case <-store.balanceUpdated:
	case <-time.After(time.Second):
		t.Fatal("balance was not updated by server refresher")
	}
	if store.balanceAccount.Balance != 8.8 || store.balanceAccount.BalanceUpdatedTime == 0 {
		t.Fatalf("balance was not updated by server refresher: %+v", store.balanceAccount)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("refresher stopped with error: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("refresher did not stop after context cancellation")
	}
}

func authed(handler http.Handler, method, path, body string) *httptest.ResponseRecorder {
	resp := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	req.Header.Set("Authorization", "Bearer secret-token")
	handler.ServeHTTP(resp, req)
	return resp
}

type recordingAdminStore struct {
	group              GroupConfigDTO
	dynamicGroup       DynamicGroupDTO
	dynamicGroupInput  DynamicGroupInput
	dynamicGroupID     string
	channel            ChannelConfigDTO
	runtime            RuntimeConfigDTO
	summary            DashboardSummaryDTO
	dashboard          DashboardDataDTO
	dashboardCalls     int
	groupTimelines     DashboardGroupTimelinesDTO
	groupTimelinesID   string
	balanceAccount     ChannelBalanceAccountDTO
	balanceAccounts    []ChannelBalanceAccountDTO
	balanceUpdated     chan struct{}
	balanceSettings    ChannelBalanceSettingsDTO
	costSources        []CostSyncSourceAccountDTO
	costOverview       CostManagementOverviewDTO
	costSettings       CostManagementSettingsDTO
	costSnapshots      []CostManagementAccountDTO
	costHistory        []CostManagementHistoryDTO
	dailyProfitIncome  DailyProfitIncomeDTO
	notificationConfig NotificationConfigDTO
	systemDiagnostics  SystemDiagnosticsDTO
	balanceDeleted     bool
}

func (s *recordingAdminStore) SystemDiagnostics(context.Context) (SystemDiagnosticsDTO, error) {
	return s.systemDiagnostics, nil
}

type statusSnapshotProvider struct {
	staticSnapshot
	status SnapshotStatusDTO
}

func (s statusSnapshotProvider) SnapshotStatus() SnapshotStatusDTO {
	return s.status
}

func (s *recordingAdminStore) GetGroupConfig(_ context.Context, groupID string) (GroupConfigDTO, error) {
	if s.group.GroupID == "" {
		s.group.GroupID = groupID
	}
	return s.group, nil
}

func (s *recordingAdminStore) SaveGroupConfig(_ context.Context, config GroupConfigDTO) error {
	s.group = config
	return nil
}

func (s *recordingAdminStore) CreateDynamicGroup(_ context.Context, input DynamicGroupInput) (DynamicGroupDTO, error) {
	s.dynamicGroupInput = input
	s.dynamicGroup = DynamicGroupDTO{ID: "group-new", Name: input.Name, Platform: input.Platform, RateMultiplier: input.RateMultiplier, AutoAssignAccountsByRate: input.AutoAssignAccountsByRate, AutoAssignMaxRate: input.AutoAssignMaxRate}
	return s.dynamicGroup, nil
}

func (s *recordingAdminStore) UpdateDynamicGroup(_ context.Context, groupID string, input DynamicGroupInput) (DynamicGroupDTO, error) {
	s.dynamicGroupID = groupID
	s.dynamicGroupInput = input
	s.dynamicGroup = DynamicGroupDTO{ID: groupID, Name: input.Name, Platform: input.Platform, RateMultiplier: input.RateMultiplier, AutoAssignAccountsByRate: input.AutoAssignAccountsByRate, AutoAssignMaxRate: input.AutoAssignMaxRate}
	return s.dynamicGroup, nil
}

func (s *recordingAdminStore) GetChannelConfig(_ context.Context, accountID string) (ChannelConfigDTO, error) {
	if s.channel.AccountID == "" {
		s.channel.AccountID = accountID
	}
	return s.channel, nil
}

func (s *recordingAdminStore) SaveChannelConfig(_ context.Context, config ChannelConfigDTO) error {
	s.channel = config
	return nil
}

func (s *recordingAdminStore) SetChannelScheduling(_ context.Context, accountID string, enabled bool) error {
	s.channel.AccountID = accountID
	s.channel.Enabled = enabled
	return nil
}

func (s *recordingAdminStore) SetChannelQuotaSuspension(_ context.Context, _ string, _ int64) error {
	return nil
}

func (s *recordingAdminStore) SetChannelDynamicGroupEnabled(_ context.Context, accountID string, enabled bool) error {
	s.channel.AccountID = accountID
	s.channel.ProbeAsClaudeCode = enabled
	return nil
}

func (s *recordingAdminStore) GetRuntimeConfig(context.Context) (RuntimeConfigDTO, error) {
	return s.runtime, nil
}

func (s *recordingAdminStore) SaveRuntimeConfig(_ context.Context, config RuntimeConfigDTO) error {
	s.runtime = config
	return nil
}

func (s *recordingAdminStore) DashboardSummary(context.Context) (DashboardSummaryDTO, error) {
	return s.summary, nil
}

func (s *recordingAdminStore) DashboardData(context.Context) (DashboardDataDTO, error) {
	s.dashboardCalls++
	return s.dashboard, nil
}

func (s *recordingAdminStore) DashboardGroupTimelines(_ context.Context, groupID string) (DashboardGroupTimelinesDTO, error) {
	s.groupTimelinesID = groupID
	return s.groupTimelines, nil
}

func (s *recordingAdminStore) ChannelBalanceOverview(context.Context) (ChannelBalanceOverviewDTO, error) {
	items := []ChannelBalanceAccountDTO{}
	for _, account := range s.balanceAccounts {
		if account.ID != 0 {
			items = append(items, sanitizeChannelBalanceAccount(account))
		}
	}
	if s.balanceAccount.ID != 0 {
		item := sanitizeChannelBalanceAccount(s.balanceAccount)
		items = append(items, item)
	}
	summary := ChannelBalanceSummaryDTO{Total: len(items)}
	for _, item := range items {
		if item.Enabled {
			summary.Monitored++
		}
		if item.LowBalance {
			summary.LowBalance++
		}
		if item.AlertEnabled {
			summary.AlertEnabled++
		}
		if item.BalanceUpdatedTime > summary.LastRefreshTime {
			summary.LastRefreshTime = item.BalanceUpdatedTime
		}
	}
	return ChannelBalanceOverviewDTO{Summary: summary, Settings: s.balanceSettings, Items: items}, nil
}

func (s *recordingAdminStore) SaveChannelBalanceSettings(_ context.Context, settings ChannelBalanceSettingsDTO) error {
	s.balanceSettings = settings
	return nil
}

func (s *recordingAdminStore) CreateChannelBalanceAccount(_ context.Context, account ChannelBalanceAccountDTO) (ChannelBalanceAccountDTO, error) {
	account.ID = 1
	s.balanceAccount = account
	return sanitizeChannelBalanceAccount(account), nil
}

func (s *recordingAdminStore) GetChannelBalanceAccount(_ context.Context, id int64) (ChannelBalanceAccountDTO, error) {
	for _, account := range s.balanceAccounts {
		if account.ID == id {
			return account, nil
		}
	}
	if s.balanceAccount.ID == 0 {
		s.balanceAccount.ID = id
	}
	return s.balanceAccount, nil
}

func (s *recordingAdminStore) UpdateChannelBalanceAccount(_ context.Context, id int64, account ChannelBalanceAccountDTO) (ChannelBalanceAccountDTO, error) {
	account.ID = id
	if account.Key == "" {
		account.Key = s.balanceAccount.Key
	}
	if account.Sub2APIPassword == "" {
		account.Sub2APIPassword = s.balanceAccount.Sub2APIPassword
	}
	s.balanceAccount = account
	return sanitizeChannelBalanceAccount(account), nil
}

func (s *recordingAdminStore) DeleteChannelBalanceAccount(_ context.Context, id int64) error {
	s.balanceDeleted = id == s.balanceAccount.ID
	s.balanceAccount = ChannelBalanceAccountDTO{}
	return nil
}

func (s *recordingAdminStore) UpdateChannelBalance(_ context.Context, id int64, balance float64, unit string, updatedAt int64) (ChannelBalanceAccountDTO, error) {
	s.balanceAccount.ID = id
	s.balanceAccount.Balance = balance
	s.balanceAccount.Unit = unit
	s.balanceAccount.BalanceUpdatedTime = updatedAt
	if s.balanceUpdated != nil {
		select {
		case s.balanceUpdated <- struct{}{}:
		default:
		}
	}
	return sanitizeChannelBalanceAccount(s.balanceAccount), nil
}

func (s *recordingAdminStore) GetNotificationConfig(context.Context) (NotificationConfigDTO, error) {
	return s.notificationConfig, nil
}

func (s *recordingAdminStore) SaveNotificationConfig(_ context.Context, config NotificationConfigDTO) error {
	s.notificationConfig = config
	return nil
}

func (s *recordingAdminStore) MarkChannelBalanceAlertSent(_ context.Context, id int64, sentAt int64) error {
	s.balanceAccount.ID = id
	s.balanceAccount.LastAlertTime = sentAt
	return nil
}

func (s *recordingAdminStore) SaveUpstreamCostSyncSettings(_ context.Context, settings UpstreamCostSyncSettingsDTO) error {
	s.balanceSettings.CostSyncIntervalMinutes = settings.IntervalMinutes
	return nil
}

func (s *recordingAdminStore) RecordUpstreamCostSyncResult(_ context.Context, id int64, success bool, message string, syncedAt int64) error {
	s.balanceAccount.ID = id
	s.balanceAccount.CostSyncLastSuccess = success
	s.balanceAccount.CostSyncLastMessage = message
	s.balanceAccount.CostSyncLastTime = syncedAt
	return nil
}

func (s *recordingAdminStore) ListCostSyncSourceAccounts(context.Context) ([]CostSyncSourceAccountDTO, error) {
	return s.costSources, nil
}

func (s *recordingAdminStore) CostManagementOverview(context.Context) (CostManagementOverviewDTO, error) {
	overview := s.costOverview
	if overview.Settings.AlertThresholdPercent == 0 {
		overview.Settings = s.costSettings
	}
	return overview, nil
}

func (s *recordingAdminStore) SaveCostManagementSettings(_ context.Context, settings CostManagementSettingsDTO) error {
	s.costSettings = settings
	s.balanceSettings.CostSyncIntervalMinutes = settings.IntervalMinutes
	return nil
}

func (s *recordingAdminStore) RecordCostSyncSnapshot(_ context.Context, account CostManagementAccountDTO, success bool, notified bool) error {
	s.costSnapshots = append(s.costSnapshots, account)
	s.costHistory = append(s.costHistory, CostManagementHistoryDTO{
		BalanceAccountID:    account.BalanceAccountID,
		BalanceAccountName:  account.BalanceAccountName,
		UpstreamType:        account.UpstreamType,
		BaseURL:             account.BaseURL,
		AccountID:           account.AccountID,
		AccountName:         account.AccountName,
		APIKeyFingerprint:   account.APIKeyFingerprint,
		GroupID:             account.GroupID,
		GroupName:           account.GroupName,
		NormalMultiplier:    account.NormalMultiplier,
		DedicatedMultiplier: account.DedicatedMultiplier,
		EffectiveMultiplier: account.EffectiveMultiplier,
		MultiplierSource:    account.MultiplierSource,
		RechargeMultiplier:  account.RechargeMultiplier,
		CalculatedCost:      account.CalculatedCost,
		PreviousCost:        account.PreviousCost,
		CurrentConfigCost:   account.CurrentConfigCost,
		ChangePercent:       account.ChangePercent,
		Status:              account.Status,
		Message:             account.Message,
		Locked:              account.Locked,
		Success:             success,
		Notified:            notified,
		SyncTime:            account.LastSyncTime,
	})
	return nil
}

func (s *recordingAdminStore) DeleteCostSyncSnapshot(_ context.Context, balanceAccountID int64, accountID string) error {
	filtered := s.costSnapshots[:0]
	for _, snapshot := range s.costSnapshots {
		if snapshot.BalanceAccountID != balanceAccountID || snapshot.AccountID != accountID {
			filtered = append(filtered, snapshot)
		}
	}
	s.costSnapshots = filtered
	return nil
}

func (s *recordingAdminStore) ListRecentCostSyncHistory(_ context.Context, _ CostManagementHistoryQueryDTO) ([]CostManagementHistoryDTO, error) {
	return s.costHistory, nil
}

type recordingNotifier struct {
	messages []NotificationMessage
}

func (n *recordingNotifier) Send(ctx context.Context, config NotificationConfigDTO, message NotificationMessage) error {
	n.messages = append(n.messages, message)
	return nil
}

type fakeBalanceRefreshTicker struct {
	ch <-chan time.Time
}

func (t fakeBalanceRefreshTicker) C() <-chan time.Time {
	return t.ch
}

func (t fakeBalanceRefreshTicker) Stop() {}

func readTestBody(t *testing.T, r *http.Request) string {
	t.Helper()
	body, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return string(body)
}

func intPtr(value int) *int {
	return &value
}
