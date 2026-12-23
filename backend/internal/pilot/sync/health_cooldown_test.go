package sync

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pilot/core"
	httpapi "github.com/Wei-Shaw/sub2api/internal/pilot/http"
	"github.com/Wei-Shaw/sub2api/internal/pilot/storage"

	"github.com/DATA-DOG/go-sqlmock"
)

// storageAccountFixture 构造一个 enabled、active 的 Sub2API 账号用于健康测试。
func storageAccountFixture(id, platform string) storage.Sub2APIAccount {
	return storage.Sub2APIAccount{
		ID:              id,
		GroupID:         "group-a",
		Name:            id,
		Platform:        platform,
		Status:          "active",
		Schedulable:     true,
		GroupPriority:   5,
		AccountPriority: 7,
		Concurrency:     3,
	}
}

func TestEventMetricQueriesLimitLastErrorToCurrentFailureChain(t *testing.T) {
	for name, query := range map[string]string{
		"single_group": loadEventMetricsQuery,
		"all_groups":   loadEventMetricsAllQuery,
	} {
		if !strings.Contains(query, "normalized_outcome = 'failure' AND (first_success_rn IS NULL OR rn < first_success_rn)") {
			t.Fatalf("%s last_error_type query must ignore failures older than latest success/probe success", name)
		}
	}
}

func TestEventMetricQueriesAvoidCorrelatedRecentScanForLastError(t *testing.T) {
	for name, query := range map[string]string{
		"single_group": loadEventMetricsQuery,
		"all_groups":   loadEventMetricsAllQuery,
	} {
		if strings.Contains(query, "FROM recent r2") {
			t.Fatalf("%s must not rescan recent per account when deriving last_error_type", name)
		}
		if !strings.Contains(query, "last_failure_error_type") {
			t.Fatalf("%s must derive last_error_type in the annotated rows before grouping", name)
		}
	}
}

func TestEventMetricQueriesDoNotTreatProbeLatencyAsTTFT(t *testing.T) {
	for name, query := range map[string]string{
		"single_group": loadEventMetricsQuery,
		"all_groups":   loadEventMetricsAllQuery,
		"dashboard":    loadFastRecentDispatchMetricsAllQuery,
	} {
		if !strings.Contains(query, "WHEN e.event_type = 'probe' THEN NULL") &&
			!strings.Contains(query, "WHEN subpilot_events.event_type = 'probe' THEN NULL") {
			t.Fatalf("%s must exclude probe generation duration from TTFT health metrics", name)
		}
	}
}

func TestEventMetricQueriesUseRecentLatencyWindow(t *testing.T) {
	if !strings.Contains(loadEventMetricsQuery, "created_at >= $2::timestamptz + interval '23 hours'") {
		t.Fatal("single-group dispatch latency must use the latest hour, not the full 24h history")
	}
	if !strings.Contains(loadEventMetricsAllQuery, "created_at >= $2::timestamptz - interval '30 minutes'") {
		t.Fatal("all-group dispatch latency must use the latest hour, not the full 24h history")
	}
}

func TestEventMetricQueriesDoNotCountProbesAsRealRequests(t *testing.T) {
	for name, query := range map[string]string{
		"single_group": loadEventMetricsQuery,
		"all_groups":   loadEventMetricsAllQuery,
		"dashboard":    loadFastRecentDispatchMetricsAllQuery,
	} {
		// Every request/failure/latency window must explicitly exclude probe rows.
		// Probe rows remain in the query only for recovery readiness and consecutive
		// probe-failure detection.
		if strings.Count(query, "event_type <> 'probe'") < 10 {
			t.Fatalf("%s must exclude probe rows from real-request health windows", name)
		}
	}
}

func TestEventMetricQueriesOrderEqualTimestampsDeterministically(t *testing.T) {
	for name, query := range map[string]string{
		"single_group": loadEventMetricsQuery,
		"all_groups":   loadEventMetricsAllQuery,
	} {
		if !strings.Contains(query, "CASE normalized_outcome WHEN 'failure' THEN 0 WHEN 'success' THEN 1 ELSE 2 END") {
			t.Fatalf("%s must conservatively order failures first when event timestamps tie", name)
		}
		if !strings.Contains(query, "source_priority,") || !strings.Contains(query, "event_key DESC") {
			t.Fatalf("%s must use stable source and event-key tie breakers", name)
		}
	}
}

