package sync

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pilot/core"
	httpapi "github.com/Wei-Shaw/sub2api/internal/pilot/http"

	"github.com/DATA-DOG/go-sqlmock"
)

func newMockDB(t *testing.T) (*sql.DB, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db, mock
}

func TestApplyVideoCredentialMutationAddsVideoPricingRule(t *testing.T) {
	credentials := map[string]any{
		"video_pricing": []any{map[string]any{"model": "existing", "resolution": "720p", "price_per_second": 1.0}},
	}
	changed, err := applyVideoCredentialMutation(credentials, httpapi.VideoPriceMonitorMutationDTO{
		Type: "add_rule", Model: "new-model", Resolution: "1080p", BillingUnit: "per_second", LocalPrice: 2.4,
	})
	if err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	rules, ok := credentials["video_pricing"].([]any)
	if !ok || len(rules) != 2 {
		t.Fatalf("rules=%#v", credentials["video_pricing"])
	}
	newRule, _ := rules[1].(map[string]any)
	if videoRuleString(newRule["model"]) != "new-model" || videoRuleString(newRule["resolution"]) != "1080p" || videoRuleFloat(newRule["price_per_second"]) != 2.4 {
		t.Fatalf("new rule=%#v", newRule)
	}
	changed, err = applyVideoCredentialMutation(credentials, httpapi.VideoPriceMonitorMutationDTO{
		Type: "add_rule", Model: "new-model", Resolution: "1080p", BillingUnit: "per_second", LocalPrice: 2.4,
	})
	if err != nil || changed {
		t.Fatalf("duplicate add changed=%v err=%v", changed, err)
	}
}

func TestApplyVideoCredentialMutationRestoresMappingForMappedRule(t *testing.T) {
	credentials := map[string]any{
		"video_pricing": []any{},
		"model_mapping": map[string]any{},
	}
	changed, err := applyVideoCredentialMutation(credentials, httpapi.VideoPriceMonitorMutationDTO{
		Type: "add_rule", Model: "public-model", UpstreamModel: "channel:upstream-model", Resolution: "720p", LocalPrice: 1,
	})
	if err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	mapping, _ := credentials["model_mapping"].(map[string]any)
	if got := videoRuleString(mapping["public-model"]); got != "channel:upstream-model" {
		t.Fatalf("mapping=%q", got)
	}
}

func TestIndependentDashboardQueryContextDoesNotInheritParentDeadline(t *testing.T) {
	type contextKey string
	const key contextKey = "request-id"
	parent, cancelParent := context.WithCancel(context.WithValue(context.Background(), key, "req-1"))
	cancelParent()

	queryCtx, cancelQuery := independentDashboardQueryContext(parent, time.Second)
	defer cancelQuery()
	if err := queryCtx.Err(); err != nil {
		t.Fatalf("independent query context inherited parent cancellation: %v", err)
	}
	if got := queryCtx.Value(key); got != "req-1" {
		t.Fatalf("request value = %v, want req-1", got)
	}
	deadline, ok := queryCtx.Deadline()
	if !ok || time.Until(deadline) <= 0 || time.Until(deadline) > time.Second {
		t.Fatalf("unexpected independent deadline: %v, %v", deadline, ok)
	}
}

func TestChannelCandidateFallsBackToNativeRateMultiplierCost(t *testing.T) {
	account := storageAccountFixture("acct-cost-fallback", "openai")
	account.RateMultiplier = 0.25

	candidate := channelCandidate("group-a", account, channelConfig{present: false}, eventMetric{})

	if candidate.CostCNYPerOfficialUSD == nil || *candidate.CostCNYPerOfficialUSD != 0.25 {
		t.Fatalf("candidate cost = %v, want native rate multiplier fallback 0.25", candidate.CostCNYPerOfficialUSD)
	}
}

func TestChannelCandidateWithNoRealRequestsIsIdleNotHundredPercent(t *testing.T) {
	account := storageAccountFixture("acct-idle", "openai")
	candidate := channelCandidate("group-a", account, channelConfig{}, eventMetric{})

	if candidate.Requests24h != 0 {
		t.Fatalf("requests24h = %d, want 0", candidate.Requests24h)
	}
	if candidate.SuccessRate24h != 0 {
		t.Fatalf("successRate24h = %v, want 0 for an idle account", candidate.SuccessRate24h)
	}
	if candidate.HealthStatus != core.HealthHealthy {
		t.Fatalf("idle account health = %q, want healthy (idle is not failure)", candidate.HealthStatus)
	}
}

func TestChannelCandidateConfiguredCostOverridesRateMultiplier(t *testing.T) {
	account := storageAccountFixture("acct-configured-cost", "openai")
	account.RateMultiplier = 0.25
	config := channelConfig{
		present:               true,
		enabled:               true,
		costCNYPerOfficialUSD: sql.NullFloat64{Float64: 0.06, Valid: true},
	}

	candidate := channelCandidate("group-a", account, config, eventMetric{})

	if candidate.CostCNYPerOfficialUSD == nil || *candidate.CostCNYPerOfficialUSD != 0.06 {
		t.Fatalf("candidate cost = %v, want configured cost 0.06", candidate.CostCNYPerOfficialUSD)
	}
}

func expectDispatchEventMetrics(mock sqlmock.Sqlmock, rows ...[]any) {
	columns := []string{
		"group_id", "account_id", "requests_24h", "successes_24h", "failures_24h",
		"requests_5m", "successes_5m", "failures_5m", "degraded_successes_5m", "severe_slow_successes_5m",
		"requests_30m", "successes_30m", "failures_30m", "degraded_successes_30m", "severe_slow_successes_30m",
		"requests_1h", "successes_1h", "failures_1h", "degraded_successes_1h", "severe_slow_successes_1h",
		"degraded_successes_24h", "severe_slow_successes_24h", "p50_ms", "p90_ms", "consecutive_failures",
		"consecutive_slow", "last_error_type", "last_success_at", "last_failure_at", "probe_recovery_ready",
	}
	mockRows := sqlmock.NewRows(columns)
	for _, row := range rows {
		values := make([]driver.Value, len(row))
		for i, value := range row {
			values[i] = value
		}
		if len(values) < len(columns)-1 {
			values = append(values[:15], append([]driver.Value{0, 0, 0, 0, 0}, values[15:]...)...)
		}
		if len(values) == len(columns)-2 {
			// Legacy fixtures provided last_failure_at but not the new last_success_at.
			values = append(values[:len(values)-1], nil, values[len(values)-1], false)
		} else if len(values) == len(columns)-1 {
			values = append(values, false)
		}
		mockRows.AddRow(values...)
	}
	mock.ExpectQuery("WITH raw_events").
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnRows(mockRows)
}

func expectDashboardErrorDetails(mock sqlmock.Sqlmock, rows ...[]any) {
	columns := []string{"group_id", "account_id", "status_code", "error_type", "error_message", "count_30m", "last_seen_at"}
	mockRows := sqlmock.NewRows(columns)
	for _, row := range rows {
		values := make([]driver.Value, len(row))
		for i, value := range row {
			values[i] = value
		}
		mockRows.AddRow(values...)
	}
	mock.ExpectQuery("raw_errors AS").
		WithArgs(sqlmock.AnyArg()).
		WillReturnRows(mockRows)
}

