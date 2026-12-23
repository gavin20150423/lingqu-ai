package httpapi

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pilot/core"
	"github.com/Wei-Shaw/sub2api/internal/pilot/runtime"
)

func signDispatchBody(secret, timestamp string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(timestamp))
	_, _ = mac.Write([]byte("\n"))
	_, _ = mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

func TestDispatchSharedSecretProtectsRuntimeEndpoints(t *testing.T) {
	secret := "dispatch-secret"
	body := []byte(`{"request_id":"req-auth","platform":"openai","group_id":"speed","model":"gpt-5"}`)
	api := NewServer(ServerConfig{DispatchSharedSecret: secret, Runtime: runtime.NewMemoryStore(), SnapshotProvider: staticSnapshot{}, EventSink: &recordingSink{}})
	request := httptest.NewRequest(http.MethodPost, "/v1/dispatch/select", bytes.NewReader(body))
	response := httptest.NewRecorder()
	api.ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("unsigned dispatch status=%d body=%s", response.Code, response.Body.String())
	}
	request = httptest.NewRequest(http.MethodPost, "/v1/dispatch/select", bytes.NewReader(body))
	timestamp := fmt.Sprintf("%d", time.Now().Unix())
	request.Header.Set("X-SubPilot-Timestamp", timestamp)
	request.Header.Set("X-SubPilot-Signature", signDispatchBody(secret, timestamp, body))
	response = httptest.NewRecorder()
	api.ServeHTTP(response, request)
	if response.Code == http.StatusUnauthorized {
		t.Fatalf("signed dispatch rejected: %s", response.Body.String())
	}
}

func TestDispatchSelectReturnsAccountLeaseAndBreakdown(t *testing.T) {
	rt := runtime.NewMemoryStore(runtime.WithNow(func() int64 { return 1000 }))
	api := NewServer(ServerConfig{
		Runtime:          rt,
		SnapshotProvider: staticSnapshot{snapshot: ChannelSnapshot{GroupID: "speed", Candidates: []core.ChannelCandidate{httpCandidate("acct_slow"), httpCandidate("acct_fast")}}},
		EventSink:        &recordingSink{},
	})

	body := `{"request_id":"req_1","platform":"openai","group_id":"speed","model":"gpt-5","session_key":"user-1","max_acceptable_ttft_ms":2500}`
	resp := httptest.NewRecorder()
	api.ServeHTTP(resp, httptest.NewRequest(http.MethodPost, "/v1/dispatch/select", bytes.NewBufferString(body)))

	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", resp.Code, resp.Body.String())
	}
	var got selectResponse
	if err := json.Unmarshal(resp.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if got.Decision != core.DecisionSelected || got.Account.ID != "acct_fast" {
		t.Fatalf("response = %+v", got)
	}
	if got.Lease.ID == "" {
		t.Fatalf("missing lease id: %+v", got)
	}
	if got.Reason != core.ReasonHighestScore {
		t.Fatalf("reason = %q", got.Reason)
	}
	if len(got.Scores) != 2 {
		t.Fatalf("scores length = %d, want 2", len(got.Scores))
	}
	if got.SkippedByReason == nil {
		t.Fatalf("missing skipped reasons")
	}
	if rt.Inflight("acct_fast") != 1 {
		t.Fatalf("runtime inflight = %d, want 1", rt.Inflight("acct_fast"))
	}
}

func TestDispatchSelectUsesRuntimeInflightBeforeChoosingCandidate(t *testing.T) {
	rt := runtime.NewMemoryStore(runtime.WithNow(func() int64 { return 1000 }))
	held := rt.AcquireLease("acct_fast", "already-held", 1, 60_000, runtime.LeaseMetadata{})
	if !held.Acquired {
		t.Fatal("failed to acquire setup lease")
	}
	api := NewServer(ServerConfig{
		Runtime: rt,
		SnapshotProvider: staticSnapshot{snapshot: ChannelSnapshot{GroupID: "speed", Candidates: []core.ChannelCandidate{
			withHTTPCandidate("acct_fast", func(c *core.ChannelCandidate) {
				c.MaxConcurrency = 1
				c.ManualPriority = 100
			}),
			withHTTPCandidate("acct_slow", func(c *core.ChannelCandidate) {
				c.MaxConcurrency = 1
			}),
		}}},
		EventSink: &recordingSink{},
	})

	resp := httptest.NewRecorder()
	api.ServeHTTP(resp, httptest.NewRequest(http.MethodPost, "/v1/dispatch/select", bytes.NewBufferString(`{"request_id":"req_runtime_capacity","platform":"openai","group_id":"speed","model":"gpt-5"}`)))
	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", resp.Code, resp.Body.String())
	}
	var got selectResponse
	if err := json.Unmarshal(resp.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if got.Account.ID != "acct_slow" {
		t.Fatalf("selected %q, want acct_slow after live inflight overlay: %+v", got.Account.ID, got)
	}
	if got.SkippedByReason["concurrency_full"] != 1 {
		t.Fatalf("skipped reasons = %+v", got.SkippedByReason)
	}
}

func TestDispatchSelectReturnsServiceUnavailableWhileSnapshotIsUnready(t *testing.T) {
	rt := runtime.NewMemoryStore()
	api := NewServer(ServerConfig{
		Runtime: rt,
		SnapshotProvider: statusSnapshot{
			ChannelSnapshot: ChannelSnapshot{GroupID: "speed", Candidates: []core.ChannelCandidate{httpCandidate("acct_fast")}},
			status:          SnapshotStatusDTO{Ready: false},
		},
		EventSink: &recordingSink{},
	})
	resp := httptest.NewRecorder()
	api.ServeHTTP(resp, httptest.NewRequest(http.MethodPost, "/v1/dispatch/select", bytes.NewBufferString(`{"request_id":"req_unready","platform":"openai","group_id":"speed","model":"gpt-5"}`)))
	if resp.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d body=%s", resp.Code, resp.Body.String())
	}
}

func TestDispatchSelectExcludesCallerFailedAccountsBeforeScoring(t *testing.T) {
	rt := runtime.NewMemoryStore(runtime.WithNow(func() int64 { return 1000 }))
	api := NewServer(ServerConfig{
		Runtime: rt,
		SnapshotProvider: staticSnapshot{snapshot: ChannelSnapshot{GroupID: "speed", Candidates: []core.ChannelCandidate{
			httpCandidate("acct_slow"),
			httpCandidate("acct_fast"),
		}}},
		EventSink: &recordingSink{},
	})

	body := `{"request_id":"req_excluded","platform":"openai","group_id":"speed","model":"gpt-5","excluded_account_ids":["acct_fast"]}`
	resp := httptest.NewRecorder()
	api.ServeHTTP(resp, httptest.NewRequest(http.MethodPost, "/v1/dispatch/select", bytes.NewBufferString(body)))

	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", resp.Code, resp.Body.String())
	}
	var got selectResponse
	if err := json.Unmarshal(resp.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if got.Decision != core.DecisionSelected || got.Account.ID != "acct_slow" {
		t.Fatalf("response = %+v", got)
	}
	if got.SkippedByReason["caller_excluded"] != 1 {
		t.Fatalf("skipped reasons = %+v", got.SkippedByReason)
	}
	if rt.Inflight("acct_fast") != 0 || rt.Inflight("acct_slow") != 1 {
		t.Fatalf("inflight fast=%d slow=%d", rt.Inflight("acct_fast"), rt.Inflight("acct_slow"))
	}
}

func TestDispatchSelectReturnsNoChannelWhenCallerExcludesAllAccounts(t *testing.T) {
	rt := runtime.NewMemoryStore(runtime.WithNow(func() int64 { return 1000 }))
	api := NewServer(ServerConfig{
		Runtime: rt,
		SnapshotProvider: staticSnapshot{snapshot: ChannelSnapshot{GroupID: "speed", Candidates: []core.ChannelCandidate{
			httpCandidate("acct_slow"),
			httpCandidate("acct_fast"),
		}}},
		EventSink: &recordingSink{},
	})

	body := `{"request_id":"req_all_excluded","platform":"openai","group_id":"speed","model":"gpt-5","excluded_account_ids":["acct_slow","acct_fast"]}`
	resp := httptest.NewRecorder()
	api.ServeHTTP(resp, httptest.NewRequest(http.MethodPost, "/v1/dispatch/select", bytes.NewBufferString(body)))

	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", resp.Code, resp.Body.String())
	}
	var got selectResponse
	if err := json.Unmarshal(resp.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if got.Decision != core.DecisionNoChannel || got.Reason != core.ReasonNoDispatchableChannel || got.Account.ID != "" || got.Lease.ID != "" {
		t.Fatalf("response = %+v, want no channel without reusing an excluded account", got)
	}
	if got.SkippedByReason["caller_excluded"] != 2 {
		t.Fatalf("skipped reasons = %+v", got.SkippedByReason)
	}
	if rt.Inflight("acct_slow") != 0 || rt.Inflight("acct_fast") != 0 {
		t.Fatalf("excluded accounts received leases: slow=%d fast=%d", rt.Inflight("acct_slow"), rt.Inflight("acct_fast"))
	}
}