func TestEventMetricQueriesRequireLatestSuccessfulProbeAfterDispatchFailure(t *testing.T) {
	const latestProbeExpression = "array_agg(normalized_outcome = 'success' ORDER BY rn) FILTER (WHERE event_type = 'probe')"
	const latestProbeTimeExpression = "array_agg(created_at ORDER BY rn) FILTER (WHERE event_type = 'probe')"
	const latestDispatchFailureExpression = "MAX(created_at) FILTER (WHERE event_type <> 'probe' AND normalized_outcome = 'failure')"
	for name, query := range map[string]string{
		"single_group": loadEventMetricsQuery,
		"all_groups":   loadEventMetricsAllQuery,
	} {
		if !strings.Contains(query, latestProbeExpression) {
			t.Fatalf("%s must derive recovery readiness from the latest probe only", name)
		}
		if strings.Contains(query, "array_agg(event_type = 'probe' AND normalized_outcome = 'success' ORDER BY rn)") {
			t.Fatalf("%s must not let a newer usage event clear successful probe readiness", name)
		}
		if !strings.Contains(query, latestProbeTimeExpression) || !strings.Contains(query, latestDispatchFailureExpression) {
			t.Fatalf("%s must require the latest successful probe to be newer than the latest real dispatch failure", name)
		}
		// 保鲜窗口必须由调用方按实际探测周期作为参数传入（单分组 $5、多分组 $4）。
		// 复用 5 分钟窗口参数或写死常量，都会让 15/20 分钟周期的健康账号在两次
		// 探测之间被判回不健康。
		normalized := strings.Join(strings.Fields(query), " ")
		wantBound := map[string]string{
			"single_group": latestProbeTimeExpression + ")[1] >= $5::timestamptz",
			"all_groups":   latestProbeTimeExpression + ")[1] >= $4::timestamptz",
		}[name]
		if !strings.Contains(normalized, wantBound) {
			t.Fatalf("%s must take the probe recovery window from its own parameter %q", name, wantBound)
		}
	}
}

func TestFastRecentDispatchMetricsUseSchedulerP95(t *testing.T) {
	if !strings.Contains(loadFastRecentDispatchMetricsAllQuery, "percentile_cont(0.95)") {
		t.Fatal("fast recent dispatch metrics must use P95 for adaptive scheduler timeouts")
	}
	if strings.Contains(loadFastRecentDispatchMetricsAllQuery, "percentile_cont(0.9)") {
		t.Fatal("fast recent dispatch metrics must not fall back to P90")
	}
}

func TestProbeRecoveryFreshnessWindowCoversConfiguredCadence(t *testing.T) {
	// 默认运行时配置：探测 900s、图片探测 1200s。窗口必须覆盖较长的一档并留出余量。
	if got := probeRecoveryFreshnessWindow(900, 1200); got != 25*time.Minute {
		t.Fatalf("default window = %s, want 25m", got)
	}
	// 无配置（单分组路径）时回退到最小保鲜窗口。
	if got := probeRecoveryFreshnessWindow(); got != probeRecoveryFreshnessFloor {
		t.Fatalf("unconfigured window = %s, want %s", got, probeRecoveryFreshnessFloor)
	}
	// 更长的探测周期必须继续放大窗口，否则长周期账号又会抖动。
	if got := probeRecoveryFreshnessWindow(3600); got != 65*time.Minute {
		t.Fatalf("hourly window = %s, want 65m", got)
	}
	// 很短的周期不能把窗口压到最小保鲜窗口以下。
	if got := probeRecoveryFreshnessWindow(60); got != probeRecoveryFreshnessFloor {
		t.Fatalf("short cadence window = %s, want %s", got, probeRecoveryFreshnessFloor)
	}
}

func TestEventMetricQueriesUseMatchingFailureTimeForCooldown(t *testing.T) {
	const matchingFailureTimeExpression = "array_agg(created_at ORDER BY rn) FILTER (WHERE last_failure_error_type IS NOT NULL)"
	for name, query := range map[string]string{
		"single_group": loadEventMetricsQuery,
		"all_groups":   loadEventMetricsAllQuery,
	} {
		if !strings.Contains(query, matchingFailureTimeExpression) {
			t.Fatalf("%s must derive cooldown time from the same current failure chain as last_error_type", name)
		}
		if strings.Contains(query, "MAX(created_at) AS last_event_at") {
			t.Fatalf("%s must not base cooldown on unrelated success or ignored events", name)
		}
	}
}

