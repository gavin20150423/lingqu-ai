package httpapi

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pilot/core"
)

// failingDecisionStore 模拟"数据库不可用"：读、写、更新回写全部失败。旧实现里
// 这些错误被静默吞掉，看板上看起来只是"最近没有决策"，没有任何信号。
type failingDecisionStore struct{ err error }

func (f failingDecisionStore) LoadDispatchDecisions(context.Context, time.Time, int) ([]DashboardDecisionDTO, error) {
	return nil, f.err
}

func (f failingDecisionStore) SaveDispatchDecision(context.Context, DashboardDecisionDTO) error {
	return f.err
}

func (f failingDecisionStore) UpdateDispatchDecisionOutcome(context.Context, string, string, string, int, time.Time) error {
	return f.err
}

func waitForPersistFailures(t *testing.T, log *decisionLog, want uint64) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if log.diagnostics().PersistFailures >= want {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("persist failures = %d, want at least %d", log.diagnostics().PersistFailures, want)
}

func TestDecisionLogDiagnosticsReportPersistenceFailures(t *testing.T) {
	store := failingDecisionStore{err: errors.New("db down")}
	log := newDecisionLog(defaultDecisionLogLimit, store)

	restored := log.diagnostics()
	if restored.RestoreFailure != "db down" || restored.RestoreFailureAt == "" {
		t.Fatalf("restore failure diagnostics = %+v", restored)
	}

	log.record(selectRequest{RequestID: "req-persist"}, "grp", "分组", core.SelectResult{
		Decision:  core.DecisionSelected,
		AccountID: "acct-1",
	}, nil, nil, dispatchRetryPolicy{}, 4)
	waitForPersistFailures(t, log, 1)

	afterDecision := log.diagnostics()
	if afterDecision.InMemory != 1 {
		t.Fatalf("in-memory entries = %d, want 1", afterDecision.InMemory)
	}
	if afterDecision.LastPersistFailure != "db down" || afterDecision.LastPersistFailureAt == "" {
		t.Fatalf("last persist failure = %+v", afterDecision)
	}

	log.recordOutcome("req-persist", "acct-1", "success", 120)
	waitForPersistFailures(t, log, 2)
}