func TestForcedAccountSuccessDoesNotStickyAfterLeaseExpiresAndHealthyAccountRecovers(t *testing.T) {
	now := core.NowMS()
	rt := runtime.NewMemoryStore(runtime.WithNow(func() int64 { return now }))
	fallbackSuccessAge := int64(1000)
	recoveredSuccessAge := int64(10_000)
	provider := &sequenceSnapshot{snapshots: []ChannelSnapshot{
		{
			GroupID: "speed",
			Candidates: []core.ChannelCandidate{
				withHTTPCandidate("acct_fallback", func(c *core.ChannelCandidate) {
					c.LastSuccessAgeMS = &fallbackSuccessAge
					c.HealthStatus = core.HealthSuspect
					c.LastErrorType = core.ErrAuthError
				}),
				withHTTPCandidate("acct_recovered", func(c *core.ChannelCandidate) {
					c.LastSuccessAgeMS = &recoveredSuccessAge
					c.ManualPriority = 50
				}),
			},
		},
		{
			GroupID: "speed",
			Candidates: []core.ChannelCandidate{
				withHTTPCandidate("acct_fallback", func(c *core.ChannelCandidate) {}),
				withHTTPCandidate("acct_recovered", func(c *core.ChannelCandidate) {
					c.ManualPriority = 50
				}),
			},
		},
	}}
	api := NewServer(ServerConfig{Runtime: rt, SnapshotProvider: provider, EventSink: &recordingSink{}})

	firstResp := httptest.NewRecorder()
	api.ServeHTTP(firstResp, httptest.NewRequest(http.MethodPost, "/v1/dispatch/select", bytes.NewBufferString(
		`{"request_id":"req_fallback","platform":"openai","group_id":"speed","model":"gpt-5","session_key":"user-1","lease_ttl_ms":100,"forced_account_id":"acct_fallback","forced_fallback":"reject","excluded_account_ids":["acct_recovered"]}`,
	)))
	if firstResp.Code != http.StatusOK {
		t.Fatalf("first select status = %d body=%s", firstResp.Code, firstResp.Body.String())
	}
	var first selectResponse
	if err := json.Unmarshal(firstResp.Body.Bytes(), &first); err != nil {
		t.Fatalf("decode first response: %v", err)
	}
	if first.Reason != core.ReasonLastResort || first.Account.ID != "acct_fallback" {
		t.Fatalf("first selection = %+v, want explicitly forced acct_fallback", first)
	}

	// Force the active concurrency lease through expiry cleanup before the
	// delayed success report arrives. The selection reason must survive it.
	now += 1500
	if got := rt.Inflight("acct_fallback"); got != 0 {
		t.Fatalf("fallback inflight after TTL = %d, want 0", got)
	}
	reportBody := `{"request_id":"req_fallback","lease_id":"` + first.Lease.ID + `","platform":"openai","group_id":"speed","model":"gpt-5","session_key":"user-1","account_id":"acct_fallback"}`
	reportResp := httptest.NewRecorder()
	api.ServeHTTP(reportResp, httptest.NewRequest(http.MethodPost, "/v1/dispatch/report-success", bytes.NewBufferString(reportBody)))
	if reportResp.Code != http.StatusNoContent {
		t.Fatalf("report status = %d body=%s", reportResp.Code, reportResp.Body.String())
	}
	stickyKey := "openai:speed::gpt-5:user-1"
	if sticky, ok := rt.GetSticky(stickyKey); ok {
		t.Fatalf("last-resort success wrote sticky: %+v", sticky)
	}

	// Success reporters may retry after losing the response. Releasing the lease is
	// idempotent, and a duplicate report must not turn the emergency account sticky.
	retryResp := httptest.NewRecorder()
	api.ServeHTTP(retryResp, httptest.NewRequest(http.MethodPost, "/v1/dispatch/report-success", bytes.NewBufferString(reportBody)))
	if retryResp.Code != http.StatusNoContent {
		t.Fatalf("retry report status = %d body=%s", retryResp.Code, retryResp.Body.String())
	}
	if sticky, ok := rt.GetSticky(stickyKey); ok {
		t.Fatalf("duplicate last-resort success wrote sticky: %+v", sticky)
	}

	secondResp := httptest.NewRecorder()
	api.ServeHTTP(secondResp, httptest.NewRequest(http.MethodPost, "/v1/dispatch/select", bytes.NewBufferString(
		`{"request_id":"req_recovered","platform":"openai","group_id":"speed","model":"gpt-5","session_key":"user-1"}`,
	)))
	if secondResp.Code != http.StatusOK {
		t.Fatalf("second select status = %d body=%s", secondResp.Code, secondResp.Body.String())
	}
	var second selectResponse
	if err := json.Unmarshal(secondResp.Body.Bytes(), &second); err != nil {
		t.Fatalf("decode second response: %v", err)
	}
	if second.Account.ID != "acct_recovered" {
		t.Fatalf("second selection = %+v, want recovered account without fallback sticky", second)
	}
}

func TestDispatchSelectRecordsRecentDecisionForDashboard(t *testing.T) {
	rt := runtime.NewMemoryStore(runtime.WithNow(func() int64 { return 1000 }))
	slowCost := 0.08
	fastCost := 0.07
	api := NewServer(ServerConfig{
		AdminToken: "secret-token",
		Runtime:    rt,
		SnapshotProvider: staticSnapshot{snapshot: ChannelSnapshot{GroupID: "speed", GroupName: "速度专线", Candidates: []core.ChannelCandidate{
			withHTTPCandidate("acct_slow", func(c *core.ChannelCandidate) {
				c.Name = "慢速线路"
				c.CostCNYPerOfficialUSD = &slowCost
			}),
			withHTTPCandidate("acct_fast", func(c *core.ChannelCandidate) {
				c.Name = "快速线路"
				c.CostCNYPerOfficialUSD = &fastCost
			}),
		}}},
		AdminStore: &recordingAdminStore{dashboard: DashboardDataDTO{
			Channels: []DashboardChannelDTO{
				{ID: "acct_slow", Name: "慢速线路", Group: DashboardGroupDTO{ID: "speed", Name: "速度专线"}},
				{ID: "acct_fast", Name: "快速线路", Group: DashboardGroupDTO{ID: "speed", Name: "速度专线"}},
			},
		}},
		EventSink: &recordingSink{},
	})

	body := `{"request_id":"req_decision","platform":"openai","group_id":"speed","model":"gpt-5","max_acceptable_ttft_ms":2500}`
	selectResp := httptest.NewRecorder()
	api.ServeHTTP(selectResp, httptest.NewRequest(http.MethodPost, "/v1/dispatch/select", bytes.NewBufferString(body)))
	if selectResp.Code != http.StatusOK {
		t.Fatalf("select status = %d body=%s", selectResp.Code, selectResp.Body.String())
	}

	dashboardResp := authed(api, http.MethodGet, "/api/admin/dashboard", "")
	if dashboardResp.Code != http.StatusOK {
		t.Fatalf("dashboard status = %d body=%s", dashboardResp.Code, dashboardResp.Body.String())
	}
	var dashboard DashboardDataDTO
	if err := json.Unmarshal(dashboardResp.Body.Bytes(), &dashboard); err != nil {
		t.Fatalf("decode dashboard: %v", err)
	}
	if len(dashboard.RecentDecisions) != 1 {
		t.Fatalf("recent decisions len = %d, want 1: %+v", len(dashboard.RecentDecisions), dashboard.RecentDecisions)
	}
	decision := dashboard.RecentDecisions[0]
	if decision.RequestID != "req_decision" || decision.SelectedAccountID != "acct_fast" || decision.GroupID != "speed" || decision.Decision != core.DecisionSelected {
		t.Fatalf("recent decision = %+v", decision)
	}
	if decision.GroupName != "速度专线" {
		t.Fatalf("recent decision group name = %q, want 速度专线", decision.GroupName)
	}
	if len(decision.Scores) != 2 {
		t.Fatalf("decision scores len = %d, want 2", len(decision.Scores))
	}
	fastScore := decision.Scores[0]
	if fastScore.AccountID != "acct_fast" || fastScore.AccountName != "快速线路" {
		t.Fatalf("fast score identity = %+v", fastScore)
	}
	if fastScore.CostCNYPerUSD == nil || *fastScore.CostCNYPerUSD != fastCost {
		t.Fatalf("fast score cost = %+v, want %v", fastScore.CostCNYPerUSD, fastCost)
	}
	if len(dashboard.Channels) != 2 {
		t.Fatalf("dashboard channels len = %d, want 2", len(dashboard.Channels))
	}
	if dashboard.Channels[0].IsDispatching {
		t.Fatalf("slow channel should not be marked dispatching: %+v", dashboard.Channels[0])
	}
	if !dashboard.Channels[1].IsDispatching {
		t.Fatalf("fast channel should be marked dispatching: %+v", dashboard.Channels[1])
	}
}