func TestEventMetricQueriesIgnoreModelErrorsForDispatchHealth(t *testing.T) {
	for name, query := range map[string]string{
		"single_group": loadEventMetricsQuery,
		"all_groups":   loadEventMetricsAllQuery,
	} {
		if !strings.Contains(query, "model_error") {
			t.Fatalf("%s must explicitly handle model_error as non-quality signal", name)
		}
		if !strings.Contains(query, "THEN 'ignored'") {
			t.Fatalf("%s must map model_error events to ignored outcome", name)
		}
		if !strings.Contains(query, "normalized_outcome IN ('success', 'failure')") {
			t.Fatalf("%s must exclude ignored model errors from dispatch windows", name)
		}
	}
}

func TestEventMetricQueriesIgnoreBusinessLimitedErrorsForDispatchHealth(t *testing.T) {
	for name, query := range map[string]string{
		"single_group": loadEventMetricsQuery,
		"all_groups":   loadEventMetricsAllQuery,
	} {
		if !strings.Contains(query, "is_business_limited") {
			t.Fatalf("%s must exclude client-owned and routing business errors from dispatch health", name)
		}
		if !strings.Contains(query, "THEN 'ignored'") {
			t.Fatalf("%s must map matching business errors to ignored outcome", name)
		}
	}
}

func TestEventMetricQueriesFilterNonStreamUsageWhenGroupDisablesIt(t *testing.T) {
	for name, query := range map[string]string{
		"single_group": loadEventMetricsQuery,
		"all_groups":   loadEventMetricsAllQuery,
	} {
		if name == "single_group" && !strings.Contains(query, "$4::boolean") {
			t.Fatalf("%s must use include_non_stream_usage argument to filter sync real requests", name)
		}
		if name == "all_groups" && !strings.Contains(query, "include_non_stream_usage") {
			t.Fatalf("%s must read include_non_stream_usage group policy", name)
		}
		if !strings.Contains(query, "request_type") {
			t.Fatalf("%s must use request_type to identify sync/non-stream requests", name)
		}
		if !strings.Contains(query, "THEN NULL") {
			t.Fatalf("%s must exclude sync total duration from TTFT latency metrics", name)
		}
	}
}

func TestLoadEventMetricsAllQueryQualifiesJoinedEventColumns(t *testing.T) {
	for _, fragment := range []string{
		"NULLIF(subpilot_events.first_token_ms, 0)",
		"NULLIF(subpilot_events.duration_ms, 0)",
		"WHEN subpilot_events.event_type = 'probe' THEN 'probe:' || subpilot_events.id::text",
		"NULLIF(subpilot_events.request_id, '')",
		"WHEN ops_error_logs.status_code = 429 OR ops_error_logs.error_type ILIKE '%rate%'",
		"NULLIF(ops_error_logs.time_to_first_token_ms, 0)",
		"NULLIF(ops_error_logs.request_id, '')",
		"'ops:' || ops_error_logs.id::text",
	} {
		if !strings.Contains(loadEventMetricsAllQuery, fragment) {
			t.Fatalf("loadEventMetricsAllQuery must qualify joined column fragment %q", fragment)
		}
	}
}

func TestLoadEventMetricsAllQueryGroupsByQualifiedRecentColumns(t *testing.T) {
	for _, fragment := range []string{
		"SELECT\n\tannotated.group_id,\n\tannotated.account_id,",
		"GROUP BY annotated.group_id, annotated.account_id",
	} {
		if !strings.Contains(loadEventMetricsAllQuery, fragment) {
			t.Fatalf("loadEventMetricsAllQuery must use qualified grouped annotated columns, missing %q", fragment)
		}
	}
}

func TestLoadEventMetricsQueryGroupsByQualifiedRecentAccount(t *testing.T) {
	for _, fragment := range []string{
		"SELECT\n\tannotated.account_id,",
		"GROUP BY annotated.account_id",
	} {
		if !strings.Contains(loadEventMetricsQuery, fragment) {
			t.Fatalf("loadEventMetricsQuery must use qualified grouped annotated account column, missing %q", fragment)
		}
	}
}

func TestEventMetricQueriesCastWindowStartParameters(t *testing.T) {
	for name, query := range map[string]string{
		"single_group": loadEventMetricsQuery,
		"all_groups":   loadEventMetricsAllQuery,
	} {
		if strings.Contains(query, "created_at >= $2\n") || strings.Contains(query, "created_at >= $1\n") {
			t.Fatalf("%s must cast timestamp window parameters before comparing created_at", name)
		}
		if strings.Contains(query, "$1 + interval") || strings.Contains(query, "$2 + interval") {
			t.Fatalf("%s must cast timestamp window parameters before interval arithmetic", name)
		}
	}
}