func TestSystemDiagnosticsExposesDecisionLogHealth(t *testing.T) {
	api := NewServer(ServerConfig{
		AdminToken:    "secret-token",
		AdminStore:    &recordingAdminStore{},
		DecisionStore: failingDecisionStore{err: errors.New("decision store offline")},
	})
	api.decisions.record(selectRequest{RequestID: "req-diag"}, "grp", "分组", core.SelectResult{
		Decision:  core.DecisionSelected,
		AccountID: "acct-1",
	}, nil, nil, dispatchRetryPolicy{}, 3)
	waitForPersistFailures(t, api.decisions, 1)

	resp := authed(api, http.MethodGet, "/v1/admin/system/diagnostics", "")
	if resp.Code != http.StatusOK {
		t.Fatalf("diagnostics status = %d body = %s", resp.Code, resp.Body.String())
	}
	body := resp.Body.String()
	for _, want := range []string{`"decisionLog"`, `"persistFailures":1`, `"restoreFailure":"decision store offline"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("diagnostics body missing %s: %s", want, body)
		}
	}
}

// restoreDecisionStore 只负责把历史记录喂回决策日志，用于验证"选择账本预热"。
type restoreDecisionStore struct{ items []DashboardDecisionDTO }

func (s restoreDecisionStore) LoadDispatchDecisions(context.Context, time.Time, int) ([]DashboardDecisionDTO, error) {
	return s.items, nil
}

func (s restoreDecisionStore) SaveDispatchDecision(context.Context, DashboardDecisionDTO) error {
	return nil
}

func (s restoreDecisionStore) UpdateDispatchDecisionOutcome(context.Context, string, string, string, int, time.Time) error {
	return nil
}

// 选择账本原本只活在进程里：重启后 entries 为空，所有账号都退化成"从未被选中"，
// 语义上等价于等待了无限久，探索与金丝雀通道会把重启后的第一波流量过度倾斜给
// 无证据账号。决策日志已经恢复了 24 小时的真实选中历史，服务启动时应当用它把
// 账本预热回重启前的状态。
func TestSelectionLedgerSeedsFromRestoredDecisionHistory(t *testing.T) {
	now := time.Now()
	store := restoreDecisionStore{items: []DashboardDecisionDTO{
		{RequestID: "req-newest", GroupID: "grp", Decision: core.DecisionSelected, SelectedAccountID: "acct-fresh", CreatedAt: now.Add(-2 * time.Minute).UTC().Format(time.RFC3339Nano)},
		{RequestID: "req-older", GroupID: "grp", Decision: core.DecisionSelected, SelectedAccountID: "acct-fresh", CreatedAt: now.Add(-5 * time.Minute).UTC().Format(time.RFC3339Nano)},
		{RequestID: "req-slow", GroupID: "grp", Decision: core.DecisionSelected, SelectedAccountID: "acct-slow", CreatedAt: now.Add(-12 * time.Minute).UTC().Format(time.RFC3339)},
		// 没派出账号的决策不该给任何账号"续命"。
		{RequestID: "req-empty", GroupID: "grp", Decision: core.DecisionNoChannel, CreatedAt: now.UTC().Format(time.RFC3339Nano)},
		// 时间戳坏掉的记录只能被跳过，不能让预热整体失败。
		{RequestID: "req-broken", GroupID: "grp", Decision: core.DecisionSelected, SelectedAccountID: "acct-broken", CreatedAt: "not-a-timestamp"},
	}}
	api := NewServer(ServerConfig{DecisionStore: store})

	candidates := []core.ChannelCandidate{
		{AccountID: "acct-fresh"},
		{AccountID: "acct-slow"},
		{AccountID: "acct-broken"},
		{AccountID: "acct-never"},
	}
	api.selectionLedger.apply("grp", candidates, now)

	if age := candidates[0].LastSelectedAgeMS; age == nil || *age < 100_000 || *age > 180_000 {
		t.Fatalf("acct-fresh age = %v, want the newest of its two records (~2m)", age)
	}
	if age := candidates[1].LastSelectedAgeMS; age == nil || *age < 660_000 || *age > 780_000 {
		t.Fatalf("acct-slow age = %v, want ~12m (seconds-precision RFC3339 must parse)", age)
	}
	if candidates[2].LastSelectedAgeMS != nil {
		t.Fatalf("acct-broken age = %v, want nil for an unparseable timestamp", *candidates[2].LastSelectedAgeMS)
	}
	if candidates[3].LastSelectedAgeMS != nil {
		t.Fatalf("acct-never age = %v, want nil for an account that was never selected", *candidates[3].LastSelectedAgeMS)
	}

	// 预热只允许把时间往前推：重复预热不会把"刚选中"的账号改回旧时刻。
	api.selectionLedger.record("grp", "acct-fresh", now)
	api.selectionLedger.seed(map[string]time.Time{selectionLedgerKey("grp", "acct-fresh"): now.Add(-time.Hour)})
	candidates = []core.ChannelCandidate{{AccountID: "acct-fresh"}}
	api.selectionLedger.apply("grp", candidates, now)
	if age := candidates[0].LastSelectedAgeMS; age == nil || *age > 1_000 {
		t.Fatalf("acct-fresh age = %v, want seed() to never move a selection backwards", age)
	}
}

func TestReasonTextIncludesBalancedStrategy(t *testing.T) {
	if got := reasonText(core.ReasonBalanced); got != "综合均衡：近期健康接近时选择低成本账号" {
		t.Fatalf("balanced reason text = %q", got)
	}
	if got := reasonText(core.ReasonFallbackDegraded); got != "降级试调度：暂无健康账号，选择已恢复候选" {
		t.Fatalf("fallback degraded reason text = %q", got)
	}
	if got := reasonText(core.ReasonLastResort); got != "紧急兜底：常规候选均不可用，尝试最近可用账号" {
		t.Fatalf("last-resort reason text = %q", got)
	}
}

func TestSummarizeDispatchRecordsIncludesSwitchOutcomeMetrics(t *testing.T) {
	records := []DashboardDecisionDTO{
		{ChangeType: "switch", SwitchLatencyMS: 80, Outcome: "success", OutcomeLatencyMS: 120},
		{ChangeType: "switch", SwitchLatencyMS: 120, Outcome: "failure", OutcomeLatencyMS: 400},
		{ChangeType: "switch", SwitchLatencyMS: 100, Outcome: "success", OutcomeLatencyMS: 200},
		{ChangeType: "same", Outcome: "success", OutcomeLatencyMS: 300},
	}

	summary := summarizeDispatchRecords(records)
	if summary.Switches != 3 || summary.SwitchesReported != 3 || summary.SwitchSuccesses != 2 {
		t.Fatalf("switch outcome counts = %+v", summary)
	}
	if math.Abs(summary.SwitchSuccessRate-66.6666667) > 0.001 {
		t.Fatalf("switch success rate = %v", summary.SwitchSuccessRate)
	}
	if summary.AverageSwitchLatency != 100 {
		t.Fatalf("average switch latency = %v, want 100", summary.AverageSwitchLatency)
	}
	if summary.P95LatencyMS != 400 {
		t.Fatalf("p95 latency = %d, want 400", summary.P95LatencyMS)
	}
}

func TestSummarizeDispatchRecordsIncludesSelectionConcentrationAndOutcomeNoise(t *testing.T) {
	records := []DashboardDecisionDTO{
		{SelectedAccountID: "acct_a", Outcome: "success"},
		{SelectedAccountID: "acct_a", Outcome: "canceled"},
		{SelectedAccountID: "acct_b", Outcome: "ignored"},
		{SelectedAccountID: "acct_a", Outcome: "failure"},
		{Reason: "no_channel"},
	}

	summary := summarizeDispatchRecords(records)
	if summary.SelectedDecisions != 4 || summary.UniqueSelectedAccounts != 2 {
		t.Fatalf("selection counts = %+v", summary)
	}
	if math.Abs(summary.TopSelectedAccountShare-75) > 0.001 {
		t.Fatalf("top account share = %v, want 75", summary.TopSelectedAccountShare)
	}
	if math.Abs(summary.SelectionHHI-6250) > 0.001 {
		t.Fatalf("selection HHI = %v, want 6250", summary.SelectionHHI)
	}
	if summary.CanceledOutcomes != 1 || summary.IgnoredOutcomes != 1 {
		t.Fatalf("outcome noise = %+v", summary)
	}
}

func TestSummarizeDispatchRecordsIncludesRequestScopedRetryMetrics(t *testing.T) {
	records := []DashboardDecisionDTO{
		{RequestID: "req-1", RetryAttempt: 3, RequestSwitchCount: 2, FailureToSwitchMS: 180, Outcome: "success"},
		{RequestID: "req-1", RetryAttempt: 2, RequestSwitchCount: 1, FailureToSwitchMS: 80, Outcome: "failure"},
		{RequestID: "req-1", RetryAttempt: 1, Outcome: "failure"},
		{RequestID: "req-2", RetryAttempt: 1, Outcome: "failure"},
	}

	summary := summarizeDispatchRecords(records)
	if summary.RetrySwitches != 2 || summary.RetriedRequests != 1 || summary.MaxSwitchesPerRequest != 2 {
		t.Fatalf("retry switch metrics = %+v", summary)
	}
	if summary.AverageFailureToSwitchMS != 130 || summary.P95FailureToSwitchMS != 180 {
		t.Fatalf("failure-to-switch metrics = %+v", summary)
	}
	if summary.RepeatedFailures != 1 || math.Abs(summary.RepeatedFailureRate-33.3333333) > 0.001 {
		t.Fatalf("repeat failure metrics = %+v", summary)
	}
}