// TestDispatchSelectSurfacesWhyACandidateWasExcluded 覆盖"最便宜的账号为什么没被
// 选中"这条排障链路：调用方排除的账号必须同时出现在 /select 响应的
// excluded_accounts 和决策记录里，并且带上可读的原因。
func TestDispatchSelectSurfacesWhyACandidateWasExcluded(t *testing.T) {
	rt := runtime.NewMemoryStore(runtime.WithNow(func() int64 { return 1000 }))
	cheapCost := 0.02
	priceyCost := 0.09
	api := NewServer(ServerConfig{
		AdminToken: "secret-token",
		Runtime:    rt,
		SnapshotProvider: staticSnapshot{snapshot: ChannelSnapshot{GroupID: "speed", GroupName: "速度专线", Candidates: []core.ChannelCandidate{
			withHTTPCandidate("acct_cheapest", func(c *core.ChannelCandidate) {
				c.Name = "最便宜线路"
				c.CostCNYPerOfficialUSD = &cheapCost
			}),
			withHTTPCandidate("acct_pricey", func(c *core.ChannelCandidate) {
				c.Name = "较贵线路"
				c.CostCNYPerOfficialUSD = &priceyCost
			}),
		}}},
		EventSink: &recordingSink{},
	})

	body := `{"request_id":"req_excluded","platform":"openai","group_id":"speed","model":"gpt-5","max_acceptable_ttft_ms":2500,"excluded_account_ids":["acct_cheapest"]}`
	recorder := httptest.NewRecorder()
	api.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/v1/dispatch/select", bytes.NewBufferString(body)))
	if recorder.Code != http.StatusOK {
		t.Fatalf("select status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	var selected selectResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &selected); err != nil {
		t.Fatalf("decode select response: %v", err)
	}
	if selected.Account.ID != "acct_pricey" {
		t.Fatalf("selected = %+v, want the only non-excluded account", selected)
	}
	if reason := selected.ExcludedAccounts["acct_cheapest"]; reason != "caller_excluded" {
		t.Fatalf("excluded_accounts[acct_cheapest] = %q, want caller_excluded (%+v)", reason, selected.ExcludedAccounts)
	}

	// 同一份原因必须写进决策记录，否则抽屉里看不到。
	var decision *DashboardDecisionDTO
	for index := range api.decisions.items {
		if api.decisions.items[index].RequestID == "req_excluded" {
			decision = &api.decisions.items[index]
			break
		}
	}
	if decision == nil {
		t.Fatal("decision log did not record the select request")
	}
	if len(decision.ExcludedAccounts) != 1 {
		t.Fatalf("decision excluded accounts = %+v, want exactly the caller-excluded account", decision.ExcludedAccounts)
	}
	excluded := decision.ExcludedAccounts[0]
	if excluded.AccountID != "acct_cheapest" || excluded.Reason != "caller_excluded" || excluded.AccountName != "最便宜线路" {
		t.Fatalf("decision excluded account = %+v", excluded)
	}
	if excluded.CostCNYPerUSD == nil || *excluded.CostCNYPerUSD != cheapCost {
		t.Fatalf("decision excluded cost = %+v, want %v", excluded.CostCNYPerUSD, cheapCost)
	}
}

func TestDispatchRecordsReportShowsSwitchesWithinSelectedWindow(t *testing.T) {
	rt := runtime.NewMemoryStore(runtime.WithNow(func() int64 { return 1000 }))
	cheap := 0.07
	expensive := 0.12
	api := NewServer(ServerConfig{
		AdminToken: "secret-token",
		Runtime:    rt,
		SnapshotProvider: &sequenceSnapshot{snapshots: []ChannelSnapshot{
			{
				GroupID:   "speed",
				GroupName: "速度专线",
				Candidates: []core.ChannelCandidate{
					withHTTPCandidate("acct_a", func(c *core.ChannelCandidate) {
						c.Name = "线路 A"
						c.ManualPriority = 80
						c.CostCNYPerOfficialUSD = &expensive
					}),
					withHTTPCandidate("acct_b", func(c *core.ChannelCandidate) {
						c.Name = "线路 B"
						c.ManualPriority = 10
						c.CostCNYPerOfficialUSD = &cheap
					}),
				},
			},
			{
				GroupID:   "speed",
				GroupName: "速度专线",
				Candidates: []core.ChannelCandidate{
					withHTTPCandidate("acct_a", func(c *core.ChannelCandidate) {
						c.Name = "线路 A"
						c.ManualPriority = 0
						c.CostCNYPerOfficialUSD = &expensive
					}),
					withHTTPCandidate("acct_b", func(c *core.ChannelCandidate) {
						c.Name = "线路 B"
						c.ManualPriority = 90
						c.CostCNYPerOfficialUSD = &cheap
					}),
				},
			},
		}},
		AdminStore: &recordingAdminStore{dashboard: DashboardDataDTO{}},
		EventSink:  &recordingSink{},
	})

	api.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/v1/dispatch/select", bytes.NewBufferString(`{"request_id":"req_old","platform":"openai","group_id":"speed","model":"gpt-5"}`)))
	selectedResp := httptest.NewRecorder()
	api.ServeHTTP(selectedResp, httptest.NewRequest(http.MethodPost, "/v1/dispatch/select", bytes.NewBufferString(`{"request_id":"req_new","platform":"openai","group_id":"speed","model":"gpt-5"}`)))
	var selected selectResponse
	if err := json.Unmarshal(selectedResp.Body.Bytes(), &selected); err != nil {
		t.Fatalf("decode selected response: %v", err)
	}
	reportBody, _ := json.Marshal(map[string]any{
		"request_id": "req_new", "lease_id": selected.Lease.ID, "account_id": selected.Account.ID,
		"platform": "openai", "group_id": "speed", "model": "gpt-5", "latency_ms": 1234,
	})
	reportResp := httptest.NewRecorder()
	api.ServeHTTP(reportResp, httptest.NewRequest(http.MethodPost, "/v1/dispatch/report-success", bytes.NewReader(reportBody)))
	if reportResp.Code != http.StatusNoContent {
		t.Fatalf("report success status = %d body=%s", reportResp.Code, reportResp.Body.String())
	}

	resp := authed(api, http.MethodGet, "/v1/admin/dispatch-records?group_id=speed&hours=1", "")
	if resp.Code != http.StatusOK {
		t.Fatalf("records status = %d body=%s", resp.Code, resp.Body.String())
	}
	var report DispatchRecordReportDTO
	if err := json.Unmarshal(resp.Body.Bytes(), &report); err != nil {
		t.Fatalf("decode report: %v", err)
	}
	if report.RangeHours != 1 || report.GroupID != "speed" {
		t.Fatalf("report filters = %+v", report)
	}
	if report.Summary.TotalDecisions != 2 || report.Summary.Switches != 1 || report.Summary.CostDownSwitches != 1 {
		t.Fatalf("summary = %+v", report.Summary)
	}
	if report.Summary.SwitchesReported != 1 || report.Summary.SwitchSuccesses != 1 || report.Summary.SwitchSuccessRate != 100 || report.Summary.P95LatencyMS != 1234 {
		t.Fatalf("switch outcome metrics = %+v", report.Summary)
	}
	if len(report.Records) != 2 {
		t.Fatalf("records len = %d, want 2: %+v", len(report.Records), report.Records)
	}
	latest := report.Records[0]
	if latest.RequestID != "req_new" || latest.PreviousAccountID != "acct_a" || latest.SelectedAccountID != "acct_b" {
		t.Fatalf("latest record = %+v", latest)
	}
	if latest.GroupName != "速度专线" {
		t.Fatalf("latest group name = %q, want 速度专线", latest.GroupName)
	}
	if latest.PreviousCostCNYPerUSD == nil || latest.SelectedCostCNYPerUSD == nil || *latest.PreviousCostCNYPerUSD != expensive || *latest.SelectedCostCNYPerUSD != cheap {
		t.Fatalf("cost change = %+v -> %+v", latest.PreviousCostCNYPerUSD, latest.SelectedCostCNYPerUSD)
	}
	if latest.ReasonText == "" || latest.ChangeType != "switch" {
		t.Fatalf("reason/change = %+v", latest)
	}
}

func TestDispatchSelectFailsOpenWhenDispatchDisabled(t *testing.T) {
	rt := runtime.NewMemoryStore(runtime.WithNow(func() int64 { return 1000 }))
	api := NewServer(ServerConfig{
		Runtime: rt,
		SnapshotProvider: staticSnapshot{snapshot: ChannelSnapshot{
			GroupID:          "speed",
			DispatchDisabled: true,
			Candidates:       []core.ChannelCandidate{httpCandidate("acct_fast")},
		}},
		EventSink: &recordingSink{},
	})

	resp := httptest.NewRecorder()
	api.ServeHTTP(resp, httptest.NewRequest(http.MethodPost, "/v1/dispatch/select", bytes.NewBufferString(`{"request_id":"req_1","platform":"openai","group_id":"speed","model":"gpt-5"}`)))

	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", resp.Code, resp.Body.String())
	}
	var got selectResponse
	if err := json.Unmarshal(resp.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if got.Decision != core.DecisionNoChannel || got.Reason != core.ReasonNoDispatchableChannel {
		t.Fatalf("response = %+v", got)
	}
	if got.SkippedByReason["dispatch_disabled"] != 1 {
		t.Fatalf("skipped reasons = %+v", got.SkippedByReason)
	}
	if rt.Inflight("acct_fast") != 0 {
		t.Fatalf("dispatch should not acquire lease when disabled")
	}
}

func TestSuggestedRetryAfterMSBoundedByReason(t *testing.T) {
	cases := []struct {
		name    string
		skipped map[string]int
		want    int64
	}{
		{name: "retry budget exhausted never retries", skipped: map[string]int{"retry_budget_exhausted": 1}, want: 0},
		{name: "dispatch disabled never retries", skipped: map[string]int{"dispatch_disabled": 1}, want: 0},
		{name: "evidence gathering waits for a probe tick", skipped: map[string]int{"probing": 1}, want: 1500},
		{name: "capacity waits only a short jitter", skipped: map[string]int{"concurrency_full": 2}, want: 200},
		{name: "lease contention waits only a short jitter", skipped: map[string]int{"lease_unavailable": 1}, want: 200},
		{name: "unknown no_channel still backs off", skipped: map[string]int{}, want: 300},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if got := suggestedRetryAfterMS(test.skipped); got != test.want {
				t.Fatalf("suggestedRetryAfterMS(%v) = %d, want %d", test.skipped, got, test.want)
			}
		})
	}
}

func TestDispatchSelectSuggestsBackoffWhenEveryCandidateIsBusy(t *testing.T) {
	rt := runtime.NewMemoryStore(runtime.WithNow(func() int64 { return 3000 }))
	api := NewServer(ServerConfig{
		Runtime: rt,
		SnapshotProvider: staticSnapshot{snapshot: ChannelSnapshot{GroupID: "speed", Candidates: []core.ChannelCandidate{
			withHTTPCandidate("acct_busy", func(c *core.ChannelCandidate) {
				// MaxConcurrency == Inflight 表示这个候选此刻没有任何空位，调度
				// 会把它记成 concurrency_full，而不是去抢一个注定失败的 lease。
				c.MaxConcurrency = 1
				c.Inflight = 1
			}),
		}}},
		EventSink: &recordingSink{},
	})

	resp := httptest.NewRecorder()
	api.ServeHTTP(resp, httptest.NewRequest(http.MethodPost, "/v1/dispatch/select", bytes.NewBufferString(`{"request_id":"req_busy","platform":"openai","group_id":"speed","model":"gpt-5"}`)))

	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", resp.Code, resp.Body.String())
	}
	var got selectResponse
	if err := json.Unmarshal(resp.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if got.Decision != core.DecisionNoChannel {
		t.Fatalf("expected no_channel, got %+v", got)
	}
	if got.SkippedByReason["concurrency_full"] != 1 {
		t.Fatalf("skipped reasons = %+v", got.SkippedByReason)
	}
	if got.RetryAfterMS != 200 {
		t.Fatalf("retry_after_ms = %d, want 200 (body=%s)", got.RetryAfterMS, resp.Body.String())
	}
}