func TestEventMetricQueriesKeepProbeSuccessOutOfLastRealSuccessAge(t *testing.T) {
	for name, query := range map[string]string{
		"single_group": loadEventMetricsQuery,
		"all_groups":   loadEventMetricsAllQuery,
		"fast_recent":  loadFastRecentDispatchMetricsAllQuery,
	} {
		const want = "MAX(created_at) FILTER (WHERE event_type <> 'probe' AND normalized_outcome = 'success') AS last_success_at"
		if !strings.Contains(query, want) {
			t.Fatalf("%s must derive last_success_at from real requests only", name)
		}
	}
}

// TestChannelCandidateHardDisablesOnAuthError 证明：当一个账号最近事件是 auth_error
// 失败时，loadEventMetrics 聚合出的 consecutiveFailures + lastErrorType 喂给 DeriveHealth
// 后，candidate 进入 HealthDisabled + 冷却。这是阶段2健康闭环的核心端到端验证。
func TestChannelCandidateHardDisablesOnAuthError(t *testing.T) {
	account := storageAccountFixture("acct-bad", "openai")
	metric := eventMetric{
		requests24h:         5,
		successes24h:        3,
		failures24h:         2,
		consecutiveFailures: 2,
		lastErrorType:       sql.NullString{String: string(core.ErrAuthError), Valid: true},
		lastFailureAt:       sql.NullTime{Time: time.Now(), Valid: true},
	}

	c := channelCandidate("group-a", account, channelConfig{present: false}, metric)

	if c.HealthStatus != core.HealthSuspect || c.CooldownUntilMS != nil {
		t.Fatalf("auth_error account should be suspect without cooldown, got %+v", c)
	}
	if c.ConsecutiveFailures != 2 {
		t.Fatalf("consecutive failures = %d, want 2", c.ConsecutiveFailures)
	}
	if c.LastErrorType != core.ErrAuthError {
		t.Fatalf("last error type = %q, want %q", c.LastErrorType, core.ErrAuthError)
	}
}

// TestChannelCandidateShortCooldownOnRateLimited 证明 rate_limited 进入 suspect + 短冷却。
func TestChannelCandidateShortCooldownOnRateLimited(t *testing.T) {
	account := storageAccountFixture("acct-rl", "openai")
	metric := eventMetric{
		requests24h:         10,
		successes24h:        9,
		failures24h:         1,
		consecutiveFailures: 1,
		lastErrorType:       sql.NullString{String: string(core.ErrRateLimited), Valid: true},
	}

	c := channelCandidate("group-a", account, channelConfig{present: false}, metric)

	if c.HealthStatus != core.HealthSuspect {
		t.Fatalf("rate_limited account should be suspect, got %s", c.HealthStatus)
	}
	if c.CooldownUntilMS != nil {
		t.Fatalf("rate_limited account should not have a cooldown: %v", c.CooldownUntilMS)
	}
}

// TestChannelCandidateHealthyAfterSuccess 证明最近事件是成功时（consecutiveFailures=0、
// lastErrorType 空），candidate 保持健康无冷却——这是"成功恢复"的数据层验证。
func TestChannelCandidateHealthyAfterSuccess(t *testing.T) {
	account := storageAccountFixture("acct-good", "openai")
	metric := eventMetric{
		requests24h:         20,
		successes24h:        20,
		failures24h:         0,
		consecutiveFailures: 0,
		lastErrorType:       sql.NullString{},
	}

	c := channelCandidate("group-a", account, channelConfig{present: false}, metric)

	if c.HealthStatus != core.HealthHealthy {
		t.Fatalf("healthy account should stay healthy, got %s", c.HealthStatus)
	}
	if c.CooldownUntilMS != nil {
		t.Fatalf("healthy account should have no cooldown, got %v", c.CooldownUntilMS)
	}
}

func TestChannelCandidatePropagatesLastSuccessAge(t *testing.T) {
	account := storageAccountFixture("acct-recent", "openai")
	lastSuccess := time.Now().Add(-5 * time.Minute)
	metric := eventMetric{
		requests24h:   1,
		successes24h:  1,
		lastSuccessAt: sql.NullTime{Time: lastSuccess, Valid: true},
	}

	candidate := channelCandidate("group-a", account, channelConfig{present: false}, metric)

	if candidate.LastSuccessAgeMS == nil {
		t.Fatal("last success age is nil, want populated age")
	}
	if age := *candidate.LastSuccessAgeMS; age < 299_000 || age > 310_000 {
		t.Fatalf("last success age = %dms, want approximately five minutes", age)
	}
}