func TestSnapshotProviderResolvesAPIKeyAndReturnsOnlyGroupAccounts(t *testing.T) {
	db, mock := newMockDB(t)
	provider := NewSnapshotProvider(db, func() time.Time {
		return time.Date(2026, 6, 13, 12, 0, 0, 0, time.UTC)
	})

	mock.ExpectQuery("JOIN groups g ON g.id = k.group_id").
		WithArgs("key-1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow("group-a", "速度专线"))
	mock.ExpectQuery("SELECT group_id, enabled, sticky_ttl_ms").
		WithArgs("group-a").
		WillReturnRows(sqlmock.NewRows([]string{
			"group_id", "enabled", "sticky_ttl_ms", "max_acceptable_ttft_ms", "forced_account_id", "forced_fallback", "probe_interval_seconds", "dispatch_strategy", "include_non_stream_usage", "policy", "preferred_account_id",
		}).AddRow("group-a", true, int64(90000), 1800, "acct-1", "reject", 60, "cost_first", true, []byte(`{"dispatch_strategy":"cost_first","include_non_stream_usage":true}`), ""))
	mock.ExpectQuery("JOIN account_groups ag ON ag.account_id = a.id").
		WithArgs("group-a").
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "name", "platform", "type", "status", "schedulable", "group_priority", "account_priority", "concurrency", "rate_multiplier", "credentials",
		}).
			AddRow("acct-1", "primary", "openai", "setup-token", "active", true, 3, 10, 3, 1.0, "{}").
			AddRow("acct-2", "disabled", "openai", "apikey", "inactive", false, 4, 2, 1, 1.0, "{}"))
	mock.ExpectQuery("FROM subpilot_channel_configs").
		WithArgs("acct-1", "acct-2").
		WillReturnRows(sqlmock.NewRows([]string{
			"account_id", "enabled", "manual_priority", "max_concurrency", "cost_cny_per_official_usd",
		}).
			AddRow("acct-1", true, 7, 9, 0.8).
			AddRow("acct-2", true, 1, 5, 0.6))
	mock.ExpectQuery("FROM subpilot_events").
		WithArgs("group-a", sqlmock.AnyArg(), 1800, true, sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{
			"account_id", "requests_24h", "successes_24h", "failures_24h",
			"requests_5m", "successes_5m", "failures_5m", "degraded_successes_5m", "severe_slow_successes_5m",
			"requests_30m", "successes_30m", "failures_30m", "degraded_successes_30m", "severe_slow_successes_30m",
			"requests_1h", "successes_1h", "failures_1h", "degraded_successes_1h", "severe_slow_successes_1h",
			"degraded_successes_24h", "severe_slow_successes_24h", "p50_ms", "p90_ms",
			"consecutive_failures", "consecutive_slow", "last_error_type", "last_success_at", "last_failure_at", "probe_recovery_ready",
		}).AddRow("acct-1", 10, 9, 1, 2, 2, 0, 0, 0, 6, 5, 1, 1, 0, 8, 7, 1, 1, 0, 2, 0, 120, 350, 0, 0, nil, time.Date(2026, 6, 13, 11, 0, 0, 0, time.UTC), nil, false))

	got, err := provider.Snapshot(context.Background(), httpapi.SnapshotQuery{
		APIKeyID: "key-1",
		Platform: "openai",
		Model:    "gpt-4.1",
	})
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if got.GroupID != "group-a" {
		t.Fatalf("group_id = %q, want group-a", got.GroupID)
	}
	if got.GroupName != "速度专线" {
		t.Fatalf("group_name = %q, want 速度专线", got.GroupName)
	}
	if got.GroupConfig.GroupID != "group-a" || got.GroupConfig.ForcedAccountID != "acct-1" || got.GroupConfig.ForcedFallback != "reject" || got.GroupConfig.MaxAcceptableTTFTMS != 1800 || got.GroupConfig.StickyTTLMS != 90000 || got.GroupConfig.DispatchStrategy != "cost_first" {
		t.Fatalf("group config = %+v", got.GroupConfig)
	}
	if len(got.Candidates) != 2 {
		t.Fatalf("candidates len = %d, want 2", len(got.Candidates))
	}
	first := got.Candidates[0]
	if first.AccountID != "acct-1" || first.GroupIDs[0] != "group-a" || !first.Enabled {
		t.Fatalf("first candidate identity/enabled = %+v", first)
	}
	if first.HealthStatus != core.HealthHealthy || first.MaxConcurrency != 9 || first.ManualPriority != 7 || first.NativePriority != 3 || first.AccountType != "setup-token" {
		t.Fatalf("first candidate config = %+v", first)
	}
	// acct-1 最近事件是 success（consecutive_failures=0），应为健康且无冷却。
	if first.ConsecutiveFailures != 0 || first.CooldownUntilMS != nil {
		t.Fatalf("healthy account should have no cooldown: %+v", first)
	}
	if first.CostCNYPerOfficialUSD == nil || *first.CostCNYPerOfficialUSD != 0.8 {
		t.Fatalf("cost = %v, want 0.8", first.CostCNYPerOfficialUSD)
	}
	if first.Requests24h != 10 || first.SuccessRate24h != 0.9 || first.ErrorRate24h != 0.1 {
		t.Fatalf("metrics = %+v", first)
	}
	second := got.Candidates[1]
	if second.Enabled || second.HealthStatus != core.HealthDisabled || second.MaxConcurrency != 5 {
		t.Fatalf("second candidate should be disabled with config max concurrency: %+v", second)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestDashboardDispatchHealthBadgeUsesSchedulerGrade(t *testing.T) {
	row := dashboardChannelRow{
		accountID:      "acct-slow",
		name:           "slow but mostly available",
		platform:       "openai",
		status:         "active",
		schedulable:    true,
		priority:       10,
		concurrency:    3,
		rateMultiplier: 0.7,
		groupID:        "group-a",
		channelEnabled: true,
		manualPriority: 10,
		maxConcurrency: 3,
	}
	group := httpapi.DashboardGroupDTO{
		ID:                  "group-a",
		MaxAcceptableTTFTMS: 2500,
		DispatchStrategy:    "stable_first",
	}
	displayMetric := dashboardEventMetric{
		requests24h:  100,
		successes24h: 98,
		failures24h:  2,
		metrics5m: core.WindowMetrics{
			Requests:          10,
			Successes:         10,
			DegradedSuccesses: 5,
		},
		metrics30m: core.WindowMetrics{
			Requests:  60,
			Successes: 58,
			Failures:  2,
		},
		p90TTFTMS: sql.NullInt64{Int64: 2400, Valid: true},
	}
	dispatchMetric := dashboardMetricAsEventMetric(displayMetric)

	if status := dashboardStatus(row, displayMetric); status != "healthy" {
		t.Fatalf("test setup: legacy dashboard status = %q, want healthy", status)
	}

	grade := dashboardDispatchHealth(row, group, dispatchMetric)

	if grade.Grade != string(core.CandidateHealthDegraded) {
		t.Fatalf("dispatch grade = %q, want degraded", grade.Grade)
	}
	if grade.Text == statusText("healthy") {
		t.Fatalf("dispatch badge text should not reuse legacy healthy status text: %+v", grade)
	}
	if !stringSliceContains(grade.Reasons, "5m 慢请求率超过 40%") {
		t.Fatalf("dispatch reasons = %#v, want 5m slow-rate reason", grade.Reasons)
	}
}

func TestDashboardDispatchHealthIgnoresOld24hSevereSlowWhenRecentWindowsHealthy(t *testing.T) {
	row := dashboardChannelRow{
		accountID:      "acct-old-slow",
		name:           "recently healthy",
		platform:       "openai",
		status:         "active",
		schedulable:    true,
		priority:       10,
		concurrency:    3,
		rateMultiplier: 0.7,
		groupID:        "group-a",
		channelEnabled: true,
		manualPriority: 10,
		maxConcurrency: 3,
	}
	group := httpapi.DashboardGroupDTO{
		ID:                  "group-a",
		MaxAcceptableTTFTMS: 2500,
		DispatchStrategy:    "stable_first",
	}
	displayMetric := dashboardEventMetric{
		requests24h:            240,
		successes24h:           236,
		failures24h:            4,
		severeSlowSuccesses24h: 9,
		metrics5m: core.WindowMetrics{
			Requests:  12,
			Successes: 12,
			Failures:  0,
		},
		metrics30m: core.WindowMetrics{
			Requests:  60,
			Successes: 60,
			Failures:  0,
		},
		p90TTFTMS: sql.NullInt64{Int64: 1800, Valid: true},
	}
	dispatchMetric := dashboardMetricAsEventMetric(displayMetric)

	grade := dashboardDispatchHealth(row, group, dispatchMetric)

	if grade.Grade != string(core.CandidateHealthHealthy) {
		t.Fatalf("dispatch grade = %q, want healthy; reasons=%#v", grade.Grade, grade.Reasons)
	}
	if stringSliceContains(grade.Reasons, "24h 严重慢请求超过 5 次") {
		t.Fatalf("dispatch reasons = %#v, should not show 24h severe slow as a health degradation reason", grade.Reasons)
	}
	if status := dashboardStatusFromDispatchHealth(row, grade.Grade); status != "healthy" {
		t.Fatalf("dashboard status = %q, want healthy when current dispatch health is healthy", status)
	}
}

func TestDashboardStatusFromDispatchHealthPreservesDisabledState(t *testing.T) {
	row := dashboardChannelRow{status: "active", schedulable: false, channelEnabled: true}
	if status := dashboardStatusFromDispatchHealth(row, string(core.CandidateHealthHealthy)); status != "cooldown" {
		t.Fatalf("dashboard status = %q, want cooldown for a disabled account", status)
	}
}

func TestDashboardDispatchHealthUnavailableDoesNotReportHealthy(t *testing.T) {
	health := dashboardDispatchHealthUnavailable()
	if health.Grade != dashboardHealthUnknownGrade || health.Text != "健康未知" {
		t.Fatalf("unavailable health = %+v", health)
	}
	row := dashboardChannelRow{status: "active", schedulable: true, channelEnabled: true}
	if status := dashboardStatusFromDispatchHealth(row, health.Grade); status != "degraded" {
		t.Fatalf("unknown dashboard status = %q, want degraded", status)
	}
}

func TestDashboardDispatchHealthDistinguishesRecoveryFromManualDisable(t *testing.T) {
	group := httpapi.DashboardGroupDTO{ID: "group-a", MaxAcceptableTTFTMS: 2500}

	recovering := dashboardDispatchHealth(dashboardChannelRow{
		accountID:      "acct-error",
		groupID:        "group-a",
		platform:       "openai",
		status:         "error",
		schedulable:    false,
		channelEnabled: true,
	}, group, eventMetric{})
	if recovering.Text != "等待恢复" {
		t.Fatalf("recovering text = %q, want 等待恢复", recovering.Text)
	}

	disabled := dashboardDispatchHealth(dashboardChannelRow{
		accountID:      "acct-disabled",
		groupID:        "group-a",
		platform:       "openai",
		status:         "active",
		schedulable:    false,
		channelEnabled: true,
	}, group, eventMetric{})
	if disabled.Text != "已停用" {
		t.Fatalf("disabled text = %q, want 已停用", disabled.Text)
	}
}

func TestDashboardDispatchHealthDoesNotShowCooldownAfterGreenProbe(t *testing.T) {
	group := httpapi.DashboardGroupDTO{ID: "group-a", MaxAcceptableTTFTMS: 2500}
	health := dashboardDispatchHealth(dashboardChannelRow{
		accountID:      "acct-cooling",
		groupID:        "group-a",
		platform:       "openai",
		status:         "active",
		schedulable:    true,
		channelEnabled: true,
		maxConcurrency: 1,
	}, group, eventMetric{
		lastErrorType:      sql.NullString{String: string(core.ErrRateLimited), Valid: true},
		lastFailureAt:      sql.NullTime{Time: time.Now().Add(-20 * time.Second), Valid: true},
		probeRecoveryReady: true,
	})

	if health.Grade != string(core.CandidateHealthDegraded) {
		t.Fatalf("grade = %q, want degraded without cooldown", health.Grade)
	}
	if strings.Contains(health.Text, "冷却") {
		t.Fatalf("text = %q, must not show cooldown", health.Text)
	}
	if stringSliceContains(health.Reasons, "冷却") {
		t.Fatalf("reasons = %#v, must not contain cooldown", health.Reasons)
	}
}

func stringSliceContains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func TestSnapshotProviderMetricsIgnoreProbeEventsInRequestTotal(t *testing.T) {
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
		}).AddRow("acct-1", "primary", "openai", "active", true, 10, 3, 1.0, "{}"))
	mock.ExpectQuery("FROM subpilot_channel_configs").
		WithArgs("acct-1").
		WillReturnRows(sqlmock.NewRows([]string{
			"account_id", "enabled", "manual_priority", "max_concurrency", "cost_cny_per_official_usd",
		}))
	mock.ExpectQuery("event_type IN \\('success', 'failure', 'probe'\\)").
		WithArgs("group-a", sqlmock.AnyArg(), defaultMaxAcceptableTTFTMS, true, sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{
			"account_id", "requests_24h", "successes_24h", "failures_24h",
			"requests_5m", "successes_5m", "failures_5m", "degraded_successes_5m", "severe_slow_successes_5m",
			"requests_30m", "successes_30m", "failures_30m", "degraded_successes_30m", "severe_slow_successes_30m",
			"requests_1h", "successes_1h", "failures_1h", "degraded_successes_1h", "severe_slow_successes_1h",
			"degraded_successes_24h", "severe_slow_successes_24h", "p50_ms", "p90_ms",
			"consecutive_failures", "consecutive_slow", "last_error_type", "last_success_at", "last_failure_at", "probe_recovery_ready",
		}).AddRow("acct-1", 2, 1, 1, 1, 1, 0, 0, 0, 2, 1, 1, 0, 0, 2, 1, 1, 0, 0, 0, 0, 120, 350, 0, 0, nil, time.Date(2026, 6, 13, 11, 0, 0, 0, time.UTC), nil, false))

	got, err := provider.Snapshot(context.Background(), httpapi.SnapshotQuery{
		APIKeyID: "key-1",
		Platform: "openai",
	})
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if got.Candidates[0].Requests24h != 2 || got.Candidates[0].SuccessRate24h != 0.5 {
		t.Fatalf("metrics = %+v", got.Candidates[0])
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestSnapshotProviderDefaultsMissingGroupConfig(t *testing.T) {
	db, mock := newMockDB(t)
	provider := NewSnapshotProvider(db, nil)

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
		}))
	mock.ExpectQuery("FROM subpilot_events").
		WithArgs("group-a", sqlmock.AnyArg(), defaultMaxAcceptableTTFTMS, true, sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{
			"account_id", "requests_24h", "successes_24h", "failures_24h",
			"requests_5m", "successes_5m", "failures_5m", "degraded_successes_5m", "severe_slow_successes_5m",
			"requests_30m", "successes_30m", "failures_30m", "degraded_successes_30m", "severe_slow_successes_30m",
			"requests_1h", "successes_1h", "failures_1h", "degraded_successes_1h", "severe_slow_successes_1h",
			"degraded_successes_24h", "severe_slow_successes_24h", "p50_ms", "p90_ms",
			"consecutive_failures", "consecutive_slow", "last_error_type", "last_success_at", "last_failure_at",
		}))

	got, err := provider.Snapshot(context.Background(), httpapi.SnapshotQuery{
		APIKeyID: "key-1",
		Platform: "openai",
		Model:    "gpt-4.1",
	})
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if got.GroupConfig.GroupID != "group-a" || !got.GroupConfig.Enabled || got.GroupConfig.ForcedFallback != "smart" {
		t.Fatalf("group config = %+v", got.GroupConfig)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestAdminStoreRoundTripsGroupAndChannelConfig(t *testing.T) {
	db, mock := newMockDB(t)
	store := NewAdminStore(db)
	cost := 0.75

	mock.ExpectExec("INSERT INTO subpilot_group_configs").
		WithArgs("group-a", true, int64(90000), 1800, "acct-1", "strict", 60, "", sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectQuery("SELECT group_id, enabled, sticky_ttl_ms").
		WithArgs("group-a").
		WillReturnRows(sqlmock.NewRows([]string{
			"group_id", "enabled", "sticky_ttl_ms", "max_acceptable_ttft_ms", "forced_account_id", "forced_fallback", "probe_interval_seconds", "dispatch_strategy", "include_non_stream_usage", "policy", "preferred_account_id",
		}).AddRow("group-a", true, int64(90000), 1800, "acct-1", "strict", 60, "cost_first", true, []byte(`{"dispatch_strategy":"cost_first","include_non_stream_usage":true}`), ""))
	// SaveChannelConfig 现在走事务：BeginTx → 读旧成本 → upsert 配置 → 关闭旧历史 → 插入新历史 → Commit。
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT cost_cny_per_official_usd FROM subpilot_channel_configs").
		WithArgs("acct-1").
		WillReturnError(sql.ErrNoRows) // 新账号无旧记录
	mock.ExpectExec("INSERT INTO subpilot_channel_configs").
		WithArgs("acct-1", false, 4, 8, cost, 45, "gpt-4.1-mini", "reply only READY", true, "claude_code").
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec("UPDATE subpilot_channel_cost_history SET effective_to").
		WithArgs("acct-1").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec("INSERT INTO subpilot_channel_cost_history").
		WithArgs("acct-1", cost).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()
	mock.ExpectQuery("SELECT account_id, enabled, manual_priority").
		WithArgs("acct-1").
		WillReturnRows(sqlmock.NewRows([]string{
			"account_id", "enabled", "manual_priority", "max_concurrency", "cost_cny_per_official_usd", "probe_interval_seconds", "probe_model", "probe_prompt", "probe_as_claude_code", "client_type",
		}).AddRow("acct-1", false, 4, 8, cost, 45, "gpt-4.1-mini", "reply only READY", true, "claude_code"))

	err := store.SaveGroupConfig(context.Background(), httpapi.GroupConfigDTO{
		GroupID:               "group-a",
		Enabled:               true,
		StickyTTLMS:           90000,
		MaxAcceptableTTFTMS:   1800,
		ForcedAccountID:       "acct-1",
		ForcedFallback:        "strict",
		ProbeIntervalSeconds:  60,
		DispatchStrategy:      "cost_first",
		IncludeNonStreamUsage: true,
	})
	if err != nil {
		t.Fatalf("SaveGroupConfig: %v", err)
	}
	group, err := store.GetGroupConfig(context.Background(), "group-a")
	if err != nil {
		t.Fatalf("GetGroupConfig: %v", err)
	}
	if group.ForcedAccountID != "acct-1" || group.ForcedFallback != "strict" || group.StickyTTLMS != 90000 || group.MaxAcceptableTTFTMS != 1800 || group.ProbeIntervalSeconds != 60 || group.DispatchStrategy != "cost_first" {
		t.Fatalf("group config = %+v", group)
	}

	err = store.SaveChannelConfig(context.Background(), httpapi.ChannelConfigDTO{
		AccountID:             "acct-1",
		Enabled:               false,
		ManualPriority:        4,
		MaxConcurrency:        8,
		CostCNYPerOfficialUSD: &cost,
		ProbeIntervalSeconds:  45,
		ProbeModel:            "gpt-4.1-mini",
		ProbePrompt:           "reply only READY",
		ProbeAsClaudeCode:     true,
		ClientType:            "claude_code",
	})
	if err != nil {
		t.Fatalf("SaveChannelConfig: %v", err)
	}
	channel, err := store.GetChannelConfig(context.Background(), "acct-1")
	if err != nil {
		t.Fatalf("GetChannelConfig: %v", err)
	}
	if channel.Enabled || channel.ManualPriority != 4 || channel.MaxConcurrency != 8 || channel.CostCNYPerOfficialUSD == nil || *channel.CostCNYPerOfficialUSD != cost || channel.ProbeModel != "gpt-4.1-mini" || channel.ProbePrompt != "reply only READY" || !channel.ProbeAsClaudeCode || channel.ClientType != "claude_code" {
		t.Fatalf("channel config = %+v", channel)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

// policyCaptureArg 让用例能读到实际写进 policy 列的 JSON 文本，用来验证
// "调度口味"覆盖是真的被序列化进去了，而不是被 `||` 合并更新悄悄吃掉。
type policyCaptureArg struct{ captured *string }

func (a policyCaptureArg) Match(value driver.Value) bool {
	switch v := value.(type) {
	case []byte:
		*a.captured = string(v)
	case string:
		*a.captured = v
	default:
		return false
	}
	return true
}

func TestAdminStoreRoundTripsDispatchTuning(t *testing.T) {
	db, mock := newMockDB(t)
	store := NewAdminStore(db)

	premium := 0.8
	modulo := 48
	captured := ""
	mock.ExpectExec("INSERT INTO subpilot_group_configs").
		WithArgs("group-t", true, int64(7200000), int64(0), "", "smart", int64(0), "", policyCaptureArg{captured: &captured}).
		WillReturnResult(sqlmock.NewResult(1, 1))

	err := store.SaveGroupConfig(context.Background(), httpapi.GroupConfigDTO{
		GroupID:     "group-t",
		Enabled:     true,
		StickyTTLMS: 7200000,
		DispatchTuning: &httpapi.DispatchTuningDTO{
			StickyMaxRelativePremium:    &premium,
			UnobservedExplorationModulo: &modulo,
		},
	})
	if err != nil {
		t.Fatalf("SaveGroupConfig: %v", err)
	}
	if !strings.Contains(captured, `"dispatch_tuning"`) {
		t.Fatalf("policy json missing dispatch_tuning: %s", captured)
	}
	if !strings.Contains(captured, `"sticky_max_relative_premium":0.8`) || !strings.Contains(captured, `"unobserved_exploration_modulo":48`) {
		t.Fatalf("policy json missing tuning values: %s", captured)
	}

	// 读回：policy 列里带 dispatch_tuning 时必须还原成结构化配置。
	mock.ExpectQuery("SELECT group_id, enabled, sticky_ttl_ms").
		WithArgs("group-t").
		WillReturnRows(sqlmock.NewRows([]string{
			"group_id", "enabled", "sticky_ttl_ms", "max_acceptable_ttft_ms", "forced_account_id", "forced_fallback", "probe_interval_seconds", "dispatch_strategy", "include_non_stream_usage", "policy", "preferred_account_id",
		}).AddRow("group-t", true, int64(7200000), 0, nil, "smart", 0, "cost_first", true,
			[]byte(`{"dispatch_strategy":"cost_first","dispatch_tuning":{"sticky_max_relative_premium":0.8,"unobserved_exploration_modulo":48}}`), ""))

	group, err := store.GetGroupConfig(context.Background(), "group-t")
	if err != nil {
		t.Fatalf("GetGroupConfig: %v", err)
	}
	if group.DispatchTuning == nil {
		t.Fatalf("dispatch_tuning not restored: %+v", group)
	}
	if group.DispatchTuning.StickyMaxRelativePremium == nil || *group.DispatchTuning.StickyMaxRelativePremium != premium {
		t.Fatalf("sticky premium = %+v", group.DispatchTuning.StickyMaxRelativePremium)
	}
	if group.DispatchTuning.UnobservedExplorationModulo == nil || *group.DispatchTuning.UnobservedExplorationModulo != modulo {
		t.Fatalf("exploration modulo = %+v", group.DispatchTuning.UnobservedExplorationModulo)
	}

	// 清空：nil 必须写成 JSON null，否则 policy 的 `||` 合并会保留旧覆盖，
	// 用户就永远改不回系统默认口味。
	cleared := ""
	mock.ExpectExec("INSERT INTO subpilot_group_configs").
		WithArgs("group-t", true, int64(7200000), int64(0), "", "smart", int64(0), "", policyCaptureArg{captured: &cleared}).
		WillReturnResult(sqlmock.NewResult(1, 1))
	if err := store.SaveGroupConfig(context.Background(), httpapi.GroupConfigDTO{
		GroupID:     "group-t",
		Enabled:     true,
		StickyTTLMS: 7200000,
	}); err != nil {
		t.Fatalf("SaveGroupConfig(clear): %v", err)
	}
	if !strings.Contains(cleared, `"dispatch_tuning":null`) {
		t.Fatalf("policy json should null out dispatch_tuning: %s", cleared)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestHealthDeduplicatesNamespacedGatewayUUIDs(t *testing.T) {
	for _, query := range []string{loadEventMetricsQuery, loadEventMetricsAllQuery} {
		q := strings.ReplaceAll(query, "ul.request_id", "request_id")
		if !strings.Contains(q, "CASE WHEN request_id ~ '^(client|local):[[:xdigit:]]{8}-[[:xdigit:]]{4}-[[:xdigit:]]{4}-[[:xdigit:]]{4}-[[:xdigit:]]{12}$'") ||
			!strings.Contains(q, "THEN right(request_id, 36)") ||
			!strings.Contains(q, "ELSE COALESCE(NULLIF(request_id, ''), 'usage:'") {
			t.Fatal("health must match gateway UUIDs once and preserve other usage IDs")
		}
	}
}

func TestEventSinkInsertsDispatchEvent(t *testing.T) {
	db, mock := newMockDB(t)
	sink := NewEventSink(db)
	occurredAt := time.Date(2026, 6, 13, 12, 1, 0, 0, time.UTC)

	mock.ExpectExec(`INSERT INTO subpilot_events.*NULLIF\(\$10::numeric, 0\)`).
		WithArgs("req-1", "group-a", "key-1", "acct-1", string(httpapi.EventFailure), 429, string(core.ErrRateLimited), 321, 222, 1.25, "", (*bool)(nil), occurredAt).
		WillReturnResult(sqlmock.NewResult(1, 1))

	err := sink.Publish(context.Background(), httpapi.DispatchEvent{
		Type:            httpapi.EventFailure,
		RequestID:       "req-1",
		APIKeyID:        "key-1",
		GroupID:         "group-a",
		AccountID:       "acct-1",
		StatusCode:      429,
		ErrorType:       core.ErrRateLimited,
		LatencyMS:       321,
		FirstTokenMS:    222,
		OfficialUSDUsed: 1.25,
		OccurredAt:      occurredAt,
	})
	if err != nil {
		t.Fatalf("Publish: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestEventSinkBackfillsOfficialUSDFromUsageLogWhenMissing(t *testing.T) {
	db, mock := newMockDB(t)
	sink := NewEventSink(db)
	occurredAt := time.Date(2026, 6, 13, 12, 1, 0, 0, time.UTC)

	mock.ExpectQuery("SELECT COALESCE\\(COALESCE\\(ul\\.total_cost, 0\\)::float8, 0\\)::float8").
		WithArgs("req-2", "acct-2").
		WillReturnRows(sqlmock.NewRows([]string{"official_usd_used"}).AddRow(0.88))
	mock.ExpectExec(`INSERT INTO subpilot_events.*NULLIF\(\$10::numeric, 0\)`).
		WithArgs("req-2", "group-a", "key-2", "acct-2", string(httpapi.EventSuccess), 0, "", 0, 0, 0.88, "", (*bool)(nil), occurredAt).
		WillReturnResult(sqlmock.NewResult(1, 1))

	err := sink.Publish(context.Background(), httpapi.DispatchEvent{
		Type:            httpapi.EventSuccess,
		RequestID:       "req-2",
		APIKeyID:        "key-2",
		GroupID:         "group-a",
		AccountID:       "acct-2",
		OfficialUSDUsed: 0,
		OccurredAt:      occurredAt,
	})
	if err != nil {
		t.Fatalf("Publish: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestDashboardGroupsExcludeDeletedGroups(t *testing.T) {
	db, mock := newMockDB(t)
	store := NewAdminStore(db)

	mock.ExpectQuery("WHERE g\\.deleted_at IS NULL").
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "name", "platform", "rate_multiplier", "auto_assign_accounts_by_rate", "auto_assign_max_rate", "enabled", "forced_account_id", "forced_fallback", "preferred_account_id", "probe_interval_seconds", "max_acceptable_ttft_ms", "sticky_ttl_ms", "dispatch_strategy", "include_non_stream_usage",
		}).AddRow("group-a", "active", "openai", 1.0, false, nil, true, "", "smart", "", 60, 2500, 86400000, "stable_first", true))

	groups, _, err := store.dashboardGroups(context.Background())
	if err != nil {
		t.Fatalf("dashboardGroups: %v", err)
	}
	if len(groups) != 1 || groups[0].ID != "group-a" {
		t.Fatalf("groups = %+v", groups)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestDashboardEventMetricsUsesUsageLogsForRealRequestCounts(t *testing.T) {
	db, mock := newMockDB(t)
	store := NewAdminStore(db)

	mock.ExpectQuery("(?s)FROM usage_logs ul.*ops_error_logs").
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{
			"group_id", "account_id", "requests_24h", "successes_24h", "degraded_successes_24h", "severe_slow_successes_24h", "failures_24h",
			"requests_today", "successes_today", "failures_today",
			"requests_5m", "successes_5m", "failures_5m", "degraded_successes_5m", "severe_slow_successes_5m",
			"requests_30m", "successes_30m", "failures_30m", "degraded_successes_30m", "severe_slow_successes_30m",
			"official_usd_24h", "official_usd_today", "p50_ttft_ms", "p90_ttft_ms",
			"auth_error", "quota_exhausted", "rate_limited", "overloaded", "timeout", "network_error",
		}).AddRow("group-a", "acct-2", 1921, 1920, 412, 7, 1, 500, 499, 1, 3, 2, 1, 1, 1, 30, 28, 2, 5, 2, 87.6016, 22.5, 13516, 24000, 0, 0, 1, 0, 0, 0))

	got, err := store.dashboardEventMetrics(context.Background())
	if err != nil {
		t.Fatalf("dashboardEventMetrics: %v", err)
	}
	key := dashboardEventMetricKey{groupID: "group-a", accountID: "acct-2"}
	metric := got[key]
	if metric.requests24h != 1921 || metric.successes24h != 1920 || metric.degradedSuccesses24h != 412 || metric.failures24h != 1 {
		t.Fatalf("request metrics = %+v", metric)
	}
	if metric.severeSlowSuccesses24h != 7 || metric.metrics5m.SevereSlowSuccesses != 1 || metric.metrics30m.SevereSlowSuccesses != 2 {
		t.Fatalf("severe slow metrics = %+v", metric)
	}
	if metric.metrics5m.Requests != 3 || metric.metrics5m.Failures != 1 || metric.metrics30m.Requests != 30 || metric.metrics30m.DegradedSuccesses != 5 {
		t.Fatalf("window metrics = 5m %+v 30m %+v", metric.metrics5m, metric.metrics30m)
	}
	if metric.officialUSD24h != 87.6016 {
		t.Fatalf("officialUSD24h = %v, want 87.6016", metric.officialUSD24h)
	}
	if metric.requestsToday != 500 || metric.successesToday != 499 || metric.failuresToday != 1 || metric.officialUSDToday != 22.5 {
		t.Fatalf("today metrics = %+v", metric)
	}
	if !metric.p50TTFTMS.Valid || metric.p50TTFTMS.Int64 != 13516 {
		t.Fatalf("p50TTFTMS = %+v", metric.p50TTFTMS)
	}
	if metric.errorTrend["rate_limited"] != 1 {
		t.Fatalf("errorTrend = %+v", metric.errorTrend)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestShanghaiDayStartUsesLocalMidnight(t *testing.T) {
	got := shanghaiDayStart(time.Date(2026, 7, 27, 18, 35, 0, 0, time.UTC))
	want := time.Date(2026, 7, 27, 16, 0, 0, 0, time.UTC)
	if !got.Equal(want) {
		t.Fatalf("shanghaiDayStart = %s, want %s", got, want)
	}
	if got.Hour() != 0 || got.Location().String() != "Asia/Shanghai" {
		t.Fatalf("shanghai local start = %s", got)
	}
}

func TestHealthMetricQueriesIgnoreClientErrors(t *testing.T) {
	for name, query := range map[string]string{
		"loadEventMetrics":        loadEventMetricsQuery,
		"loadEventMetricsAll":     loadEventMetricsAllQuery,
		"fastDispatchMetrics":     loadFastRecentDispatchMetricsAllQuery,
		"dashboardErrorDetails":   dashboardErrorDetailsQuery,
		"dashboardTimelineRecent": dashboardTimelineQuery,
		"dashboardGroupTimeline":  dashboardGroupTimelineBatchQuery,
		"dashboardRecentFailures": dashboardRecentFailuresQuery,
	} {
		t.Run(name, func(t *testing.T) {
			if !strings.Contains(query, "client_error") {
				t.Fatalf("%s query does not mention client_error", name)
			}
		})
	}
}

// TestHealthMetricQueriesExcludeClientCanceled 锁定 core.ErrClientCanceled 的不变式：
// 调用方主动取消（用户关页面、499、context canceled）只用于观测，绝不参与账号健康。
// 这条口径过去在十几处 SQL 里各写一份，漏掉 client_canceled 会把健康账号一步步
// 推向隔离，也让看板上的失败数说不清「是上游问题还是被主动取消」。
//
// 同时守住注入本身：这些查询是直接交给 Postgres 执行的，任何一个残留的
// {{...}} 占位符都会变成语法错误把整个看板打挂。
func TestHealthMetricQueriesExcludeClientCanceled(t *testing.T) {
	for name, query := range map[string]string{
		"loadEventMetrics":        loadEventMetricsQuery,
		"loadEventMetricsAll":     loadEventMetricsAllQuery,
		"fastDispatchMetrics":     loadFastRecentDispatchMetricsAllQuery,
		"dashboardErrorDetails":   dashboardErrorDetailsQuery,
		"dashboardTimelineRecent": dashboardTimelineQuery,
		"dashboardGroupTimeline":  dashboardGroupTimelineBatchQuery,
		"dashboardRecentFailures": dashboardRecentFailuresQuery,
	} {
		t.Run(name, func(t *testing.T) {
			if strings.Contains(query, "{{") {
				t.Fatalf("%s query still contains an unreplaced SQL placeholder", name)
			}
			if !strings.Contains(query, "client_canceled") {
				t.Fatalf("%s query does not exclude client_canceled from account health", name)
			}
		})
	}
}

// TestProbeRecoveryRequiresConsecutiveSuccesses 锁定「探测恢复」的解锁门槛。
//
// ProbeRecoveryReady 是解锁账号的唯一闸门，core.GradeCandidateHealth 的多数硬门槛
// 都带 `!ProbeRecoveryReady`，所以它一旦为 true 账号就会立刻回到正常池并拿到全量
// 流量。旧口径只看"最近一次探测成功"，于是探测成功率极低的账号可以靠一次偶然成功
// 重新拿到一波真实流量，形成"真实请求连续失败 → 隔离 → 偶然探测成功 → 全量回归 →
// 再次失败"的无限循环，用户侧看到的是隔一阵被选一波、然后又开始报错。
//
// 这里同时守住门槛值的单一来源：它必须经占位符注入，且不得退回"只看最近一次"。
func TestProbeRecoveryRequiresConsecutiveSuccesses(t *testing.T) {
	if probeRecoverySuccessRun < 2 {
		t.Fatalf("probeRecoverySuccessRun = %d, want >= 2 so a single lucky probe cannot unlock an account",
			probeRecoverySuccessRun)
	}
	queries := map[string][2]string{
		"loadEventMetrics":    {loadEventMetricsQueryTemplate, loadEventMetricsQuery},
		"loadEventMetricsAll": {loadEventMetricsAllQueryTemplate, loadEventMetricsAllQuery},
		"fastDispatchMetrics": {loadFastRecentDispatchMetricsAllQueryTemplate, loadFastRecentDispatchMetricsAllQuery},
	}
	for name, pair := range queries {
		t.Run(name, func(t *testing.T) {
			template, query := pair[0], pair[1]
			if !strings.Contains(template, probeRecoveryRunToken) {
				t.Fatalf("%s template must reference the shared probe recovery run placeholder", name)
			}
			if strings.Contains(query, "{{") {
				t.Fatalf("%s query still contains an unreplaced placeholder", name)
			}
			if !strings.Contains(query, ">= "+strconv.Itoa(probeRecoverySuccessRun)) {
				t.Fatalf("%s query does not apply the probe recovery run threshold %d", name, probeRecoverySuccessRun)
			}
			// 只看"最近一次探测成功"的旧解锁口径必须已经消失。
			if strings.Contains(query, "normalized_outcome = 'success' ORDER BY rn) FILTER (WHERE event_type = 'probe'))[1]") {
				t.Fatalf("%s query still unlocks recovery from a single latest probe", name)
			}
		})
	}
}

// TestDispatchHealthQueriesAreSyncSlowAware 锁定同步流量的慢请求口径：
// 慢请求阈值只允许有一处定义（常量经 SQL 占位符注入），并且非流式（sync）
// 请求的耗时不再落进统计盲区——severe_slow 同时看首字口径的 duration_ms
// 和 sync 全量耗时的 sync_duration_ms，且三个 UNION 分支必须都投影该列，
// 否则列对齐会静默错位。
func TestDispatchHealthQueriesAreSyncSlowAware(t *testing.T) {
	eventQueries := map[string][2]string{
		"loadEventMetrics":    {loadEventMetricsQueryTemplate, loadEventMetricsQuery},
		"loadEventMetricsAll": {loadEventMetricsAllQueryTemplate, loadEventMetricsAllQuery},
	}
	for name, pair := range eventQueries {
		t.Run(name, func(t *testing.T) {
			assertSlowThresholdsRendered(t, name, pair[0], pair[1])
			if got := strings.Count(pair[1], "AS sync_duration_ms"); got != 3 {
				t.Fatalf("%s query projects sync_duration_ms in %d union branches, want 3", name, got)
			}
		})
	}

	t.Run("fastDispatchMetrics", func(t *testing.T) {
		assertSlowThresholdsRendered(t, "fastDispatchMetrics", loadFastRecentDispatchMetricsAllQueryTemplate, loadFastRecentDispatchMetricsAllQuery)
		if got := strings.Count(loadFastRecentDispatchMetricsAllQuery, "AS sync_duration_ms"); got != 1 {
			t.Fatalf("fastDispatchMetrics query projects sync_duration_ms %d times, want 1", got)
		}
	})
}

func assertSlowThresholdsRendered(t *testing.T, name, template, query string) {
	t.Helper()
	if !strings.Contains(template, clientTimeoutThresholdToken) || !strings.Contains(template, syncSlowThresholdToken) {
		t.Fatalf("%s template must reference both shared threshold placeholders", name)
	}
	if strings.Contains(query, "{{") {
		t.Fatalf("%s query still contains an unreplaced threshold placeholder", name)
	}
	if strings.Contains(template, ">= 45000") {
		t.Fatalf("%s template hardcodes the client timeout threshold instead of the shared constant", name)
	}
	if !strings.Contains(query, "sync_duration_ms >= "+strconv.Itoa(syncSevereSlowThresholdMS)) {
		t.Fatalf("%s query does not apply the sync severe-slow threshold", name)
	}
	if !strings.Contains(query, "duration_ms >= "+strconv.Itoa(clientTimeoutLikeThresholdMS)) {
		t.Fatalf("%s query does not apply the shared client timeout threshold", name)
	}
	if !strings.Contains(query, "sync_duration_ms, created_at") {
		t.Fatalf("%s query does not carry sync_duration_ms through the dedupe CTE", name)
	}
}

func TestOpsHealthQueriesIgnoreWrappedModelScopedFailures(t *testing.T) {
	for name, query := range map[string]string{
		"loadEventMetrics":        loadEventMetricsQuery,
		"loadEventMetricsAll":     loadEventMetricsAllQuery,
		"dashboardErrorDetails":   dashboardErrorDetailsQuery,
		"dashboardTimelineRecent": dashboardTimelineQuery,
	} {
		t.Run(name, func(t *testing.T) {
			for _, fragment := range []string{
				"error_message",
				"upstream_error_message",
				"provider_error_code",
				"LIKE '%model%not supported%'",
				"LIKE '%no auth available%'",
				"LIKE '%model=%'",
				"context window|context_length|maximum context|input too long|too many tokens",
			} {
				if !strings.Contains(query, fragment) {
					t.Fatalf("%s query must inspect wrapped model failure detail, missing %q", name, fragment)
				}
			}
		})
	}
}

func TestDashboardErrorDetailsReturnsAllErrorTypesWithThirtyMinuteStatusCounts(t *testing.T) {
	db, mock := newMockDB(t)
	store := NewAdminStore(db)
	seenAt := time.Date(2026, 6, 19, 20, 14, 23, 0, time.UTC)

	mock.ExpectQuery("(?s)FROM ops_error_logs.*subpilot_events.*subpilot_probe_runs").
		WithArgs(sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{
			"group_id", "account_id", "status_code", "error_type", "error_message", "count_30m", "last_seen_at",
		}).
			AddRow("group-a", "acct-2", 502, "server_error", "Upstream service temporarily unavailable", 7, seenAt).
			AddRow("group-a", "acct-2", 0, "unknown_error", "unexpected EOF", 2, seenAt.Add(-time.Minute)))

	got, err := store.dashboardErrorDetails(context.Background())
	if err != nil {
		t.Fatalf("dashboardErrorDetails: %v", err)
	}
	key := dashboardEventMetricKey{groupID: "group-a", accountID: "acct-2"}
	details := got[key]
	if len(details) != 2 {
		t.Fatalf("details length = %d, want 2: %+v", len(details), details)
	}
	if details[0].StatusCode != 502 || details[0].ErrorType != "server_error" || details[0].Count30m != 7 || details[0].ErrorMessage != "Upstream service temporarily unavailable" {
		t.Fatalf("first detail = %+v", details[0])
	}
	if details[1].ErrorType != "unknown_error" || details[1].Count30m != 2 {
		t.Fatalf("second detail = %+v", details[1])
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestDashboardErrorDetailsPrefersUpstreamStatusCodeForRecoveredErrors(t *testing.T) {
	db, mock := newMockDB(t)
	store := NewAdminStore(db)
	seenAt := time.Date(2026, 6, 19, 20, 54, 52, 0, time.UTC)

	mock.ExpectQuery("(?s)FROM ops_error_logs.*subpilot_events.*subpilot_probe_runs").
		WithArgs(sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{
			"group_id", "account_id", "status_code", "error_type", "error_message", "count_30m", "last_seen_at",
		}).AddRow("group-a", "acct-2", 429, "server_error", "Recovered upstream error 429: Upstream rate limit exceeded", 5, seenAt))

	got, err := store.dashboardErrorDetails(context.Background())
	if err != nil {
		t.Fatalf("dashboardErrorDetails: %v", err)
	}
	detail := got[dashboardEventMetricKey{groupID: "group-a", accountID: "acct-2"}][0]
	if detail.StatusCode != 429 {
		t.Fatalf("StatusCode = %d, want upstream status 429 instead of recovered outer status 200", detail.StatusCode)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestDashboardErrorDetailsQueryPrefersUpstreamStatusCode(t *testing.T) {
	query := dashboardErrorDetailsQuery
	if !strings.Contains(query, "COALESCE(NULLIF(o.upstream_status_code, 0), NULLIF(o.status_code, 0), 0)::int AS status_code") {
		t.Fatalf("dashboardErrorDetailsQuery should prefer upstream_status_code over outer status_code")
	}
	if strings.Contains(query, "COALESCE(NULLIF(o.status_code, 0), NULLIF(o.upstream_status_code, 0), 0)::int AS status_code") {
		t.Fatalf("dashboardErrorDetailsQuery still prefers outer status_code over upstream_status_code")
	}
}

func TestScorePartsPenalizesDegradedSuccessRateNotRawCount(t *testing.T) {
	lowPriceLine1 := dashboardEventMetric{
		requests24h:          1678,
		successes24h:         1575,
		degradedSuccesses24h: 819,
		failures24h:          103,
	}
	lowPriceLine2 := dashboardEventMetric{
		requests24h:          495,
		successes24h:         391,
		degradedSuccesses24h: 266,
		failures24h:          104,
	}

	line1Stability := scoreParts("degraded", lowPriceLine1, 1, 0.065)[0].Value
	line2Stability := scoreParts("degraded", lowPriceLine2, 2, 0.088)[0].Value

	if line1Stability <= line2Stability {
		t.Fatalf("higher availability line should have higher stability: line1=%d line2=%d", line1Stability, line2Stability)
	}
	if line1Stability <= 0 || line2Stability <= 0 {
		t.Fatalf("degraded successes should not zero stability by raw count: line1=%d line2=%d", line1Stability, line2Stability)
	}
}

func TestDashboardTimelineCombinesAccountLevelSuccessProbeAndFailures(t *testing.T) {
	db, mock := newMockDB(t)
	store := NewAdminStore(db)
	t1 := time.Date(2026, 6, 16, 12, 1, 0, 0, time.UTC)
	t2 := t1.Add(time.Minute)
	t3 := t2.Add(time.Minute)

	mock.ExpectQuery("WITH params").
		WithArgs("acct-2", "group-a", dashboardDegradedThresholdMS).
		WillReturnRows(sqlmock.NewRows([]string{
			"source", "status", "ttft_ms", "ping_ms", "checked_at", "model", "message",
		}).
			AddRow("ops", "failed", nil, 12000, t3, nil, "upstream_error").
			AddRow("usage", "degraded", 13516, 15598, t2, nil, nil).
			AddRow("usage", "healthy", 900, 1800, t1, nil, nil))

	timeline, usageTimeline, probeTimeline, logs, latestTTFT, latestPing, err := store.dashboardTimeline(context.Background(), "acct-2", "group-a", "gpt-4.1-mini", dashboardDegradedThresholdMS)
	if err != nil {
		t.Fatalf("dashboardTimeline: %v", err)
	}
	if len(logs) != 0 {
		t.Fatalf("logs = %+v, want empty probe logs", logs)
	}
	if len(timeline) != 3 {
		t.Fatalf("timeline = %+v", timeline)
	}
	if len(usageTimeline) != 3 {
		t.Fatalf("usage timeline = %+v", usageTimeline)
	}
	if len(probeTimeline) != 0 {
		t.Fatalf("probe timeline = %+v, want empty", probeTimeline)
	}
	if timeline[0].Status != "healthy" || timeline[1].Status != "degraded" || timeline[2].Status != "failed" {
		t.Fatalf("timeline statuses = %+v", timeline)
	}
	if latestTTFT != nil || latestPing != nil {
		t.Fatalf("latestTTFT=%v latestPing=%v, want failed latest event excluded", latestTTFT, latestPing)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestDashboardTimelineQueryUsesIndexedTypedFiltersAndSourceLimits(t *testing.T) {
	query := dashboardTimelineQuery

	for _, forbidden := range []string{
		"usage_logs\n\tWHERE account_id::text",
		"usage_logs\n\tWHERE account_id::text = $1",
		"ops_error_logs\n\tWHERE account_id::text",
		"ops_error_logs\n\tWHERE account_id::text = $1",
	} {
		if strings.Contains(query, forbidden) {
			t.Fatalf("dashboard timeline query contains non-sargable cast %q", forbidden)
		}
	}
	for _, required := range []string{
		"WITH params AS",
		"usage_recent AS",
		"probe_recent AS",
		"SELECT DISTINCT ON (subpilot_probe_runs.started_at)",
		"subpilot_recent AS",
		"ops_recent AS",
		"usage_logs.account_id = params.account_id_bigint",
		"ops_error_logs.account_id = params.account_id_bigint",
		"LIKE '%image%' THEN 'healthy'",
		"LIMIT 60",
	} {
		if !strings.Contains(query, required) {
			t.Fatalf("dashboard timeline query missing %q", required)
		}
	}
	for _, groupFilter := range []string{
		"usage_logs.group_id = params.group_id_bigint",
		"subpilot_probe_runs.group_id = params.group_id_text",
		"subpilot_events.group_id = params.group_id_text",
		"ops_error_logs.group_id = params.group_id_bigint",
	} {
		if strings.Contains(query, groupFilter) {
			t.Fatalf("dashboard account timeline should not be split by group: %q", groupFilter)
		}
	}
}

func TestDashboardGroupTimelineAccountsIncludePausedButExcludeDeleted(t *testing.T) {
	for _, query := range []string{dashboardGroupTimelineAccountsQuery, dashboardGroupTimelineBatchQuery} {
		for _, required := range []string{"ag.group_id = params.group_id_bigint", "a.deleted_at IS NULL", "g.deleted_at IS NULL"} {
			if !strings.Contains(query, required) {
				t.Errorf("timeline query missing %q", required)
			}
		}
		for _, excluded := range []string{"a.schedulable", "a.status", "cfg.enabled"} {
			if strings.Contains(query, excluded) {
				t.Errorf("timeline query must not exclude paused accounts via %q", excluded)
			}
		}
	}
	if !strings.Contains(dashboardAccountsQuery, "AND a.deleted_at IS NULL") {
		t.Fatalf("dashboard account query must exclude soft-deleted accounts: %s", dashboardAccountsQuery)
	}
}

func TestDashboardDispatchCandidateUsesGroupNativePrioritySeparatelyFromManualPriority(t *testing.T) {
	row := dashboardChannelRow{
		accountID:        "acct-priority",
		platform:         "openai",
		status:           "active",
		schedulable:      true,
		priority:         100,
		groupPriority:    3,
		hasGroupPriority: true,
		concurrency:      2,
		channelEnabled:   true,
		manualPriority:   7,
		maxConcurrency:   2,
	}

	candidate := dashboardDispatchCandidate(row, eventMetric{}, 0.05)

	if candidate.NativePriority != 3 || candidate.ManualPriority != 7 {
		t.Fatalf("candidate priorities = native %d manual %d, want group native 3 and manual 7", candidate.NativePriority, candidate.ManualPriority)
	}
}

func TestDashboardTimelineUsesGroupTTFTThresholdForUsageAndProbeSuccess(t *testing.T) {
	db, mock := newMockDB(t)
	store := NewAdminStore(db)
	now := time.Date(2026, 6, 20, 12, 0, 0, 0, time.UTC)

	mock.ExpectQuery("degraded_threshold_ms").
		WithArgs("acct-2", "group-a", 5000).
		WillReturnRows(sqlmock.NewRows([]string{
			"source", "status", "ttft_ms", "ping_ms", "checked_at", "model", "message",
		}).
			AddRow("probe", "degraded", nil, 5200, now.Add(time.Minute), "gpt-5.4-mini", nil).
			AddRow("usage", "degraded", 5100, 5300, now, nil, nil))

	timeline, usageTimeline, probeTimeline, _, _, _, err := store.dashboardTimeline(context.Background(), "acct-2", "group-a", "gpt-5.4-mini", 5000)
	if err != nil {
		t.Fatalf("dashboardTimeline: %v", err)
	}
	if len(timeline) != 2 || timeline[0].Status != "degraded" || timeline[1].Status != "degraded" {
		t.Fatalf("timeline = %+v", timeline)
	}
	if len(usageTimeline) != 1 || usageTimeline[0].Status != "degraded" {
		t.Fatalf("usage timeline = %+v", usageTimeline)
	}
	if len(probeTimeline) != 1 || probeTimeline[0].Status != "degraded" {
		t.Fatalf("probe timeline = %+v", probeTimeline)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestDashboardTimelineDoesNotBackfillLatestTTFTFromOlderEvents(t *testing.T) {
	db, mock := newMockDB(t)
	store := NewAdminStore(db)
	t1 := time.Date(2026, 6, 17, 4, 28, 0, 0, time.UTC)
	t2 := t1.Add(time.Minute)

	mock.ExpectQuery("WITH params").
		WithArgs("acct-2", "group-a", dashboardDegradedThresholdMS).
		WillReturnRows(sqlmock.NewRows([]string{
			"source", "status", "ttft_ms", "ping_ms", "checked_at", "model", "message",
		}).
			AddRow("usage", "healthy", nil, 5121, t2, nil, nil).
			AddRow("usage", "healthy", 3528, 12484, t1, nil, nil))

	timeline, _, _, _, latestTTFT, latestPing, err := store.dashboardTimeline(context.Background(), "acct-2", "group-a", "gpt-4.1-mini", dashboardDegradedThresholdMS)
	if err != nil {
		t.Fatalf("dashboardTimeline: %v", err)
	}
	if len(timeline) != 2 {
		t.Fatalf("timeline = %+v", timeline)
	}
	if latestTTFT != nil {
		t.Fatalf("latestTTFT=%v, want nil because newest event did not collect first token", latestTTFT)
	}
	if latestPing == nil || *latestPing != 5121 {
		t.Fatalf("latestPing=%v, want 5121 from newest event", latestPing)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestDashboardTimelineSplitsUsageAndProbeSources(t *testing.T) {
	db, mock := newMockDB(t)
	store := NewAdminStore(db)
	t1 := time.Date(2026, 6, 17, 8, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Minute)
	t3 := t2.Add(time.Minute)

	mock.ExpectQuery("WITH params").
		WithArgs("acct-2", "group-a", dashboardDegradedThresholdMS).
		WillReturnRows(sqlmock.NewRows([]string{
			"source", "status", "ttft_ms", "ping_ms", "checked_at", "model", "message",
		}).
			AddRow("probe", "failed", nil, 31, t3, "gpt-4.1-mini", "overloaded").
			AddRow("subpilot", "failed", nil, 1200, t2, nil, "timeout").
			AddRow("usage", "healthy", 800, 1300, t1, nil, nil))

	combined, usageTimeline, probeTimeline, logs, _, _, err := store.dashboardTimeline(context.Background(), "acct-2", "group-a", "gpt-4.1-mini", dashboardDegradedThresholdMS)
	if err != nil {
		t.Fatalf("dashboardTimeline: %v", err)
	}
	if len(combined) != 3 {
		t.Fatalf("combined timeline = %+v", combined)
	}
	if len(usageTimeline) != 2 || usageTimeline[0].Status != "healthy" || usageTimeline[1].Status != "failed" {
		t.Fatalf("usage timeline = %+v", usageTimeline)
	}
	if len(probeTimeline) != 1 || probeTimeline[0].Status != "failed" {
		t.Fatalf("probe timeline = %+v", probeTimeline)
	}
	if len(logs) != 1 || logs[0].Message != "overloaded" {
		t.Fatalf("probe logs = %+v", logs)
	}
	if logs[0].Model != "gpt-4.1-mini" {
		t.Fatalf("probe log model = %q, want gpt-4.1-mini", logs[0].Model)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestDashboardTimelineBackfillsProbeTTFTFromLatency(t *testing.T) {
	db, mock := newMockDB(t)
	store := NewAdminStore(db)
	t1 := time.Date(2026, 6, 17, 9, 0, 0, 0, time.UTC)

	mock.ExpectQuery("WITH params").
		WithArgs("acct-2", "group-a", dashboardDegradedThresholdMS).
		WillReturnRows(sqlmock.NewRows([]string{
			"source", "status", "ttft_ms", "ping_ms", "checked_at", "model", "message",
		}).
			AddRow("probe", "healthy", nil, 2150, t1, "gpt-5.4-mini", nil))

	timeline, _, probeTimeline, _, latestTTFT, latestPing, err := store.dashboardTimeline(context.Background(), "acct-2", "group-a", "gpt-5.4-mini", dashboardDegradedThresholdMS)
	if err != nil {
		t.Fatalf("dashboardTimeline: %v", err)
	}
	if len(timeline) != 1 || len(probeTimeline) != 1 {
		t.Fatalf("timeline=%+v probeTimeline=%+v", timeline, probeTimeline)
	}
	if latestTTFT == nil || *latestTTFT != 2150 {
		t.Fatalf("latestTTFT=%v, want 2150 from probe latency", latestTTFT)
	}
	if latestPing == nil || *latestPing != 2150 {
		t.Fatalf("latestPing=%v, want 2150", latestPing)
	}
	if probeTimeline[0].TTFTMS == nil || *probeTimeline[0].TTFTMS != 2150 {
		t.Fatalf("probeTimeline=%+v, want TTFT from latency", probeTimeline)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestDashboardTimelineKeepsImageLatencyOutOfTTFT(t *testing.T) {
	db, mock := newMockDB(t)
	store := NewAdminStore(db)
	now := time.Date(2026, 8, 16, 5, 22, 0, 0, time.UTC)

	mock.ExpectQuery("WITH params").
		WithArgs("884", "36", dashboardDegradedThresholdMS).
		WillReturnRows(sqlmock.NewRows([]string{
			"source", "status", "ttft_ms", "ping_ms", "checked_at", "model", "message",
		}).AddRow("probe", "healthy", 33183, 33183, now, "gemini-3-pro-image-preview", nil))

	_, _, probeTimeline, logs, latestTTFT, latestPing, err := store.dashboardTimeline(
		context.Background(), "884", "36", "gemini-3-pro-image-preview", dashboardDegradedThresholdMS,
	)
	if err != nil {
		t.Fatalf("dashboardTimeline: %v", err)
	}
	if len(probeTimeline) != 1 || probeTimeline[0].Status != "healthy" || probeTimeline[0].TTFTMS != nil {
		t.Fatalf("probeTimeline=%+v, want healthy image generation without text TTFT", probeTimeline)
	}
	if probeTimeline[0].PingMS == nil || *probeTimeline[0].PingMS != 33183 {
		t.Fatalf("probeTimeline=%+v, want generation latency 33183ms", probeTimeline)
	}
	if latestTTFT != nil || latestPing == nil || *latestPing != 33183 {
		t.Fatalf("latestTTFT=%v latestPing=%v, want only image generation latency", latestTTFT, latestPing)
	}
	if len(logs) != 1 || logs[0].LatencyMS == nil || *logs[0].LatencyMS != 33183 {
		t.Fatalf("logs=%+v, image probe log must retain generation latency", logs)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestDashboardTimelineDoesNotShowFailedProbeLatencyAsCardLatency(t *testing.T) {
	db, mock := newMockDB(t)
	store := NewAdminStore(db)
	now := time.Date(2026, 7, 16, 3, 0, 0, 0, time.UTC)

	mock.ExpectQuery("WITH params").
		WithArgs("acct-2", "group-a", dashboardDegradedThresholdMS).
		WillReturnRows(sqlmock.NewRows([]string{
			"source", "status", "ttft_ms", "ping_ms", "checked_at", "model", "message",
		}).
			AddRow("probe", "failed", 26, 26, now, "gpt-5.4-mini", "auth_error").
			AddRow("usage", "healthy", 900, 1200, now.Add(-time.Minute), nil, nil))

	_, _, probeTimeline, _, latestTTFT, latestPing, err := store.dashboardTimeline(context.Background(), "acct-2", "group-a", "gpt-5.4-mini", dashboardDegradedThresholdMS)
	if err != nil {
		t.Fatalf("dashboardTimeline: %v", err)
	}
	if len(probeTimeline) != 1 || probeTimeline[0].Status != "failed" {
		t.Fatalf("probe timeline = %+v", probeTimeline)
	}
	if latestTTFT != nil || latestPing != nil {
		t.Fatalf("latestTTFT=%v latestPing=%v, want failed probe latency hidden", latestTTFT, latestPing)
	}
}

func TestDashboardTimelineBestEffortStopsAfterTimeout(t *testing.T) {
	db, mock := newMockDB(t)
	store := NewAdminStore(db)

	mock.ExpectQuery("WITH params").
		WithArgs("acct-slow", "group-a", dashboardDegradedThresholdMS).
		WillDelayFor(dashboardTimelineQueryTimeout + 50*time.Millisecond).
		WillReturnRows(sqlmock.NewRows([]string{
			"source", "status", "ttft_ms", "ping_ms", "checked_at", "model", "message",
		}))

	timeline, usageTimeline, probeTimeline, logs, latestTTFT, latestPing, loaded, err := store.dashboardTimelineBestEffort(
		context.Background(),
		"acct-slow",
		"group-a",
		"gpt-5.4-mini",
		dashboardDegradedThresholdMS,
	)
	if err != nil {
		t.Fatalf("dashboardTimelineBestEffort: %v", err)
	}
	if loaded {
		t.Fatal("loaded = true, want timeout fallback")
	}
	if timeline != nil || usageTimeline != nil || probeTimeline != nil || logs != nil || latestTTFT != nil || latestPing != nil {
		t.Fatalf("timeout fallback returned data: timeline=%v usage=%v probe=%v logs=%v ttft=%v ping=%v", timeline, usageTimeline, probeTimeline, logs, latestTTFT, latestPing)
	}
}

func TestDashboardTimelineBestEffortCachesSuccessfulResult(t *testing.T) {
	db, mock := newMockDB(t)
	store := NewAdminStore(db)
	checkedAt := time.Date(2026, 7, 20, 12, 0, 0, 0, time.UTC)

	mock.ExpectQuery("WITH params").
		WithArgs("acct-cache", "group-a", dashboardDegradedThresholdMS).
		WillReturnRows(sqlmock.NewRows([]string{
			"source", "status", "ttft_ms", "ping_ms", "checked_at", "model", "message",
		}).AddRow("usage", "healthy", 120, 300, checkedAt, "gpt-5.4-mini", ""))

	for i := 0; i < 2; i++ {
		timeline, _, _, _, _, _, loaded, err := store.dashboardTimelineBestEffort(
			context.Background(), "acct-cache", "group-a", "gpt-5.4-mini", dashboardDegradedThresholdMS,
		)
		if err != nil || !loaded || len(timeline) != 1 {
			t.Fatalf("call %d: loaded=%v timeline=%v err=%v", i+1, loaded, timeline, err)
		}
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestDashboardGroupTimelinesLoadsAndCachesSelectedGroupDetails(t *testing.T) {
	db, mock := newMockDB(t)
	store := NewAdminStore(db)
	checkedAt := time.Date(2026, 7, 21, 12, 0, 0, 0, time.UTC)

	mock.ExpectQuery("FROM account_groups ag").
		WithArgs("13").
		WillReturnRows(sqlmock.NewRows([]string{"account_id", "platform", "probe_model", "threshold"}).
			AddRow("791", "openai", "", 5000))
	mock.ExpectQuery("WITH params AS MATERIALIZED").
		WithArgs("13").
		WillReturnRows(sqlmock.NewRows([]string{
			"account_id", "source", "status", "ttft_ms", "ping_ms", "checked_at", "model", "message",
		}).AddRow("791", "usage", "healthy", 1200, 1800, checkedAt, nil, nil))
	mock.ExpectQuery("FROM account_groups ag").
		WithArgs("13").
		WillReturnRows(sqlmock.NewRows([]string{"account_id", "platform", "probe_model", "threshold"}).
			AddRow("791", "openai", "", 5000))

	for call := 1; call <= 2; call++ {
		got, err := store.DashboardGroupTimelines(context.Background(), "13")
		if err != nil {
			t.Fatalf("call %d: DashboardGroupTimelines: %v", call, err)
		}
		if got.GroupID != "13" || len(got.Channels) != 1 {
			t.Fatalf("call %d: result = %+v", call, got)
		}
		detail := got.Channels[0]
		if detail.AccountID != "791" || !detail.Loaded || len(detail.UsageTimeline) != 1 || detail.TTFTMS == nil || *detail.TTFTMS != 1200 || detail.PingMS == nil || *detail.PingMS != 1800 {
			t.Fatalf("call %d: detail = %+v", call, detail)
		}
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestDashboardTimelinesInvalidateAllGroupsAndSplitRealAndProbeHistory(t *testing.T) {
	db, mock := newMockDB(t)
	store := NewAdminStore(db)
	checkedAt := time.Now().UTC()
	load := func(groupID string, afterProbe bool) {
		t.Helper()
		mock.ExpectQuery("FROM account_groups ag").WithArgs(groupID).
			WillReturnRows(sqlmock.NewRows([]string{"account_id", "platform", "probe_model", "threshold"}).
				AddRow("791", "openai", "gpt-5", 5000))
		rows := sqlmock.NewRows([]string{"account_id", "source", "status", "ttft_ms", "ping_ms", "checked_at", "model", "message"})
		if afterProbe {
			rows.AddRow("791", "probe", "failed", nil, 300, checkedAt, "gpt-5", "timeout")
		}
		rows.AddRow("791", "usage", "healthy", 1200, 1800, checkedAt.Add(-time.Minute), nil, nil).
			AddRow("791", "subpilot", "failed", nil, 240, checkedAt.Add(-2*time.Minute), nil, "timeout").
			AddRow("791", "probe", "healthy", 700, 900, checkedAt.Add(-3*time.Minute), "gpt-5", nil)
		mock.ExpectQuery("WITH params AS MATERIALIZED").WithArgs(groupID).WillReturnRows(rows)
		got, err := store.DashboardGroupTimelines(context.Background(), groupID)
		if err != nil || len(got.Channels) != 1 || !got.Channels[0].Loaded {
			t.Fatalf("group %s: got %+v, err=%v", groupID, got, err)
		}
		d := got.Channels[0]
		if len(d.UsageTimeline) != 2 || d.UsageTimeline[0].Status != "failed" || d.UsageTimeline[1].Status != "healthy" {
			t.Fatalf("group %s real history: %+v", groupID, d.UsageTimeline)
		}
		if len(d.ProbeTimeline) == 0 || d.ProbeTimeline[0].Status != "healthy" ||
			(afterProbe && (len(d.ProbeTimeline) != 2 || d.ProbeTimeline[1].Status != "failed")) ||
			(!afterProbe && len(d.ProbeTimeline) != 1) {
			t.Fatalf("group %s probe history: %+v", groupID, d.ProbeTimeline)
		}
	}
	load("13", false)
	load("14", false)
	other := dashboardTimelineCacheKey(dashboardTimelineAccount{accountID: "7910"}, "13")
	store.timelineCache[other] = dashboardTimelineCacheEntry{}
	store.InvalidateAccountTimelines("791")
	if _, ok := store.timelineCache[other]; !ok {
		t.Fatal("unexpected eviction of another account")
	}
	load("13", true)
	load("14", true)
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// Match runs after cache lookup, while the SQL read is still in flight.
type invalidateTimelineDuringRead struct{ store *AdminStore }

func (arg invalidateTimelineDuringRead) Match(value driver.Value) bool {
	arg.store.InvalidateAccountTimelines("791")
	return value == "13"
}

func TestDashboardTimelineInvalidationPreventsStaleRefill(t *testing.T) {
	db, mock := newMockDB(t)
	store := NewAdminStore(db)
	mock.ExpectQuery("FROM account_groups ag").WithArgs("13").
		WillReturnRows(sqlmock.NewRows([]string{"account_id", "platform", "probe_model", "threshold"}).
			AddRow("791", "openai", "gpt-5", 5000))
	mock.ExpectQuery("WITH params AS MATERIALIZED").WithArgs(invalidateTimelineDuringRead{store}).
		WillReturnRows(sqlmock.NewRows([]string{"account_id", "source", "status", "ttft_ms", "ping_ms", "checked_at", "model", "message"}))
	if got, err := store.DashboardGroupTimelines(context.Background(), "13"); err != nil || len(got.Channels) != 1 || !got.Channels[0].Loaded {
		t.Fatalf("group query got %+v, err=%v", got, err)
	}
	if len(store.timelineCache) != 0 {
		t.Fatal("group read refilled stale cache")
	}
	mock.ExpectQuery("WITH params").WithArgs("791", invalidateTimelineDuringRead{store}, 5000).
		WillReturnRows(sqlmock.NewRows([]string{"source", "status", "ttft_ms", "ping_ms", "checked_at", "model", "message"}))
	if _, _, _, _, _, _, err := store.dashboardTimelineCached(context.Background(), "791", "13", "gpt-5", 5000); err != nil {
		t.Fatal(err)
	}
	if len(store.timelineCache) != 0 {
		t.Fatal("single read refilled stale cache")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestDashboardGroupTimelinesReturnsStableDetailsWhenBatchFails(t *testing.T) {
	db, mock := newMockDB(t)
	store := NewAdminStore(db)

	mock.ExpectQuery("FROM account_groups ag").
		WithArgs("13").
		WillReturnRows(sqlmock.NewRows([]string{"account_id", "platform", "probe_model", "threshold"}).
			AddRow("791", "openai", "gpt-5.4-mini", 2500).
			AddRow("792", "openai", "gpt-5.4-mini", 2500))
	mock.ExpectQuery("WITH params AS MATERIALIZED").
		WithArgs("13").
		WillReturnError(errors.New("temporary timeline query failure"))

	got, err := store.DashboardGroupTimelines(context.Background(), "13")
	if err != nil {
		t.Fatalf("DashboardGroupTimelines: %v", err)
	}
	if len(got.Channels) != 2 || got.Channels[0].Loaded || got.Channels[1].Loaded {
		t.Fatalf("failed batch details = %+v", got.Channels)
	}
	if got.Channels[0].Timeline == nil || got.Channels[1].Timeline == nil {
		t.Fatalf("detail arrays must remain stable: %+v", got.Channels)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestDashboardTimelineKeepsSixtyRowsPerSource(t *testing.T) {
	db, mock := newMockDB(t)
	store := NewAdminStore(db)
	base := time.Date(2026, 6, 17, 8, 0, 0, 0, time.UTC)

	rows := sqlmock.NewRows([]string{
		"source", "status", "ttft_ms", "ping_ms", "checked_at", "model", "message",
	})
	for i := 0; i < 70; i++ {
		rows.AddRow("usage", "healthy", 800+i, 1300+i, base.Add(time.Duration(140-i)*time.Second), nil, nil)
	}
	for i := 0; i < 70; i++ {
		rows.AddRow("probe", "failed", nil, 300+i, base.Add(time.Duration(70-i)*time.Second), "gpt-4.1-mini", "overloaded")
	}
	mock.ExpectQuery("WITH params").
		WithArgs("acct-2", "group-a", dashboardDegradedThresholdMS).
		WillReturnRows(rows)

	combined, usageTimeline, probeTimeline, logs, _, _, err := store.dashboardTimeline(context.Background(), "acct-2", "group-a", "gpt-4.1-mini", dashboardDegradedThresholdMS)
	if err != nil {
		t.Fatalf("dashboardTimeline: %v", err)
	}
	if len(combined) != 60 {
		t.Fatalf("combined len = %d, want 60", len(combined))
	}
	if len(usageTimeline) != 60 {
		t.Fatalf("usage timeline len = %d, want 60", len(usageTimeline))
	}
	if len(probeTimeline) != 60 {
		t.Fatalf("probe timeline len = %d, want 60", len(probeTimeline))
	}
	if len(logs) != 3 {
		t.Fatalf("probe logs len = %d, want 3", len(logs))
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestDashboardCardTTFTUsesMetricFallbackOnlyWhenTimelineEmpty(t *testing.T) {
	latest := 4321
	metric := dashboardEventMetric{p50TTFTMS: sql.NullInt64{Int64: 9876, Valid: true}}

	if got := dashboardCardTTFT(&latest, true, metric); got == nil || *got != 4321 {
		t.Fatalf("dashboardCardTTFT with latest = %v, want 4321", got)
	}
	if got := dashboardCardTTFT(nil, true, metric); got != nil {
		t.Fatalf("dashboardCardTTFT with fresh timeline missing TTFT = %v, want nil", got)
	}
	if got := dashboardCardTTFT(nil, false, metric); got == nil || *got != 9876 {
		t.Fatalf("dashboardCardTTFT without timeline = %v, want p50 fallback 9876", got)
	}
}

func TestAdminStoreDashboardSummaryReadsChannelAndFailureCounts(t *testing.T) {
	db, mock := newMockDB(t)
	store := NewAdminStore(db)

	mock.ExpectQuery("COUNT\\(\\*\\)::int AS total_channels").
		WillReturnRows(sqlmock.NewRows([]string{"total_channels", "healthy_channels", "disabled_channels"}).
			AddRow(5, 3, 2))
	mock.ExpectQuery("FROM subpilot_events").
		WithArgs(sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(4))

	got, err := store.DashboardSummary(context.Background())
	if err != nil {
		t.Fatalf("DashboardSummary: %v", err)
	}
	if got.TotalChannels != 5 || got.HealthyChannels != 3 || got.DisabledChannels != 2 || got.RecentFailures != 4 {
		t.Fatalf("summary = %+v", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestAdminStoreDashboardDataBuildsGroupsChannelsAndTimeline(t *testing.T) {
	db, mock := newMockDB(t)
	store := NewAdminStore(db)

	mock.ExpectQuery("FROM subpilot_runtime_settings").
		WillReturnRows(runtimeConfigRows("true", "false", "120", "0", "7"))
	mock.ExpectQuery("FROM groups g").
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "name", "platform", "rate_multiplier", "auto_assign_accounts_by_rate", "auto_assign_max_rate", "enabled", "forced_account_id", "forced_fallback", "preferred_account_id", "probe_interval_seconds", "max_acceptable_ttft_ms", "sticky_ttl_ms", "dispatch_strategy", "include_non_stream_usage",
		}).AddRow("group-a", "GPT PLUS", "openai", 1.0, false, nil, true, "", "smart", "", 60, 2500, 86400000, "stable_first", true))
	mock.ExpectQuery("FROM accounts a").
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "name", "platform", "status", "schedulable", "priority", "concurrency", "rate_multiplier",
			"group_id", "group_name", "channel_enabled", "manual_priority", "max_concurrency", "cost_cny_per_official_usd", "probe_interval_seconds", "probe_model", "probe_prompt", "probe_as_claude_code", "credentials",
		}).
			AddRow("acct-1", "primary", "openai", "active", true, 10, 4, 1.0, "group-a", "GPT PLUS", true, 7, 9, 0.72, 45, "gpt-4.1-mini", "ready", false, `{"models":["gpt-5.4-mini","gpt-5.5-mini"]}`).
			AddRow("acct-2", "secondary", "openai", "active", true, 8, 4, 1.0, "group-a", "GPT PLUS", true, 5, 8, 0.36, 45, nil, "", false, `{}`))
	mock.ExpectQuery("(?s)FROM usage_logs ul.*FULL OUTER JOIN failure_metrics").
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{
			"group_id", "account_id", "requests_24h", "successes_24h", "degraded_successes_24h", "severe_slow_successes_24h", "failures_24h",
			"requests_today", "successes_today", "failures_today",
			"requests_5m", "successes_5m", "failures_5m", "degraded_successes_5m", "severe_slow_successes_5m",
			"requests_30m", "successes_30m", "failures_30m", "degraded_successes_30m", "severe_slow_successes_30m",
			"official_usd_24h", "official_usd_today", "p50_ttft_ms", "p90_ttft_ms",
			"auth_error", "quota_exhausted", "rate_limited", "overloaded", "timeout", "network_error",
		}).
			AddRow("group-a", "acct-1", 12, 11, 0, 0, 1, 6, 5, 1, 2, 2, 0, 0, 0, 6, 5, 1, 0, 0, 3.5, 2.0, 321, 654, 0, 0, 1, 0, 0, 0).
			AddRow("group-a", "acct-2", 8, 8, 0, 0, 0, 4, 4, 0, 1, 1, 0, 0, 0, 4, 4, 0, 0, 0, 1.5, 1.0, 280, 410, 0, 0, 0, 0, 0, 0))
	expectDashboardErrorDetails(mock)
	expectDispatchEventMetrics(mock,
		[]any{"group-a", "acct-1", 100, 90, 10, 2, 2, 0, 0, 0, 6, 5, 1, 0, 0, 0, 0, 321, 654, 0, 0, nil, time.Date(2026, 6, 13, 12, 0, 0, 0, time.UTC)},
		[]any{"group-a", "acct-2", 8, 8, 0, 1, 1, 0, 0, 0, 4, 4, 0, 0, 0, 0, 0, 280, 410, 0, 0, nil, time.Date(2026, 6, 13, 12, 0, 0, 0, time.UTC)},
	)
	// 历史加权成本查询（按事件时间匹配历史价格）。本例历史价与当前价一致（0.72/0.36）。
	mock.ExpectQuery("FROM usage_logs ul").
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{
			"group_id", "account_id", "official_usd", "weighted_spend_cny", "official_usd_today", "weighted_spend_cny_today",
		}).
			AddRow("group-a", "acct-1", 3.5, 3.5*0.72, 2.0, 2.0*0.72).
			AddRow("group-a", "acct-2", 1.5, 1.5*0.36, 1.0, 1.0*0.36))
	got, err := store.DashboardData(context.Background())
	if err != nil {
		t.Fatalf("DashboardData: %v", err)
	}
	if len(got.Groups) != 1 || got.Groups[0].ID != "group-a" || got.Groups[0].Mode != "smart" {
		t.Fatalf("groups = %+v", got.Groups)
	}
	if !got.Runtime.DispatchEnabled || got.Runtime.ProbeIntervalSeconds != 120 {
		t.Fatalf("runtime = %+v", got.Runtime)
	}
	encodedGroup, err := json.Marshal(got.Groups[0])
	if err != nil {
		t.Fatalf("marshal group: %v", err)
	}
	var groupMetrics map[string]any
	if err := json.Unmarshal(encodedGroup, &groupMetrics); err != nil {
		t.Fatalf("unmarshal group metrics: %v", err)
	}
	assertFloat(t, numberField(t, groupMetrics, "officialUsd24h"), 5.0)
	assertFloat(t, numberField(t, groupMetrics, "spendCny24h"), 3.06)
	assertFloat(t, numberField(t, groupMetrics, "compositeCost24h"), 0.612)
	if len(got.Providers) != 1 || got.Providers[0] != "openai" {
		t.Fatalf("providers = %+v", got.Providers)
	}
	if len(got.Channels) != 2 {
		t.Fatalf("channels len = %d, want 2", len(got.Channels))
	}
	channel := got.Channels[0]
	if channel.ID != "acct-1" || channel.Group.ID != "group-a" || channel.Request24h != 12 || channel.OfficialUSD24h != 3.5 || channel.CostCNYPerUSD != 0.72 {
		t.Fatalf("channel = %+v", channel)
	}
	if !reflect.DeepEqual(channel.AvailableModels, []string{"gpt-5.4-mini", "gpt-5.5-mini"}) {
		t.Fatalf("available models = %+v", channel.AvailableModels)
	}
	if got.Channels[1].ProbeModel != "gpt-5.4-mini" {
		t.Fatalf("default openai probe model = %q, want gpt-5.4-mini", got.Channels[1].ProbeModel)
	}
	assertFloat(t, channel.Availability7d, 91.6667)
	if channel.DispatchScore == nil {
		t.Fatalf("dispatch score is nil")
	}
	if channel.DispatchScore.Total == 0 {
		t.Fatalf("dispatch total score should be populated: %+v", channel.DispatchScore)
	}
	if channel.DispatchScore.Components.Stability == 0 || channel.DispatchScore.Components.Latency == 0 || channel.DispatchScore.Components.CostPenalty >= 0 {
		t.Fatalf("dispatch score components not populated from scheduler logic: %+v", channel.DispatchScore.Components)
	}
	if len(channel.HealthWindows) != 4 {
		t.Fatalf("health windows len = %d, want 4: %+v", len(channel.HealthWindows), channel.HealthWindows)
	}
	if channel.HealthWindows[0].Window != "5m" || channel.HealthWindows[0].Requests != 2 || channel.HealthWindows[0].Failures != 0 || channel.HealthWindows[0].SuccessRate != 100 || channel.HealthWindows[0].SevereSlowCount != 0 {
		t.Fatalf("5m health window = %+v", channel.HealthWindows[0])
	}
	if channel.HealthWindows[2].Window != "1h" {
		t.Fatalf("1h health window = %+v", channel.HealthWindows[2])
	}
	if channel.HealthWindows[3].Window != "24h" || channel.HealthWindows[3].Requests != 12 || channel.HealthWindows[3].Failures != 1 || channel.HealthWindows[3].SuccessRate != 91.67 || channel.HealthWindows[3].SevereSlowCount != 0 {
		t.Fatalf("24h health window = %+v", channel.HealthWindows[3])
	}
	if channel.TTFTMS == nil || *channel.TTFTMS != 321 || channel.PingMS != nil {
		t.Fatalf("latency = ttft %v ping %v", channel.TTFTMS, channel.PingMS)
	}
	if channel.Timeline == nil || channel.UsageTimeline == nil || channel.ProbeTimeline == nil || channel.ProbeLogs == nil {
		t.Fatalf("summary detail arrays must be empty arrays: %+v", channel)
	}
	if len(channel.Timeline) != 0 || len(channel.UsageTimeline) != 0 || len(channel.ProbeTimeline) != 0 || len(channel.ProbeLogs) != 0 {
		t.Fatalf("summary should not include timeline details: %+v", channel)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestAdminStoreDashboardDataFallsBackWhenDispatchMetricsTimeout(t *testing.T) {
	db, mock := newMockDB(t)
	store := NewAdminStore(db)

	mock.ExpectQuery("FROM subpilot_runtime_settings").
		WillReturnRows(runtimeConfigRows("true", "true", "60", "0", "1"))
	mock.ExpectQuery("FROM groups g").
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "name", "platform", "rate_multiplier", "auto_assign_accounts_by_rate", "auto_assign_max_rate", "enabled", "forced_account_id", "forced_fallback", "preferred_account_id", "probe_interval_seconds", "max_acceptable_ttft_ms", "sticky_ttl_ms", "dispatch_strategy", "include_non_stream_usage",
		}).AddRow("group-a", "GPT PLUS", "openai", 1.0, false, nil, true, "", "smart", "", 60, 2500, 86400000, "stable_first", true))
	mock.ExpectQuery("FROM accounts a").
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "name", "platform", "status", "schedulable", "priority", "concurrency", "rate_multiplier",
			"group_id", "group_name", "channel_enabled", "manual_priority", "max_concurrency", "cost_cny_per_official_usd", "probe_interval_seconds", "probe_model", "probe_prompt", "probe_as_claude_code", "credentials",
		}).AddRow("acct-1", "primary", "openai", "active", true, 10, 4, 1.0, "group-a", "GPT PLUS", true, 7, 9, 0.72, 45, "gpt-5.4-mini", "", false, `{}`))
	mock.ExpectQuery("(?s)FROM usage_logs ul.*FULL OUTER JOIN failure_metrics").
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{
			"group_id", "account_id", "requests_24h", "successes_24h", "degraded_successes_24h", "severe_slow_successes_24h", "failures_24h",
			"requests_today", "successes_today", "failures_today",
			"requests_5m", "successes_5m", "failures_5m", "degraded_successes_5m", "severe_slow_successes_5m",
			"requests_30m", "successes_30m", "failures_30m", "degraded_successes_30m", "severe_slow_successes_30m",
			"official_usd_24h", "official_usd_today", "p50_ttft_ms", "p90_ttft_ms",
			"auth_error", "quota_exhausted", "rate_limited", "overloaded", "timeout", "network_error",
		}).AddRow("group-a", "acct-1", 10, 9, 1, 0, 1, 5, 4, 1, 2, 2, 0, 0, 0, 5, 4, 1, 1, 0, 2.5, 1.25, 300, 900, 0, 0, 0, 0, 1, 0))
	expectDashboardErrorDetails(mock)
	mock.ExpectQuery("WITH raw_events").
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnError(context.DeadlineExceeded)
	mock.ExpectQuery("FROM usage_logs ul").
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"group_id", "account_id", "official_usd", "weighted_spend_cny", "official_usd_today", "weighted_spend_cny_today"}))
	got, err := store.DashboardData(context.Background())
	if err != nil {
		t.Fatalf("DashboardData should fall back when dispatch metrics timeout: %v", err)
	}
	if len(got.Channels) != 1 {
		t.Fatalf("channels len = %d, want 1", len(got.Channels))
	}
	if got.Channels[0].HealthWindows[3].Requests != 10 {
		t.Fatalf("fallback health windows = %+v", got.Channels[0].HealthWindows)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestDashboardAggregateMetricsFailureIsOptional(t *testing.T) {
	db, mock := newMockDB(t)
	store := NewAdminStore(db)

	mock.ExpectQuery("FROM accounts a").
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "name", "platform", "status", "schedulable", "priority", "concurrency", "rate_multiplier",
			"group_id", "group_name", "channel_enabled", "manual_priority", "max_concurrency", "cost_cny_per_official_usd", "probe_interval_seconds", "probe_model", "probe_prompt", "probe_as_claude_code", "credentials",
		}).AddRow("acct-1", "primary", "openai", "active", true, 10, 4, 1.0, "group-a", "GPT PLUS", true, 7, 9, 0.72, 45, "gpt-5.4-mini", "", false, `{}`))
	mock.ExpectQuery("(?s)FROM usage_logs ul.*FULL OUTER JOIN failure_metrics").
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnError(context.DeadlineExceeded)
	expectDashboardErrorDetails(mock)
	expectDispatchEventMetrics(mock,
		[]any{"group-a", "acct-1", 100, 90, 10, 2, 2, 0, 0, 0, 6, 5, 1, 0, 0, 0, 0, 321, 654, 0, 0, nil, time.Now()},
	)
	mock.ExpectQuery("FROM usage_logs ul").
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"group_id", "account_id", "official_usd", "weighted_spend_cny", "official_usd_today", "weighted_spend_cny_today"}))

	channels, _, _, err := store.dashboardChannels(context.Background(), map[string]httpapi.DashboardGroupDTO{
		"group-a": {ID: "group-a", Name: "GPT PLUS", MaxAcceptableTTFTMS: 2500},
	}, core.OAuthPreferencePreferHealthy)
	if err != nil {
		t.Fatalf("dashboardChannels should tolerate aggregate metrics timeout: %v", err)
	}
	if len(channels) != 1 || !channels[0].HealthDataAvailable || channels[0].DispatchHealthGrade == dashboardHealthUnknownGrade {
		t.Fatalf("health should remain available after aggregate metrics timeout: %+v", channels)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestDashboardAvailableModelsParsesCredentialModels(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want []string
	}{
		{
			name: "array models",
			raw:  `{"models":["gpt-5.4-mini","gpt-5.5-mini","gpt-5.4-mini",""]}`,
			want: []string{"gpt-5.4-mini", "gpt-5.5-mini"},
		},
		{
			name: "comma separated available_models",
			raw:  `{"available_models":"claude-sonnet-4-6, claude-haiku-4-6"}`,
			want: []string{"claude-sonnet-4-6", "claude-haiku-4-6"},
		},
		{
			name: "model mapping keys",
			raw:  `{"model_mapping":{"claude-sonnet-*":"claude-sonnet-4-6","claude-opus-4-6":"claude-opus-4-6"}}`,
			want: []string{"claude-opus-4-6", "claude-sonnet-*"},
		},
		{
			name: "invalid json",
			raw:  `not-json`,
			want: nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := dashboardAvailableModels(tc.raw)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("dashboardAvailableModels() = %#v, want %#v", got, tc.want)
			}
		})
	}
}

func TestAccountModelPatternsPrefersModelMapping(t *testing.T) {
	raw := `{"models":["claude-fable-5"],"model_mapping":{"claude-opus-4-6":"claude-opus-4-6"}}`
	want := []string{"claude-opus-4-6"}
	if got := accountModelPatterns(raw); !reflect.DeepEqual(got, want) {
		t.Fatalf("accountModelPatterns() = %#v, want %#v", got, want)
	}
}

func assertFloat(t *testing.T, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 0.0001 {
		t.Fatalf("got %.4f, want %.4f", got, want)
	}
}

func numberField(t *testing.T, data map[string]any, key string) float64 {
	t.Helper()
	value, ok := data[key].(float64)
	if !ok {
		t.Fatalf("%s = %#v, want number", key, data[key])
	}
	return value
}