// 用户报告的场景：忙时段连续拿到 no_channel，几百毫秒内就把 max_attempts 烧完，
// 之后即使容量空出来也会被 retry_budget_exhausted 硬拒。no_channel 没有派出任何
// 账号，不该消耗尝试预算；真正派出账号（拿到 lease）才计数。
func TestDispatchSelectNoChannelDoesNotConsumeAttemptBudget(t *testing.T) {
	rt := runtime.NewMemoryStore(runtime.WithNow(func() int64 { return 4000 }))
	api := NewServer(ServerConfig{
		Runtime: rt,
		SnapshotProvider: staticSnapshot{snapshot: ChannelSnapshot{GroupID: "speed", Candidates: []core.ChannelCandidate{
			withHTTPCandidate("acct_only", func(c *core.ChannelCandidate) { c.MaxConcurrency = 1 }),
		}}},
		EventSink: &recordingSink{},
	})

	// 另一个请求占住这个账号唯一的并发位，本请求只会拿到 concurrency_full。
	holder := rt.AcquireLease("acct_only", "req_holder", 1, 60_000, runtime.LeaseMetadata{})
	if !holder.Acquired {
		t.Fatal("failed to hold the only concurrency slot")
	}

	body := `{"request_id":"req_squeeze","platform":"openai","group_id":"speed","model":"gpt-5","max_attempts":1}`
	for i := 0; i < 3; i++ {
		resp := httptest.NewRecorder()
		api.ServeHTTP(resp, httptest.NewRequest(http.MethodPost, "/v1/dispatch/select", bytes.NewBufferString(body)))
		var got selectResponse
		if err := json.Unmarshal(resp.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got.Decision != core.DecisionNoChannel || got.SkippedByReason["concurrency_full"] == 0 {
			t.Fatalf("select #%d = %+v, want no_channel/concurrency_full", i+1, got)
		}
		if got.RetryPolicy.Exhausted {
			t.Fatalf("select #%d exhausted the attempt budget although nothing was dispatched: %+v", i+1, got.RetryPolicy)
		}
	}

	rt.ReleaseLease(holder.LeaseID)

	resp := httptest.NewRecorder()
	api.ServeHTTP(resp, httptest.NewRequest(http.MethodPost, "/v1/dispatch/select", bytes.NewBufferString(body)))
	var got selectResponse
	if err := json.Unmarshal(resp.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Account.ID != "acct_only" {
		t.Fatalf("capacity freed but the request was still refused: %+v", got)
	}
	if got.RetryPolicy.Attempt != 1 || got.RetryPolicy.RemainingAttempts != 0 {
		t.Fatalf("retry policy = %+v, want attempt 1/1", got.RetryPolicy)
	}
}

func TestDispatchSelectRetriesWhenSelectedLeaseCannotBeAcquired(t *testing.T) {
	rt := &flakyRuntime{base: runtime.NewMemoryStore(runtime.WithNow(func() int64 { return 2000 })), failAccount: "acct_fast"}
	api := NewServer(ServerConfig{
		Runtime: rt,
		SnapshotProvider: staticSnapshot{snapshot: ChannelSnapshot{GroupID: "speed", Candidates: []core.ChannelCandidate{
			withHTTPCandidate("acct_slow", func(c *core.ChannelCandidate) {
				c.ManualPriority = 20
			}),
			withHTTPCandidate("acct_fast", func(c *core.ChannelCandidate) {
				c.ManualPriority = 100
				c.MaxConcurrency = 1
			}),
		}}},
		EventSink: &recordingSink{},
	})

	resp := httptest.NewRecorder()
	api.ServeHTTP(resp, httptest.NewRequest(http.MethodPost, "/v1/dispatch/select", bytes.NewBufferString(`{"request_id":"req_2","platform":"openai","group_id":"speed","model":"gpt-5","max_acceptable_ttft_ms":2500}`)))

	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", resp.Code, resp.Body.String())
	}
	var got selectResponse
	if err := json.Unmarshal(resp.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if got.Account.ID != "acct_slow" {
		t.Fatalf("selected account = %q, want acct_slow; response=%+v", got.Account.ID, got)
	}
	if got.SkippedByReason["lease_unavailable"] != 1 {
		t.Fatalf("lease_unavailable skips = %d", got.SkippedByReason["lease_unavailable"])
	}
}

// 多个候选接连抢 lease 失败时，skipped_by_reason 只应该反映"被 lease 排除的
// 账号总数"，不能随重试轮数膨胀。这个用例用 3 个候选、前两个各失败一次：
// 轮 1 排除 0 个、轮 2 排除 1 个、轮 3 排除 2 个，正确值是 2；旧实现按轮
// 求和会得到 0+1+2=3。
func TestDispatchSelectLeaseSkipsDoNotInflateAcrossRetries(t *testing.T) {
	rt := &partialFlakyRuntime{
		base:   runtime.NewMemoryStore(runtime.WithNow(func() int64 { return 2000 })),
		failOn: map[string]bool{"acct_a": true, "acct_b": true},
	}
	api := NewServer(ServerConfig{
		Runtime: rt,
		SnapshotProvider: staticSnapshot{snapshot: ChannelSnapshot{GroupID: "speed", Candidates: []core.ChannelCandidate{
			withHTTPCandidate("acct_a", func(c *core.ChannelCandidate) {
				c.ManualPriority = 100
				c.MaxConcurrency = 1
			}),
			withHTTPCandidate("acct_b", func(c *core.ChannelCandidate) {
				c.ManualPriority = 90
				c.MaxConcurrency = 1
			}),
			withHTTPCandidate("acct_c", func(c *core.ChannelCandidate) {
				c.ManualPriority = 80
				c.MaxConcurrency = 1
			}),
		}}},
		EventSink: &recordingSink{},
	})

	resp := httptest.NewRecorder()
	api.ServeHTTP(resp, httptest.NewRequest(http.MethodPost, "/v1/dispatch/select", bytes.NewBufferString(`{"request_id":"req_inflate","platform":"openai","group_id":"speed","model":"gpt-5","max_acceptable_ttft_ms":2500}`)))

	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", resp.Code, resp.Body.String())
	}
	var got selectResponse
	if err := json.Unmarshal(resp.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if got.Account.ID != "acct_c" {
		t.Fatalf("selected account = %q, want acct_c; response=%+v", got.Account.ID, got)
	}
	if got.SkippedByReason["lease_unavailable"] != 2 {
		t.Fatalf("lease_unavailable skips = %d, want 2 (body=%s)", got.SkippedByReason["lease_unavailable"], resp.Body.String())
	}
}

func TestDispatchSelectUsesAPIKeyResolvedGroupFromSnapshot(t *testing.T) {
	now := core.NowMS()
	rt := runtime.NewMemoryStore(runtime.WithNow(func() int64 { return now }))
	rt.SetSticky("openai:speed:key_123:gpt-5:user-1", "acct_sticky", 60_000)
	provider := &recordingSnapshot{
		snapshot: ChannelSnapshot{
			GroupID: "speed",
			Candidates: []core.ChannelCandidate{
				httpCandidate("acct_fast"),
				withHTTPCandidate("acct_sticky", func(c *core.ChannelCandidate) {
					c.ManualPriority = 0
				}),
			},
		},
	}
	api := NewServer(ServerConfig{
		Runtime:          rt,
		SnapshotProvider: provider,
		EventSink:        &recordingSink{},
	})

	resp := httptest.NewRecorder()
	body := `{"request_id":"req_api_key","platform":"openai","api_key_id":"key_123","model":"gpt-5","session_key":"user-1"}`
	api.ServeHTTP(resp, httptest.NewRequest(http.MethodPost, "/v1/dispatch/select", bytes.NewBufferString(body)))

	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", resp.Code, resp.Body.String())
	}
	if provider.query.APIKeyID != "key_123" || provider.query.GroupID != "" {
		t.Fatalf("snapshot query = %+v", provider.query)
	}
	var got selectResponse
	if err := json.Unmarshal(resp.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if got.Account.ID != "acct_sticky" || got.Reason != core.ReasonSticky {
		t.Fatalf("response = %+v", got)
	}
	if got.GroupID != "speed" {
		t.Fatalf("response group_id = %q, want speed", got.GroupID)
	}
	api.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/v1/dispatch/report-success", bytes.NewBufferString(`{"request_id":"req_api_key","lease_id":"`+got.Lease.ID+`","platform":"openai","api_key_id":"key_123","group_id":"speed","model":"gpt-5","session_key":"user-1","account_id":"acct_fast"}`)))
	if _, ok := rt.GetSticky("openai:speed:key_123:gpt-5:user-1"); !ok {
		t.Fatalf("sticky was not written with resolved group id")
	}
}

func TestDispatchSelectAppliesSnapshotGroupPolicy(t *testing.T) {
	rt := runtime.NewMemoryStore()
	api := NewServer(ServerConfig{
		Runtime: rt,
		SnapshotProvider: staticSnapshot{snapshot: ChannelSnapshot{
			GroupID: "speed",
			GroupConfig: GroupConfigDTO{
				GroupID:             "speed",
				Enabled:             true,
				MaxAcceptableTTFTMS: 800,
				ForcedAccountID:     "acct_forced",
				ForcedFallback:      "reject",
				StickyTTLMS:         12345,
			},
			Candidates: []core.ChannelCandidate{
				withHTTPCandidate("acct_fast", func(c *core.ChannelCandidate) {
					c.ManualPriority = 100
				}),
				withHTTPCandidate("acct_forced", func(c *core.ChannelCandidate) {
					c.ManualPriority = 0
				}),
			},
		}},
		EventSink: &recordingSink{},
	})

	resp := httptest.NewRecorder()
	body := `{"request_id":"req_group_policy","platform":"openai","api_key_id":"key_123","model":"gpt-5"}`
	api.ServeHTTP(resp, httptest.NewRequest(http.MethodPost, "/v1/dispatch/select", bytes.NewBufferString(body)))

	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", resp.Code, resp.Body.String())
	}
	var got selectResponse
	if err := json.Unmarshal(resp.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if got.Account.ID != "acct_forced" || got.Reason != core.ReasonForcedAccount {
		t.Fatalf("response = %+v", got)
	}
}

func TestDispatchSelectReturnsNoChannelWhenSnapshotGroupDisabled(t *testing.T) {
	rt := runtime.NewMemoryStore()
	api := NewServer(ServerConfig{
		Runtime: rt,
		SnapshotProvider: staticSnapshot{snapshot: ChannelSnapshot{
			GroupID: "speed",
			GroupConfig: GroupConfigDTO{
				GroupID: "speed",
				Enabled: false,
			},
			Candidates: []core.ChannelCandidate{httpCandidate("acct_fast")},
		}},
		EventSink: &recordingSink{},
	})

	resp := httptest.NewRecorder()
	body := `{"request_id":"req_group_disabled","platform":"openai","api_key_id":"key_123","model":"gpt-5"}`
	api.ServeHTTP(resp, httptest.NewRequest(http.MethodPost, "/v1/dispatch/select", bytes.NewBufferString(body)))

	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", resp.Code, resp.Body.String())
	}
	var got selectResponse
	if err := json.Unmarshal(resp.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if got.Decision != core.DecisionNoChannel || got.Reason != core.ReasonNoDispatchableChannel {
		t.Fatalf("response = %+v", got)
	}
	if got.SkippedByReason["group_disabled"] != 1 {
		t.Fatalf("group_disabled skips = %d", got.SkippedByReason["group_disabled"])
	}
}

func TestDispatchSelectTreatsStrictForcedFallbackAsReject(t *testing.T) {
	rt := runtime.NewMemoryStore()
	api := NewServer(ServerConfig{
		Runtime: rt,
		SnapshotProvider: staticSnapshot{snapshot: ChannelSnapshot{
			GroupID: "speed",
			GroupConfig: GroupConfigDTO{
				GroupID:         "speed",
				Enabled:         true,
				ForcedAccountID: "acct_missing",
				ForcedFallback:  "strict",
			},
			Candidates: []core.ChannelCandidate{httpCandidate("acct_fast")},
		}},
		EventSink: &recordingSink{},
	})

	resp := httptest.NewRecorder()
	body := `{"request_id":"req_strict_forced","platform":"openai","api_key_id":"key_123","model":"gpt-5"}`
	api.ServeHTTP(resp, httptest.NewRequest(http.MethodPost, "/v1/dispatch/select", bytes.NewBufferString(body)))

	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", resp.Code, resp.Body.String())
	}
	var got selectResponse
	if err := json.Unmarshal(resp.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if got.Decision != core.DecisionNoChannel || got.Reason != core.ReasonForcedAccountUnavailable {
		t.Fatalf("response = %+v", got)
	}
}

// 调用方明确排除的账号必须始终权威，即使它是分组/请求里固定的那个账号。
// 固定策略为 reject 时，正确结果是"拒绝这次调度"（forced_account_unavailable），
// 而不是把同一个账号再发回去——否则同一个请求的重试会一遍遍砸在刚失败过的
// 固定账号上，把重试预算全部烧掉。
func TestDispatchSelectHonorsCallerExclusionForForcedRejectAccount(t *testing.T) {
	rt := runtime.NewMemoryStore()
	api := NewServer(ServerConfig{
		Runtime: rt,
		SnapshotProvider: staticSnapshot{snapshot: ChannelSnapshot{
			GroupID: "speed",
			GroupConfig: GroupConfigDTO{
				GroupID:         "speed",
				Enabled:         true,
				ForcedAccountID: "acct_forced",
				ForcedFallback:  "reject",
			},
			Candidates: []core.ChannelCandidate{
				httpCandidate("acct_forced"),
				httpCandidate("acct_spare"),
			},
		}},
		EventSink: &recordingSink{},
	})

	resp := httptest.NewRecorder()
	body := `{"request_id":"req_forced_excluded","platform":"openai","group_id":"speed","model":"gpt-5","forced_account_id":"acct_forced","forced_fallback":"reject","excluded_account_ids":["acct_forced"]}`
	api.ServeHTTP(resp, httptest.NewRequest(http.MethodPost, "/v1/dispatch/select", bytes.NewBufferString(body)))
	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", resp.Code, resp.Body.String())
	}
	var got selectResponse
	if err := json.Unmarshal(resp.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if got.Decision != core.DecisionNoChannel || got.Reason != core.ReasonForcedAccountUnavailable {
		t.Fatalf("response decision=%s reason=%s account=%s, want forced_account_unavailable", got.Decision, got.Reason, got.Account.ID)
	}
}

func TestDispatchSelectDefaultsMaxAcceptableTTFT(t *testing.T) {
	rt := runtime.NewMemoryStore()
	api := NewServer(ServerConfig{
		Runtime: rt,
		SnapshotProvider: staticSnapshot{snapshot: ChannelSnapshot{GroupID: "speed", Candidates: []core.ChannelCandidate{
			withHTTPCandidate("acct_stable", func(c *core.ChannelCandidate) {
				c.SuccessRate24h = 0.999
				c.ErrorRate24h = 0.001
				*c.TTFTP90MS = 2400
			}),
			withHTTPCandidate("acct_lower_latency", func(c *core.ChannelCandidate) {
				c.SuccessRate24h = 0.95
				c.ErrorRate24h = 0.05
				*c.TTFTP90MS = 1500
			}),
		}}},
		EventSink: &recordingSink{},
	})

	resp := httptest.NewRecorder()
	body := `{"request_id":"req_default_ttft","platform":"openai","group_id":"speed","model":"gpt-5"}`
	api.ServeHTTP(resp, httptest.NewRequest(http.MethodPost, "/v1/dispatch/select", bytes.NewBufferString(body)))

	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", resp.Code, resp.Body.String())
	}
	var got selectResponse
	if err := json.Unmarshal(resp.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if got.Account.ID != "acct_lower_latency" || got.Reason == core.ReasonLatencyFallback {
		t.Fatalf("response = %+v", got)
	}
}

func TestReportSuccessReleasesLeaseWritesStickyAndQueuesEvent(t *testing.T) {
	rt := runtime.NewMemoryStore(runtime.WithNow(func() int64 { return 3000 }))
	lease := rt.AcquireLease("acct_1", "req_1", 1, 60_000, runtime.LeaseMetadata{SelectionReason: string(core.ReasonHighestScore)})
	sink := &recordingSink{}
	api := NewServer(ServerConfig{Runtime: rt, SnapshotProvider: staticSnapshot{}, EventSink: sink})

	body := `{"request_id":"req_1","lease_id":"` + lease.LeaseID + `","platform":"openai","api_key_id":"key_123","group_id":"speed","model":"gpt-5","session_key":"user-1","account_id":"acct_1","latency_ms":1234,"first_token_ms":456,"request_type":"stream","stream":true,"official_usd_used":1.2345}`
	resp := httptest.NewRecorder()
	api.ServeHTTP(resp, httptest.NewRequest(http.MethodPost, "/v1/dispatch/report-success", bytes.NewBufferString(body)))

	if resp.Code != http.StatusNoContent {
		t.Fatalf("status = %d body=%s", resp.Code, resp.Body.String())
	}
	if rt.Inflight("acct_1") != 0 {
		t.Fatalf("lease was not released")
	}
	sticky, ok := rt.GetSticky("openai:speed:key_123:gpt-5:user-1")
	if !ok || sticky.AccountID != "acct_1" {
		t.Fatalf("sticky = %+v ok=%v", sticky, ok)
	}
	if len(sink.events) != 1 || sink.events[0].Type != EventSuccess {
		t.Fatalf("events = %+v", sink.events)
	}
	if sink.events[0].APIKeyID != "key_123" {
		t.Fatalf("event api_key_id = %q, want key_123", sink.events[0].APIKeyID)
	}
	if sink.events[0].FirstTokenMS != 456 || sink.events[0].OfficialUSDUsed != 1.2345 {
		t.Fatalf("event metrics = ttft %d official_usd %.4f", sink.events[0].FirstTokenMS, sink.events[0].OfficialUSDUsed)
	}
	if sink.events[0].RequestType != "stream" || sink.events[0].Stream == nil || !*sink.events[0].Stream {
		t.Fatalf("event request type = %q stream=%v", sink.events[0].RequestType, sink.events[0].Stream)
	}
}

func TestLateSuccessDoesNotClearFailureOverlay(t *testing.T) {
	rt := runtime.NewMemoryStore()
	lease := rt.AcquireLease("acct_bad", "req_bad", 1, 60_000, runtime.LeaseMetadata{})
	sink := &recordingSink{}
	api := NewServer(ServerConfig{
		Runtime: rt,
		SnapshotProvider: staticSnapshot{snapshot: ChannelSnapshot{GroupID: "speed", Candidates: []core.ChannelCandidate{
			withHTTPCandidate("acct_bad", func(c *core.ChannelCandidate) { c.ManualPriority = 100 }),
			withHTTPCandidate("acct_good", func(c *core.ChannelCandidate) { c.ManualPriority = 1 }),
		}}},
		EventSink: sink,
	})

	failureBody := `{"request_id":"req_bad","lease_id":"` + lease.LeaseID + `","platform":"openai","group_id":"speed","model":"gpt-5","account_id":"acct_bad","status_code":502,"error_message":"upstream unavailable"}`
	failureResp := httptest.NewRecorder()
	api.ServeHTTP(failureResp, httptest.NewRequest(http.MethodPost, "/v1/dispatch/report-failure", bytes.NewBufferString(failureBody)))
	if failureResp.Code != http.StatusNoContent {
		t.Fatalf("failure status = %d body=%s", failureResp.Code, failureResp.Body.String())
	}

	// The failure report consumes the lease. This late success must not count as
	// recovery or make the account sticky again.
	successBody := `{"request_id":"req_bad","lease_id":"` + lease.LeaseID + `","platform":"openai","group_id":"speed","model":"gpt-5","session_key":"user-1","account_id":"acct_bad"}`
	successResp := httptest.NewRecorder()
	api.ServeHTTP(successResp, httptest.NewRequest(http.MethodPost, "/v1/dispatch/report-success", bytes.NewBufferString(successBody)))
	if successResp.Code != http.StatusNoContent {
		t.Fatalf("late success status = %d body=%s", successResp.Code, successResp.Body.String())
	}

	selectResp := httptest.NewRecorder()
	api.ServeHTTP(selectResp, httptest.NewRequest(http.MethodPost, "/v1/dispatch/select", bytes.NewBufferString(
		`{"request_id":"req_next","platform":"openai","group_id":"speed","model":"gpt-5","session_key":"user-1"}`,
	)))
	var selected selectResponse
	if err := json.Unmarshal(selectResp.Body.Bytes(), &selected); err != nil {
		t.Fatalf("decode selection: %v body=%s", err, selectResp.Body.String())
	}
	if selected.Account.ID != "acct_good" {
		t.Fatalf("selected account = %q, want acct_good after late success", selected.Account.ID)
	}
}

func TestReleaseLeaseDoesNotPublishHealthEvent(t *testing.T) {
	rt := runtime.NewMemoryStore(runtime.WithNow(func() int64 { return 3000 }))
	lease := rt.AcquireLease("acct_1", "req_1", 1, 60_000, runtime.LeaseMetadata{})
	sink := &recordingSink{}
	api := NewServer(ServerConfig{Runtime: rt, SnapshotProvider: staticSnapshot{}, EventSink: sink})

	body := `{"request_id":"req_1","lease_id":"` + lease.LeaseID + `","account_id":"acct_1"}`
	resp := httptest.NewRecorder()
	api.ServeHTTP(resp, httptest.NewRequest(http.MethodPost, "/v1/dispatch/release-lease", bytes.NewBufferString(body)))

	if resp.Code != http.StatusNoContent {
		t.Fatalf("status = %d body=%s", resp.Code, resp.Body.String())
	}
	if rt.Inflight("acct_1") != 0 {
		t.Fatalf("lease was not released")
	}
	if len(sink.events) != 0 {
		t.Fatalf("release must not publish health events: %+v", sink.events)
	}
}

func TestExpiredLeaseSuccessCannotRestoreHealthOrCreateSticky(t *testing.T) {
	now := int64(1000)
	rt := runtime.NewMemoryStore(runtime.WithNow(func() int64 { return now }))
	lease := rt.AcquireLease("acct_expired_success", "req_expired_success", 1, 1000, runtime.LeaseMetadata{})
	if !lease.Acquired {
		t.Fatal("failed to acquire setup lease")
	}
	sink := &recordingSink{}
	api := NewServer(ServerConfig{Runtime: rt, SnapshotProvider: staticSnapshot{}, EventSink: sink})
	now = 2500
	body := `{"request_id":"req_expired_success","lease_id":"` + lease.LeaseID + `","platform":"openai","api_key_id":"key_expired","group_id":"speed","model":"gpt-5","session_key":"user-expired","account_id":"acct_expired_success","latency_ms":120}`
	resp := httptest.NewRecorder()
	api.ServeHTTP(resp, httptest.NewRequest(http.MethodPost, "/v1/dispatch/report-success", bytes.NewBufferString(body)))
	if resp.Code != http.StatusNoContent {
		t.Fatalf("status=%d body=%s", resp.Code, resp.Body.String())
	}
	if len(sink.events) != 0 {
		t.Fatalf("expired success published event: %+v", sink.events)
	}
	if _, ok := rt.GetSticky("openai:speed:key_expired:gpt-5:user-expired"); ok {
		t.Fatal("expired success created sticky binding")
	}
	if _, ok := api.healthOverlay.entries["acct_expired_success"]; ok {
		t.Fatal("expired success changed health overlay")
	}
}

func TestExpiredLeaseFailureCannotRaiseHealthOrPublishFailure(t *testing.T) {
	now := int64(1000)
	rt := runtime.NewMemoryStore(runtime.WithNow(func() int64 { return now }))
	lease := rt.AcquireLease("acct_expired_failure", "req_expired_failure", 1, 1000, runtime.LeaseMetadata{})
	if !lease.Acquired {
		t.Fatal("failed to acquire setup lease")
	}
	sink := &recordingSink{}
	api := NewServer(ServerConfig{Runtime: rt, SnapshotProvider: staticSnapshot{}, EventSink: sink})
	now = 2500
	body := `{"request_id":"req_expired_failure","lease_id":"` + lease.LeaseID + `","platform":"openai","api_key_id":"key_expired","group_id":"speed","model":"gpt-5","account_id":"acct_expired_failure","status_code":503,"error_message":"upstream unavailable"}`
	resp := httptest.NewRecorder()
	api.ServeHTTP(resp, httptest.NewRequest(http.MethodPost, "/v1/dispatch/report-failure", bytes.NewBufferString(body)))
	if resp.Code != http.StatusNoContent {
		t.Fatalf("status=%d body=%s", resp.Code, resp.Body.String())
	}
	if len(sink.events) != 0 {
		t.Fatalf("expired failure published event: %+v", sink.events)
	}
	if _, ok := api.healthOverlay.entries["acct_expired_failure"]; ok {
		t.Fatal("expired failure changed health overlay")
	}
	if got := resp.Header().Get("X-SubPilot-Retry-Action"); got != "retry_next" {
		t.Fatalf("retry action=%q, want retry_next while preserving retry budget", got)
	}
}

func TestDispatchRejectsOversizedIdentifiers(t *testing.T) {
	api := NewServer(ServerConfig{Runtime: runtime.NewMemoryStore(), SnapshotProvider: staticSnapshot{}, EventSink: &recordingSink{}})
	requestID := strings.Repeat("r", 257)
	resp := httptest.NewRecorder()
	api.ServeHTTP(resp, httptest.NewRequest(http.MethodPost, "/v1/dispatch/select", bytes.NewBufferString(`{"request_id":"`+requestID+`","platform":"openai","group_id":"speed","model":"gpt-5"}`)))
	if resp.Code != http.StatusBadRequest || !strings.Contains(resp.Body.String(), "request_id is too long") {
		t.Fatalf("oversized select request status=%d body=%s", resp.Code, resp.Body.String())
	}
	leaseID := strings.Repeat("l", 513)
	resp = httptest.NewRecorder()
	api.ServeHTTP(resp, httptest.NewRequest(http.MethodPost, "/v1/dispatch/report-success", bytes.NewBufferString(`{"request_id":"req","lease_id":"`+leaseID+`","account_id":"acct"}`)))
	if resp.Code != http.StatusBadRequest || !strings.Contains(resp.Body.String(), "lease_id is too long") {
		t.Fatalf("oversized report status=%d body=%s", resp.Code, resp.Body.String())
	}
}

func TestStickyKeyUsesCollisionSafeEncodingForDelimitedIdentifiers(t *testing.T) {
	first := stickyKey("openai", "a:b", "key", "gpt-5", "session")
	second := stickyKey("openai:a", "b", "key", "gpt-5", "session")
	if first == second {
		t.Fatalf("sticky keys collided: %q", first)
	}
	if !strings.HasPrefix(first, "v2:") || !strings.HasPrefix(second, "v2:") {
		t.Fatalf("delimited identifiers did not use safe key format: %q / %q", first, second)
	}
}

func TestReportFailureClassifiesErrorReleasesLeaseAndQueuesEvent(t *testing.T) {
	rt := runtime.NewMemoryStore()
	lease := rt.AcquireLease("acct_1", "req_1", 1, 60_000, runtime.LeaseMetadata{})
	sink := &recordingSink{}
	api := NewServer(ServerConfig{Runtime: rt, SnapshotProvider: staticSnapshot{}, EventSink: sink})

	body := `{"request_id":"req_1","lease_id":"` + lease.LeaseID + `","platform":"openai","api_key_id":"key_456","group_id":"speed","model":"gpt-5","account_id":"acct_1","status_code":429,"error_message":"rate limit exceeded"}`
	resp := httptest.NewRecorder()
	api.ServeHTTP(resp, httptest.NewRequest(http.MethodPost, "/v1/dispatch/report-failure", bytes.NewBufferString(body)))

	if resp.Code != http.StatusNoContent {
		t.Fatalf("status = %d body=%s", resp.Code, resp.Body.String())
	}
	if rt.Inflight("acct_1") != 0 {
		t.Fatalf("lease was not released")
	}
	if len(sink.events) != 1 || sink.events[0].Type != EventFailure || sink.events[0].ErrorType != core.ErrRateLimited {
		t.Fatalf("events = %+v", sink.events)
	}
	if sink.events[0].APIKeyID != "key_456" {
		t.Fatalf("event api_key_id = %q, want key_456", sink.events[0].APIKeyID)
	}
}

func TestReportFailureDuplicateDoesNotRaiseHealthStreak(t *testing.T) {
	rt := runtime.NewMemoryStore()
	sink := &recordingSink{}
	api := NewServer(ServerConfig{
		Runtime: rt,
		SnapshotProvider: staticSnapshot{snapshot: ChannelSnapshot{GroupID: "speed", Candidates: []core.ChannelCandidate{
			httpCandidate("acct_dup"),
		}}},
		EventSink: sink,
	})

	selectResp := httptest.NewRecorder()
	api.ServeHTTP(selectResp, httptest.NewRequest(http.MethodPost, "/v1/dispatch/select", bytes.NewBufferString(
		`{"request_id":"req_dup","platform":"openai","group_id":"speed","model":"gpt-5"}`,
	)))
	var selected selectResponse
	if err := json.Unmarshal(selectResp.Body.Bytes(), &selected); err != nil {
		t.Fatal(err)
	}
	failure := `{"request_id":"req_dup","lease_id":"` + selected.Lease.ID + `","platform":"openai","group_id":"speed","model":"gpt-5","account_id":"acct_dup","status_code":503,"error_message":"upstream unavailable"}`
	first := httptest.NewRecorder()
	api.ServeHTTP(first, httptest.NewRequest(http.MethodPost, "/v1/dispatch/report-failure", bytes.NewBufferString(failure)))
	second := httptest.NewRecorder()
	api.ServeHTTP(second, httptest.NewRequest(http.MethodPost, "/v1/dispatch/report-failure", bytes.NewBufferString(failure)))

	entry, ok := api.healthOverlay.entries["acct_dup"]
	if !ok || entry.streak != 1 {
		t.Fatalf("health overlay after duplicate report = %+v, want one failure", api.healthOverlay.entries)
	}
	if len(sink.events) != 1 {
		t.Fatalf("duplicate report published extra event: %+v", sink.events)
	}
	if got := second.Header().Get("X-SubPilot-Retry-Action"); got != "fail_fast" {
		t.Fatalf("duplicate retry action = %q, want fail_fast", got)
	}
}

func TestReportFailureClassifiesInvalidImageAsClientError(t *testing.T) {
	rt := runtime.NewMemoryStore()
	lease := rt.AcquireLease("acct_1", "req_1", 1, 60_000, runtime.LeaseMetadata{})
	sink := &recordingSink{}
	api := NewServer(ServerConfig{Runtime: rt, SnapshotProvider: staticSnapshot{}, EventSink: sink})

	body := `{"request_id":"req_1","lease_id":"` + lease.LeaseID + `","platform":"openai","api_key_id":"key_456","group_id":"speed","model":"gpt-image-1","account_id":"acct_1","status_code":400,"error_message":"The image data you provided does not represent a valid image. Please check your input and try again with one of the supported image formats: ['image/jpeg', 'image/png', 'image/gif', 'image/webp']."}`
	resp := httptest.NewRecorder()
	api.ServeHTTP(resp, httptest.NewRequest(http.MethodPost, "/v1/dispatch/report-failure", bytes.NewBufferString(body)))

	if resp.Code != http.StatusNoContent {
		t.Fatalf("status = %d body=%s", resp.Code, resp.Body.String())
	}
	if rt.Inflight("acct_1") != 0 {
		t.Fatalf("lease was not released")
	}
	if len(sink.events) != 0 {
		t.Fatalf("request-scoped client errors must not create health events: %+v", sink.events)
	}
	if got := resp.Header().Get("X-SubPilot-Retry-Action"); got != "fail_fast" {
		t.Fatalf("retry action = %q, want fail_fast", got)
	}
}

func TestReportFailureContentPolicyDoesNotCreateHealthEventOrStickyRemoval(t *testing.T) {
	rt := runtime.NewMemoryStore()
	lease := rt.AcquireLease("acct_policy", "req_policy", 1, 60_000, runtime.LeaseMetadata{})
	if !lease.Acquired {
		t.Fatal("failed to acquire setup lease")
	}
	stickyKey := "openai:speed:key_policy:gpt-5:user-policy"
	rt.SetSticky(stickyKey, "acct_policy", 60_000)
	sink := &recordingSink{}
	api := NewServer(ServerConfig{
		Runtime: rt,
		SnapshotProvider: staticSnapshot{snapshot: ChannelSnapshot{GroupID: "speed", Candidates: []core.ChannelCandidate{
			httpCandidate("acct_policy"),
		}}},
		EventSink: sink,
	})
	body := `{"request_id":"req_policy","lease_id":"` + lease.LeaseID + `","platform":"openai","api_key_id":"key_policy","group_id":"speed","model":"gpt-5","session_key":"user-policy","account_id":"acct_policy","status_code":403,"error_code":"content_policy_error","error_message":"Request blocked by upstream content policy"}`
	resp := httptest.NewRecorder()
	api.ServeHTTP(resp, httptest.NewRequest(http.MethodPost, "/v1/dispatch/report-failure", bytes.NewBufferString(body)))
	if resp.Code != http.StatusNoContent || rt.Inflight("acct_policy") != 0 {
		t.Fatalf("status=%d inflight=%d", resp.Code, rt.Inflight("acct_policy"))
	}
	if len(sink.events) != 0 {
		t.Fatalf("content policy should not publish health event: %+v", sink.events)
	}
	if sticky, ok := rt.GetSticky(stickyKey); !ok || sticky.AccountID != "acct_policy" {
		t.Fatalf("content policy should not remove sticky binding: %+v ok=%v", sticky, ok)
	}
}

// report-failure 允许调用方带一个可选的 error_kind 提示，把"只有字符串、
// 光看文案判断不出是连接层问题"的失败交给结构化判定。旧调用方不带这个字段
// 时，分类结果必须和改动前完全一致。
func TestReportFailureErrorKindHintDrivesClassification(t *testing.T) {
	cases := []struct {
		name       string
		extra      string
		wantType   string
		wantAction string
	}{
		{
			name:       "vague message without hint stays unknown",
			extra:      `,"status_code":0,"error_message":"upstream returned no data"`,
			wantType:   string(core.ErrUnknown),
			wantAction: "retry_next",
		},
		{
			name:       "network hint turns a vague transport failure into network_error",
			extra:      `,"status_code":0,"error_message":"upstream returned no data","error_kind":"network"`,
			wantType:   string(core.ErrNetworkError),
			wantAction: "retry_next",
		},
		{
			name:       "timeout hint classifies as timeout",
			extra:      `,"status_code":0,"error_message":"request failed","error_kind":"timeout"`,
			wantType:   string(core.ErrTimeout),
			wantAction: "retry_next",
		},
		{
			name:       "client_canceled hint stops retrying",
			extra:      `,"status_code":0,"error_message":"request failed","error_kind":"client_canceled"`,
			wantType:   string(core.ErrClientCanceled),
			wantAction: "stop",
		},
		{
			name:       "unrecognized hint falls back to text and status",
			extra:      `,"status_code":0,"error_message":"upstream returned no data","error_kind":"definitely-not-a-kind"`,
			wantType:   string(core.ErrUnknown),
			wantAction: "retry_next",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			api := NewServer(ServerConfig{
				Runtime:          runtime.NewMemoryStore(),
				SnapshotProvider: staticSnapshot{snapshot: ChannelSnapshot{GroupID: "speed"}},
				EventSink:        &recordingSink{},
			})
			body := `{"request_id":"req_kind","lease_id":"lease_kind","account_id":"acct_kind","platform":"openai","group_id":"speed","model":"gpt-5"` + tc.extra + `}`
			resp := httptest.NewRecorder()
			api.ServeHTTP(resp, httptest.NewRequest(http.MethodPost, "/v1/dispatch/report-failure", bytes.NewBufferString(body)))
			if resp.Code != http.StatusNoContent {
				t.Fatalf("status = %d body=%s", resp.Code, resp.Body.String())
			}
			if got := resp.Header().Get("X-SubPilot-Error-Type"); got != tc.wantType {
				t.Fatalf("error type = %q, want %q (body=%s)", got, tc.wantType, resp.Body.String())
			}
			if got := resp.Header().Get("X-SubPilot-Retry-Action"); got != tc.wantAction {
				t.Fatalf("retry action = %q, want %q", got, tc.wantAction)
			}
		})
	}
}

func TestReportFailureMakesNextSelectionAvoidFailedAccountImmediately(t *testing.T) {
	rt := runtime.NewMemoryStore()
	sink := &recordingSink{}
	api := NewServer(ServerConfig{
		Runtime: rt,
		SnapshotProvider: staticSnapshot{snapshot: ChannelSnapshot{GroupID: "speed", Candidates: []core.ChannelCandidate{
			withHTTPCandidate("acct_bad", func(c *core.ChannelCandidate) { c.ManualPriority = 100 }),
			withHTTPCandidate("acct_good", func(c *core.ChannelCandidate) { c.ManualPriority = 1 }),
		}}},
		EventSink: sink,
	})
	first := httptest.NewRecorder()
	api.ServeHTTP(first, httptest.NewRequest(http.MethodPost, "/v1/dispatch/select", bytes.NewBufferString(`{"request_id":"req_bad","platform":"openai","group_id":"speed","model":"gpt-5","session_key":"user-1"}`)))
	var selected selectResponse
	if err := json.Unmarshal(first.Body.Bytes(), &selected); err != nil {
		t.Fatal(err)
	}
	if selected.Account.ID != "acct_bad" {
		t.Fatalf("setup selected=%q, want acct_bad", selected.Account.ID)
	}
	failure := `{"request_id":"req_bad","lease_id":"` + selected.Lease.ID + `","platform":"openai","group_id":"speed","model":"gpt-5","session_key":"user-1","account_id":"acct_bad","status_code":503,"error_message":"upstream unavailable"}`
	report := httptest.NewRecorder()
	api.ServeHTTP(report, httptest.NewRequest(http.MethodPost, "/v1/dispatch/report-failure", bytes.NewBufferString(failure)))
	if report.Code != http.StatusNoContent {
		t.Fatalf("report status=%d body=%s", report.Code, report.Body.String())
	}
	second := httptest.NewRecorder()
	api.ServeHTTP(second, httptest.NewRequest(http.MethodPost, "/v1/dispatch/select", bytes.NewBufferString(`{"request_id":"req_next","platform":"openai","group_id":"speed","model":"gpt-5","session_key":"user-1"}`)))
	var next selectResponse
	if err := json.Unmarshal(second.Body.Bytes(), &next); err != nil {
		t.Fatal(err)
	}
	if next.Account.ID != "acct_good" {
		t.Fatalf("next selected=%q, want acct_good; response=%+v", next.Account.ID, next)
	}
}

func TestDispatchSelectAutomaticallyExcludesPreviousAttemptsForSameRequest(t *testing.T) {
	rt := runtime.NewMemoryStore()
	api := NewServer(ServerConfig{
		Runtime: rt,
		SnapshotProvider: staticSnapshot{snapshot: ChannelSnapshot{GroupID: "speed", Candidates: []core.ChannelCandidate{
			withHTTPCandidate("acct_first", func(c *core.ChannelCandidate) { c.ManualPriority = 100 }),
			withHTTPCandidate("acct_second", func(c *core.ChannelCandidate) { c.ManualPriority = 90 }),
		}}},
		EventSink: &recordingSink{},
	})

	first := httptest.NewRecorder()
	api.ServeHTTP(first, httptest.NewRequest(http.MethodPost, "/v1/dispatch/select", bytes.NewBufferString(`{"request_id":"req_retry","platform":"openai","group_id":"speed","model":"gpt-5"}`)))
	var firstResponse selectResponse
	if err := json.Unmarshal(first.Body.Bytes(), &firstResponse); err != nil {
		t.Fatal(err)
	}
	if firstResponse.Account.ID != "acct_first" || firstResponse.RetryPolicy.Attempt != 1 {
		t.Fatalf("first response = %+v", firstResponse)
	}

	failure := `{"request_id":"req_retry","lease_id":"` + firstResponse.Lease.ID + `","platform":"openai","group_id":"speed","model":"gpt-5","account_id":"acct_first","status_code":503,"error_message":"upstream unavailable"}`
	report := httptest.NewRecorder()
	api.ServeHTTP(report, httptest.NewRequest(http.MethodPost, "/v1/dispatch/report-failure", bytes.NewBufferString(failure)))
	if report.Header().Get("X-SubPilot-Retry-Action") != "retry_next" {
		t.Fatalf("retry action = %q", report.Header().Get("X-SubPilot-Retry-Action"))
	}

	second := httptest.NewRecorder()
	api.ServeHTTP(second, httptest.NewRequest(http.MethodPost, "/v1/dispatch/select", bytes.NewBufferString(`{"request_id":"req_retry","platform":"openai","group_id":"speed","model":"gpt-5"}`)))
	var secondResponse selectResponse
	if err := json.Unmarshal(second.Body.Bytes(), &secondResponse); err != nil {
		t.Fatal(err)
	}
	if secondResponse.Account.ID != "acct_second" || secondResponse.RetryPolicy.Attempt != 2 {
		t.Fatalf("second response = %+v", secondResponse)
	}
}

// 租约必须覆盖交给调用方的单次尝试信封。LeaseTTLMS 默认 60 秒，而分组把
// adaptive_timeout_max_ms 配大时单次信封可以远超它；覆盖不到就会出现"请求还在
// 跑、租约已经过期"，账号在 in-flight 统计里被看成有空闲，下一个请求会被调度
// 到同一个账号上，突破它的并发上限。
func TestDispatchSelectLeaseTTLCoversAttemptTimeout(t *testing.T) {
	rt := runtime.NewMemoryStore()
	api := NewServer(ServerConfig{
		Runtime: rt,
		SnapshotProvider: staticSnapshot{snapshot: ChannelSnapshot{
			GroupID: "speed",
			GroupConfig: GroupConfigDTO{
				GroupID:                       "speed",
				Enabled:                       true,
				DispatchRetryBudgetMS:         300_000,
				DispatchAdaptiveTimeout:       true,
				DispatchAdaptiveTimeoutMaxMS:  180_000,
				DispatchAdaptiveTimeoutFactor: 2,
			},
			Candidates: []core.ChannelCandidate{
				withHTTPCandidate("acct_slowish", func(c *core.ChannelCandidate) {
					p95 := 90_000
					c.TTFTP90MS = &p95
					c.MaxConcurrency = 1
				}),
			},
		}},
		EventSink: &recordingSink{},
	})

	resp := httptest.NewRecorder()
	body := `{"request_id":"req_lease_cover","platform":"openai","group_id":"speed","model":"gpt-5","max_acceptable_ttft_ms":300000}`
	api.ServeHTTP(resp, httptest.NewRequest(http.MethodPost, "/v1/dispatch/select", bytes.NewBufferString(body)))

	var selected selectResponse
	if err := json.Unmarshal(resp.Body.Bytes(), &selected); err != nil {
		t.Fatal(err)
	}
	if selected.Decision != core.DecisionSelected {
		t.Fatalf("selection failed: %+v", selected)
	}
	attempt := selected.RetryPolicy.AttemptTimeoutMS
	if attempt <= 60_000 {
		t.Fatalf("setup: attempt timeout = %d, want > 60000 so the default lease cannot cover it", attempt)
	}
	if selected.Lease.TTLMS <= attempt {
		t.Fatalf("lease ttl = %d must cover attempt timeout = %d", selected.Lease.TTLMS, attempt)
	}
	if rt.Inflight("acct_slowish") != 1 {
		t.Fatalf("inflight = %d, want 1 (lease must be registered)", rt.Inflight("acct_slowish"))
	}
	// 同一账号的并发上限是 1，租约仍然有效时不该再被调度出去。
	second := httptest.NewRecorder()
	api.ServeHTTP(second, httptest.NewRequest(http.MethodPost, "/v1/dispatch/select", bytes.NewBufferString(`{"request_id":"req_lease_cover_2","platform":"openai","group_id":"speed","model":"gpt-5","max_acceptable_ttft_ms":300000}`)))
	var blocked selectResponse
	if err := json.Unmarshal(second.Body.Bytes(), &blocked); err != nil {
		t.Fatal(err)
	}
	if blocked.Decision != core.DecisionNoChannel {
		t.Fatalf("second selection = %+v, want no_channel while the lease is held", blocked)
	}
}

// 但请求体里显式给出的 lease_ttl_ms 是调用方自己的决定（例如主动要求短租约、
// 早释放），必须保持权威，不能被单次信封的下限改写。
func TestDispatchSelectKeepsExplicitLeaseTTL(t *testing.T) {
	api := NewServer(ServerConfig{
		Runtime: runtime.NewMemoryStore(),
		SnapshotProvider: staticSnapshot{snapshot: ChannelSnapshot{
			GroupID: "speed",
			GroupConfig: GroupConfigDTO{
				GroupID:                       "speed",
				Enabled:                       true,
				DispatchRetryBudgetMS:         300_000,
				DispatchAdaptiveTimeout:       true,
				DispatchAdaptiveTimeoutMaxMS:  180_000,
				DispatchAdaptiveTimeoutFactor: 2,
			},
			Candidates: []core.ChannelCandidate{
				withHTTPCandidate("acct_slowish", func(c *core.ChannelCandidate) {
					p95 := 90_000
					c.TTFTP90MS = &p95
				}),
			},
		}},
		EventSink: &recordingSink{},
	})

	resp := httptest.NewRecorder()
	body := `{"request_id":"req_explicit_lease","platform":"openai","group_id":"speed","model":"gpt-5","max_acceptable_ttft_ms":300000,"lease_ttl_ms":100}`
	api.ServeHTTP(resp, httptest.NewRequest(http.MethodPost, "/v1/dispatch/select", bytes.NewBufferString(body)))

	var selected selectResponse
	if err := json.Unmarshal(resp.Body.Bytes(), &selected); err != nil {
		t.Fatal(err)
	}
	if selected.Decision != core.DecisionSelected {
		t.Fatalf("selection failed: %+v", selected)
	}
	if selected.Lease.TTLMS != 100 {
		t.Fatalf("lease ttl = %d, want the explicit 100ms left untouched", selected.Lease.TTLMS)
	}
}

// 单次尝试信封由请求的**总**预算收口，不用"剩余预算"收口。
//
// 这条用例曾经锁的是相反的口径（剩余 10 秒时把信封压到 10 秒以下）。反转的原因
// 是一个真实的极端场景：容量紧张时请求会先在 no_channel 上等掉大半预算，等真的
// 拿到一个健康账号时剩余预算已经不多，按剩余预算收口就会让这次尝试带上一个注定
// 超时的短信封——请求必然失败，而且那次超时会被记成这个账号的真实失败、把它推向
// 隔离。总预算是整个失败切换序列的稳定值，用它收口能保证第 k 次尝试拿到的信封
// 与第 1 次一致；显式配置的小总预算（例如 12 秒）仍然是这次尝试的上限。
func TestDispatchSelectKeepsUsableAttemptEnvelopeWhenBudgetIsNearlySpent(t *testing.T) {
	rt := runtime.NewMemoryStore()
	api := NewServer(ServerConfig{
		Runtime: rt,
		SnapshotProvider: staticSnapshot{snapshot: ChannelSnapshot{
			GroupID: "speed",
			GroupConfig: GroupConfigDTO{
				GroupID:                       "speed",
				Enabled:                       true,
				DispatchRetryBudgetMS:         120_000,
				DispatchAdaptiveTimeout:       true,
				DispatchAdaptiveTimeoutMaxMS:  120_000,
				DispatchAdaptiveTimeoutFactor: 2,
			},
			Candidates: []core.ChannelCandidate{httpCandidate("acct_only")},
		}},
		EventSink: &recordingSink{},
	})
	now := time.Now()
	api.dispatchAttempts.entries["req_remaining_cap"] = &dispatchAttemptState{
		startedAt:       now.Add(-110 * time.Second),
		deadline:        now.Add(10 * time.Second),
		updatedAt:       now,
		maxAttempts:     3,
		retryBudget:     120 * time.Second,
		selectedAccount: make(map[string]struct{}),
	}

	resp := httptest.NewRecorder()
	body := `{"request_id":"req_remaining_cap","platform":"openai","group_id":"speed","model":"gpt-5"}`
	api.ServeHTTP(resp, httptest.NewRequest(http.MethodPost, "/v1/dispatch/select", bytes.NewBufferString(body)))

	var selected selectResponse
	if err := json.Unmarshal(resp.Body.Bytes(), &selected); err != nil {
		t.Fatal(err)
	}
	if selected.Account.ID != "acct_only" {
		t.Fatalf("response = %+v", selected)
	}
	if selected.RetryPolicy.RemainingBudgetMS >= minimumAttemptTimeoutMS {
		t.Fatalf("test setup must start with a nearly spent budget: %+v", selected.RetryPolicy)
	}
	if selected.RetryPolicy.AttemptTimeoutMS != minimumAttemptTimeoutMS {
		t.Fatalf("a nearly spent request must still get a usable attempt envelope: %+v", selected.RetryPolicy)
	}
}

func unobservedHTTPCandidate(id string, cost float64) core.ChannelCandidate {
	return withHTTPCandidate(id, func(c *core.ChannelCandidate) {
		costValue := cost
		c.CostCNYPerOfficialUSD = &costValue
		// 没有任何真实请求窗口、没有 24 小时聚合：这就是"无证据账号"。
		c.Requests24h = 0
		c.SuccessRate24h = 0
		c.ErrorRate24h = 0
		c.Metrics5m = core.WindowMetrics{}
		c.Metrics30m = core.WindowMetrics{}
		c.Metrics1h = core.WindowMetrics{}
		c.TTFTP90MS = nil
		c.LastSuccessAgeMS = nil
	})
}

// TestDispatchSelectRotatesExplorationToStarvedAccounts 是低流量分组饥饿问题的
// 端到端回归：两个价格相同的无证据账号，账本必须让它们轮流拿到探索名额，而不是
// 永远只喂其中一个。修复前第二个账号拿不到任何真实请求，只能靠探测来回摆动。
func TestDispatchSelectRotatesExplorationToStarvedAccounts(t *testing.T) {
	rt := runtime.NewMemoryStore()
	proven := withHTTPCandidate("acct_proven", func(c *core.ChannelCandidate) {
		cost := 0.30
		c.CostCNYPerOfficialUSD = &cost
	})
	api := NewServer(ServerConfig{
		Runtime: rt,
		SnapshotProvider: staticSnapshot{snapshot: ChannelSnapshot{
			GroupID: "speed",
			GroupConfig: GroupConfigDTO{
				GroupID:          "speed",
				Enabled:          true,
				DispatchStrategy: string(core.DispatchStrategyCostFirst),
			},
			Candidates: []core.ChannelCandidate{
				proven,
				unobservedHTTPCandidate("acct_idle_a", 0.06),
				unobservedHTTPCandidate("acct_idle_b", 0.06),
			},
		}},
		EventSink: &recordingSink{},
	})

	// 每次选择后立刻归还租约。否则并发容量会被这个循环自己耗尽（候选
	// MaxConcurrency=10），绝大多数请求会停在 concurrency_full，探索通道根本
	// 不会被触达——这正是本用例最初写法跑不出轮转的原因。
	seen := map[string]int{}
	selects := 0
	for i := 0; i < 4000 && selects < 60; i++ {
		requestID := fmt.Sprintf("starvation-%d", i)
		body := `{"request_id":"` + requestID + `","platform":"openai","group_id":"speed","model":"gpt-5"}`
		recorder := httptest.NewRecorder()
		api.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/v1/dispatch/select", bytes.NewBufferString(body)))
		var selected selectResponse
		if err := json.Unmarshal(recorder.Body.Bytes(), &selected); err != nil {
			t.Fatal(err)
		}
		if selected.Lease.ID != "" {
			rt.ReleaseLease(selected.Lease.ID)
		}
		if selected.Reason != core.ReasonExploration {
			continue
		}
		seen[selected.Account.ID]++
		selects++
	}
	if selects == 0 {
		t.Fatal("no exploration selections were produced; the rotation ledger cannot be exercised")
	}
	if seen["acct_idle_a"] == 0 || seen["acct_idle_b"] == 0 {
		t.Fatalf("exploration did not rotate to every unobserved account: %#v", seen)
	}
}

func TestDispatchSelectStopsWhenAttemptBudgetIsExhausted(t *testing.T) {
	rt := runtime.NewMemoryStore()
	api := NewServer(ServerConfig{
		Runtime: rt,
		SnapshotProvider: staticSnapshot{snapshot: ChannelSnapshot{GroupID: "speed", Candidates: []core.ChannelCandidate{
			httpCandidate("acct_only"),
		}}},
		EventSink: &recordingSink{},
	})

	body := `{"request_id":"req_budget","platform":"openai","group_id":"speed","model":"gpt-5","max_attempts":1}`
	first := httptest.NewRecorder()
	api.ServeHTTP(first, httptest.NewRequest(http.MethodPost, "/v1/dispatch/select", bytes.NewBufferString(body)))
	var selected selectResponse
	if err := json.Unmarshal(first.Body.Bytes(), &selected); err != nil {
		t.Fatal(err)
	}
	if selected.Account.ID != "acct_only" {
		t.Fatalf("first response = %+v", selected)
	}
	failure := `{"request_id":"req_budget","lease_id":"` + selected.Lease.ID + `","platform":"openai","group_id":"speed","model":"gpt-5","account_id":"acct_only","status_code":503,"error_message":"upstream unavailable"}`
	report := httptest.NewRecorder()
	api.ServeHTTP(report, httptest.NewRequest(http.MethodPost, "/v1/dispatch/report-failure", bytes.NewBufferString(failure)))
	if report.Header().Get("X-SubPilot-Retry-Action") != "stop" || report.Header().Get("X-SubPilot-Remaining-Attempts") != "0" {
		t.Fatalf("failure policy headers = %+v", report.Header())
	}
	second := httptest.NewRecorder()
	api.ServeHTTP(second, httptest.NewRequest(http.MethodPost, "/v1/dispatch/select", bytes.NewBufferString(body)))
	var exhausted selectResponse
	if err := json.Unmarshal(second.Body.Bytes(), &exhausted); err != nil {
		t.Fatal(err)
	}
	if exhausted.Decision != core.DecisionNoChannel || exhausted.SkippedByReason["retry_budget_exhausted"] != 1 || !exhausted.RetryPolicy.Exhausted {
		t.Fatalf("exhausted response = %+v", exhausted)
	}
	// 预算已经用尽，再让调用方等一会儿重试只会白白放大流量，必须明确说不。
	if exhausted.RetryAfterMS != 0 {
		t.Fatalf("retry_after_ms = %d, want 0 when the retry budget is exhausted", exhausted.RetryAfterMS)
	}
}

type staticSnapshot struct {
	snapshot ChannelSnapshot
}

type statusSnapshot struct {
	ChannelSnapshot
	status SnapshotStatusDTO
}

func (s statusSnapshot) Snapshot(context.Context, SnapshotQuery) (ChannelSnapshot, error) {
	return s.ChannelSnapshot, nil
}

func (s statusSnapshot) SnapshotStatus() SnapshotStatusDTO { return s.status }

func (s staticSnapshot) Snapshot(context.Context, SnapshotQuery) (ChannelSnapshot, error) {
	return s.snapshot, nil
}

type recordingSnapshot struct {
	query    SnapshotQuery
	snapshot ChannelSnapshot
}

func (s *recordingSnapshot) Snapshot(_ context.Context, query SnapshotQuery) (ChannelSnapshot, error) {
	s.query = query
	return s.snapshot, nil
}

type sequenceSnapshot struct {
	index     int
	snapshots []ChannelSnapshot
}

func (s *sequenceSnapshot) Snapshot(context.Context, SnapshotQuery) (ChannelSnapshot, error) {
	if len(s.snapshots) == 0 {
		return ChannelSnapshot{}, nil
	}
	if s.index >= len(s.snapshots) {
		return s.snapshots[len(s.snapshots)-1], nil
	}
	snapshot := s.snapshots[s.index]
	s.index++
	return snapshot, nil
}

type recordingSink struct {
	events []DispatchEvent
}

type flakyRuntime struct {
	base        runtime.Store
	failAccount string
	failed      bool
}

func (r *flakyRuntime) AcquireLease(accountID, requestID string, maxConcurrency int, ttlMS int64, metadata runtime.LeaseMetadata) runtime.LeaseResult {
	if accountID == r.failAccount && !r.failed {
		r.failed = true
		return runtime.LeaseResult{}
	}
	return r.base.AcquireLease(accountID, requestID, maxConcurrency, ttlMS, metadata)
}

func (r *flakyRuntime) ReleaseLease(leaseID string) runtime.LeaseReleaseResult {
	return r.base.ReleaseLease(leaseID)
}
func (r *flakyRuntime) Inflight(accountID string) int { return r.base.Inflight(accountID) }
func (r *flakyRuntime) SetSticky(key, accountID string, ttlMS int64) {
	r.base.SetSticky(key, accountID, ttlMS)
}
func (r *flakyRuntime) GetSticky(key string) (runtime.StickyState, bool) {
	return r.base.GetSticky(key)
}

func (s *recordingSink) Publish(_ context.Context, event DispatchEvent) error {
	s.events = append(s.events, event)
	return nil
}

// partialFlakyRuntime 让一组账号各自"第一次抢 lease 失败"，用来复现多轮
// lease 竞争重试下的计数行为。每个账号只失败一次，第二次请求即可拿到 lease。
type partialFlakyRuntime struct {
	base   runtime.Store
	failOn map[string]bool
}

func (r *partialFlakyRuntime) AcquireLease(accountID, requestID string, maxConcurrency int, ttlMS int64, metadata runtime.LeaseMetadata) runtime.LeaseResult {
	if r.failOn[accountID] {
		delete(r.failOn, accountID)
		return runtime.LeaseResult{}
	}
	return r.base.AcquireLease(accountID, requestID, maxConcurrency, ttlMS, metadata)
}

func (r *partialFlakyRuntime) ReleaseLease(leaseID string) runtime.LeaseReleaseResult {
	return r.base.ReleaseLease(leaseID)
}
func (r *partialFlakyRuntime) Inflight(accountID string) int { return r.base.Inflight(accountID) }
func (r *partialFlakyRuntime) SetSticky(key, accountID string, ttlMS int64) {
	r.base.SetSticky(key, accountID, ttlMS)
}
func (r *partialFlakyRuntime) GetSticky(key string) (runtime.StickyState, bool) {
	return r.base.GetSticky(key)
}

func httpCandidate(id string) core.ChannelCandidate {
	return withHTTPCandidate(id, func(*core.ChannelCandidate) {})
}

func withHTTPCandidate(id string, mutate func(*core.ChannelCandidate)) core.ChannelCandidate {
	ttft50 := 900
	ttft90 := 1200
	cost := 0.05
	c := core.ChannelCandidate{
		AccountID:             id,
		Name:                  id,
		Platform:              "openai",
		GroupIDs:              []string{"speed"},
		Enabled:               true,
		HealthStatus:          core.HealthHealthy,
		MaxConcurrency:        10,
		ManualPriority:        0,
		CostCNYPerOfficialUSD: &cost,
		Requests24h:           100,
		SuccessRate24h:        0.99,
		ErrorRate24h:          0.01,
		TTFTP50MS:             &ttft50,
		TTFTP90MS:             &ttft90,
	}
	if id == "acct_fast" {
		c.ManualPriority = 50
	}
	if id == "acct_slow" {
		ttft90 = 2000
		c.TTFTP90MS = &ttft90
	}
	mutate(&c)
	return c
}