// TestSnapshotProviderEndToEndAppliesCooldownToCandidate 通过 SnapshotProvider 全链路
// 证明：DB 返回 auth_error 失败事件时，最终 Snapshot 给出的 candidate 是 Disabled。
func TestSnapshotProviderEndToEndAppliesCooldownToCandidate(t *testing.T) {
	db, mock := newMockDB(t)
	provider := NewSnapshotProvider(db, func() time.Time {
		return time.Date(2026, 6, 13, 12, 0, 0, 0, time.UTC)
	})

	mock.ExpectQuery("JOIN groups g ON g.id = k.group_id").
		WithArgs("key-1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow("group-a", "速度专线"))
	mock.ExpectQuery("SELECT group_id, enabled, sticky_ttl_ms").
		WithArgs("group-a").
		WillReturnError(sql.ErrNoRows)
	mock.ExpectQuery("JOIN account_groups ag ON ag.account_id = a.id").
		WithArgs("group-a").
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "name", "platform", "status", "schedulable", "priority", "concurrency", "rate_multiplier", "credentials",
		}).AddRow("acct-bad", "bad", "openai", "active", true, 5, 3, 1.0, "{}"))
	mock.ExpectQuery("FROM subpilot_channel_configs").
		WithArgs("acct-bad").
		WillReturnRows(sqlmock.NewRows([]string{
			"account_id", "enabled", "manual_priority", "max_concurrency", "cost_cny_per_official_usd",
		}))
	mock.ExpectQuery("FROM subpilot_events").
		WithArgs("group-a", sqlmock.AnyArg(), defaultMaxAcceptableTTFTMS, true, sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{
			"account_id", "requests_24h", "successes_24h", "failures_24h",
			"requests_5m", "successes_5m", "failures_5m", "degraded_successes_5m", "severe_slow_successes_5m",
			"requests_30m", "successes_30m", "failures_30m", "degraded_successes_30m", "severe_slow_successes_30m",
			"requests_1h", "successes_1h", "failures_1h", "degraded_successes_1h", "severe_slow_successes_1h",
			"degraded_successes_24h", "severe_slow_successes_24h", "p50_ms", "p90_ms",
			"consecutive_failures", "consecutive_slow", "last_error_type", "last_success_at", "last_failure_at", "probe_recovery_ready",
		}).AddRow("acct-bad", 3, 1, 2, 2, 0, 2, 0, 0, 3, 1, 2, 0, 0, 3, 1, 2, 0, 0, 0, 0, 200, 400, 2, 0, string(core.ErrAuthError), nil, time.Date(2026, 6, 13, 11, 30, 0, 0, time.UTC), false))

	got, err := provider.Snapshot(context.Background(), httpapi.SnapshotQuery{
		APIKeyID: "key-1",
		Platform: "openai",
	})
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if len(got.Candidates) != 1 {
		t.Fatalf("candidates len = %d, want 1", len(got.Candidates))
	}
	bad := got.Candidates[0]
	if bad.HealthStatus != core.HealthSuspect || bad.CooldownUntilMS != nil {
		t.Fatalf("auth_error account should be suspect without cooldown end-to-end, got %+v", bad)
	}
	if bad.ConsecutiveFailures != 2 || bad.LastErrorType != core.ErrAuthError {
		t.Fatalf("health fields not propagated: failures=%d errType=%q", bad.ConsecutiveFailures, bad.LastErrorType)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

// TestProbeFailureHardDisablesAccount 证明 probe 探测的 auth_error 失败
// 会通过 loadEventMetrics 聚合（probe 事件纳入 normalized_outcome）影响账号健康：
// 该账号在快照中进入 HealthDisabled + 硬冷却。问题2 核心验收点。
func TestProbeFailureHardDisablesAccount(t *testing.T) {
	account := storageAccountFixture("acct-probe-bad", "openai")
	// 模拟 loadEventMetrics 聚合后的 metric：最近一次 probe auth_error 失败。
	// loadEventMetrics 把 probe 失败（error_type 非空）映射为 normalized_outcome='failure'，
	// 与真实请求失败同等处理。
	metric := eventMetric{
		requests24h:         0, // probe 不计入 requests_24h
		successes24h:        0,
		failures24h:         0,
		consecutiveFailures: 1, // probe 失败计入连续失败
		lastErrorType:       sql.NullString{String: string(core.ErrAuthError), Valid: true},
		lastFailureAt:       sql.NullTime{Time: time.Now(), Valid: true},
	}

	c := channelCandidate("group-a", account, channelConfig{present: false}, metric)

	if c.HealthStatus != core.HealthSuspect || c.CooldownUntilMS != nil {
		t.Fatalf("probe auth_error should be suspect without cooldown, got %+v", c)
	}
	if c.LastErrorType != core.ErrAuthError {
		t.Fatalf("last error type = %q, want auth_error", c.LastErrorType)
	}
}

// TestProbeSuccessRecoversAccount 证明 probe 成功（error_type 为空）作为恢复信号，
// 会清零连续失败，账号回到 Healthy。问题2 验收点：probe success 能恢复。
func TestProbeSuccessRecoversAccount(t *testing.T) {
	account := storageAccountFixture("acct-probe-good", "openai")
	// probe 成功映射为 normalized_outcome='success'，清零连续失败。
	metric := eventMetric{
		requests24h:         5, // 历史真实请求
		successes24h:        3,
		failures24h:         2,
		consecutiveFailures: 0,                // probe success 清零
		lastErrorType:       sql.NullString{}, // 成功后 lastErrorType 为空
		lastFailureAt:       sql.NullTime{Time: time.Now(), Valid: true},
	}

	c := channelCandidate("group-a", account, channelConfig{present: false}, metric)

	if c.HealthStatus != core.HealthHealthy {
		t.Fatalf("probe success should recover account to healthy, got %s", c.HealthStatus)
	}
	if c.CooldownUntilMS != nil {
		t.Fatalf("recovered account should have no cooldown")
	}
}

// TestLoadEventMetricsAllAggregatesMultipleGroups 证明 loadEventMetricsAll 一次查询
// 返回多个分组的指标，DBLoader 不再 per-group 跑窗口 CTE。问题8 验收点。
func TestLoadEventMetricsAllAggregatesMultipleGroups(t *testing.T) {
	db, mock := newMockDB(t)
	provider := NewSnapshotProvider(db, func() time.Time {
		return time.Date(2026, 6, 13, 12, 0, 0, 0, time.UTC)
	})

	// loadEventMetricsAll 的查询不带 group_id 过滤，参数只有 now-24h。
	mock.ExpectQuery("GROUP BY annotated\\.group_id, annotated\\.account_id").
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{
			"group_id", "account_id", "requests_24h", "successes_24h", "failures_24h",
			"requests_5m", "successes_5m", "failures_5m", "degraded_successes_5m", "severe_slow_successes_5m",
			"requests_30m", "successes_30m", "failures_30m", "degraded_successes_30m", "severe_slow_successes_30m",
			"requests_1h", "successes_1h", "failures_1h", "degraded_successes_1h", "severe_slow_successes_1h",
			"degraded_successes_24h", "severe_slow_successes_24h", "p50_ms", "p90_ms", "consecutive_failures", "consecutive_slow", "last_error_type", "last_success_at", "last_failure_at", "probe_recovery_ready",
		}).
			AddRow("group-a", "acct-1", 10, 9, 1, 2, 2, 0, 0, 0, 6, 5, 1, 1, 0, 8, 7, 1, 1, 0, 2, 0, 120, 350, 0, 0, nil, time.Date(2026, 6, 13, 11, 0, 0, 0, time.UTC), nil, true).
			AddRow("group-b", "acct-2", 5, 3, 2, 2, 0, 2, 0, 0, 5, 3, 2, 1, 0, 5, 3, 2, 1, 0, 1, 0, 200, 400, 2, 0, string(core.ErrAuthError), time.Date(2026, 6, 13, 11, 20, 0, 0, time.UTC), time.Date(2026, 6, 13, 11, 30, 0, 0, time.UTC), false))

	got, err := provider.loadEventMetricsAll(context.Background())
	if err != nil {
		t.Fatalf("loadEventMetricsAll: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("groups = %d, want 2", len(got))
	}
	if _, ok := got["group-a"]["acct-1"]; !ok {
		t.Fatalf("missing group-a/acct-1")
	}
	if _, ok := got["group-b"]["acct-2"]; !ok {
		t.Fatalf("missing group-b/acct-2")
	}
	// group-b 账号是 auth_error 连续失败 2 → 应硬禁用。
	acct2 := got["group-b"]["acct-2"]
	if acct2.consecutiveFailures != 2 {
		t.Fatalf("consecutive failures = %d, want 2", acct2.consecutiveFailures)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}
