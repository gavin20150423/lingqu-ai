package sync

import (
	"context"
	"testing"

	httpapi "github.com/Wei-Shaw/sub2api/internal/pilot/http"

	"github.com/DATA-DOG/go-sqlmock"
)

// newCostStore 构造一个用 sqlmock 支撑的 AdminStore，专用于成本历史测试。
func newCostStore(t *testing.T) (*AdminStore, sqlmock.Sqlmock) {
	t.Helper()
	db, mock := newMockDB(t)
	return NewAdminStore(db), mock
}

// TestSaveChannelConfigWritesHistoryWhenCostChanges 证明价格变化时：
// 关闭旧 open-ended 历史 + 插入新 open-ended 历史。
func TestSaveChannelConfigWritesHistoryWhenCostChanges(t *testing.T) {
	store, mock := newCostStore(t)
	cost := 0.2

	mock.ExpectBegin()
	// 旧成本 0.1（与新值 0.2 不同 → costChanged=true）。
	mock.ExpectQuery("SELECT cost_cny_per_official_usd FROM subpilot_channel_configs").
		WithArgs("acct-1").
		WillReturnRows(sqlmock.NewRows([]string{"cost_cny_per_official_usd"}).AddRow(0.1))
	mock.ExpectExec("INSERT INTO subpilot_channel_configs").
		WithArgs("acct-1", true, 0, 0, cost, 0, "", "", false, "").
		WillReturnResult(sqlmock.NewResult(1, 1))
	// 关闭旧 open-ended 历史。
	mock.ExpectExec("UPDATE subpilot_channel_cost_history SET effective_to").
		WithArgs("acct-1").
		WillReturnResult(sqlmock.NewResult(0, 1))
	// 插入新 open-ended 历史。
	mock.ExpectExec("INSERT INTO subpilot_channel_cost_history").
		WithArgs("acct-1", cost).
		WillReturnResult(sqlmock.NewResult(2, 1))
	mock.ExpectCommit()

	err := store.SaveChannelConfig(context.Background(), httpapi.ChannelConfigDTO{
		AccountID:             "acct-1",
		Enabled:               true,
		CostCNYPerOfficialUSD: &cost,
	})
	if err != nil {
		t.Fatalf("SaveChannelConfig: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("expectations: %v", err)
	}
}

// TestSaveChannelConfigSkipsHistoryWhenCostUnchanged 证明价格未变化时不重复写历史。
func TestSaveChannelConfigSkipsHistoryWhenCostUnchanged(t *testing.T) {
	store, mock := newCostStore(t)
	cost := 0.5

	mock.ExpectBegin()
	mock.ExpectQuery("SELECT cost_cny_per_official_usd FROM subpilot_channel_configs").
		WithArgs("acct-1").
		WillReturnRows(sqlmock.NewRows([]string{"cost_cny_per_official_usd"}).AddRow(0.5))
	mock.ExpectExec("INSERT INTO subpilot_channel_configs").
		WithArgs("acct-1", true, 0, 0, cost, 0, "", "", false, "").
		WillReturnResult(sqlmock.NewResult(1, 1))
	// 价格未变且已有历史 → 只查 EXISTS（返回 true），不写历史。
	mock.ExpectQuery("EXISTS").
		WithArgs("acct-1").
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
	mock.ExpectCommit()

	err := store.SaveChannelConfig(context.Background(), httpapi.ChannelConfigDTO{
		AccountID:             "acct-1",
		Enabled:               true,
		CostCNYPerOfficialUSD: &cost,
	})
	if err != nil {
		t.Fatalf("SaveChannelConfig: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("expectations: %v", err)
	}
}

// TestSaveChannelConfigBackfillsHistoryWhenMissing 证明价格未变但无历史时补一条兜底。
func TestSaveChannelConfigBackfillsHistoryWhenMissing(t *testing.T) {
	store, mock := newCostStore(t)
	cost := 0.5

	mock.ExpectBegin()
	mock.ExpectQuery("SELECT cost_cny_per_official_usd FROM subpilot_channel_configs").
		WithArgs("acct-1").
		WillReturnRows(sqlmock.NewRows([]string{"cost_cny_per_official_usd"}).AddRow(0.5))
	mock.ExpectExec("INSERT INTO subpilot_channel_configs").
		WithArgs("acct-1", true, 0, 0, cost, 0, "", "", false, "").
		WillReturnResult(sqlmock.NewResult(1, 1))
	// 无历史 → EXISTS 返回 false → 补一条兜底历史。
	mock.ExpectQuery("EXISTS").
		WithArgs("acct-1").
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
	mock.ExpectExec("INSERT INTO subpilot_channel_cost_history").
		WithArgs("acct-1", cost).
		WillReturnResult(sqlmock.NewResult(2, 1))
	mock.ExpectCommit()

	err := store.SaveChannelConfig(context.Background(), httpapi.ChannelConfigDTO{
		AccountID:             "acct-1",
		Enabled:               true,
		CostCNYPerOfficialUSD: &cost,
	})
	if err != nil {
		t.Fatalf("SaveChannelConfig: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("expectations: %v", err)
	}
}

// TestSaveChannelConfigDoesNotWriteZeroCostHistory 证明成本价为 0 时不写入有效历史价，
// 避免后续 24h 成本统计把未配置成本的渠道算成 0 元/美元。
func TestSaveChannelConfigDoesNotWriteZeroCostHistory(t *testing.T) {
	store, mock := newCostStore(t)
	cost := 0.0

	mock.ExpectBegin()
	mock.ExpectQuery("SELECT cost_cny_per_official_usd FROM subpilot_channel_configs").
		WithArgs("acct-1").
		WillReturnRows(sqlmock.NewRows([]string{"cost_cny_per_official_usd"}).AddRow(0.0))
	mock.ExpectExec("INSERT INTO subpilot_channel_configs").
		WithArgs("acct-1", true, 0, 0, cost, 0, "", "", false, "").
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	err := store.SaveChannelConfig(context.Background(), httpapi.ChannelConfigDTO{
		AccountID:             "acct-1",
		Enabled:               true,
		CostCNYPerOfficialUSD: &cost,
	})
	if err != nil {
		t.Fatalf("SaveChannelConfig: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("expectations: %v", err)
	}
}

// TestDashboardCostByHistoryWeightedByTimePeriod 证明核心验收点：
// 同一账号 24h 内价格从 0.1 变成 0.2，两时间段分别有 usage，综合成本按历史价格加权。
// acct-1: 前12h 用 3.0 美元（价0.1）→ spend 0.3；后12h 用 2.0 美元（价0.2）→ spend 0.4。
// 综合 = (0.3+0.4)/(3.0+2.0) = 0.7/5.0 = 0.14。
func TestDashboardCostByHistoryWeightedByTimePeriod(t *testing.T) {
	store, mock := newCostStore(t)

	// dashboardCostByHistory 查询返回加权结果（SQL 内部按 usage_logs 时间匹配历史价格）。
	mock.ExpectQuery("FROM usage_logs ul").
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{
			"group_id", "account_id", "official_usd", "weighted_spend_cny", "official_usd_today", "weighted_spend_cny_today",
		}).AddRow("group-a", "acct-1", 5.0, 0.7, 2.0, 0.4))

	got, err := store.dashboardCostByHistory(context.Background())
	if err != nil {
		t.Fatalf("dashboardCostByHistory: %v", err)
	}
	c := got[dashboardEventMetricKey{groupID: "group-a", accountID: "acct-1"}]
	if c.officialUSD != 5.0 {
		t.Fatalf("officialUSD = %v, want 5.0", c.officialUSD)
	}
	if c.weightedSpendCNY != 0.7 {
		t.Fatalf("weightedSpendCNY = %v, want 0.7", c.weightedSpendCNY)
	}
	// 加权综合成本 = 0.7 / 5.0 = 0.14。
	wantCost := 0.14
	if delta := c.weightedCost - wantCost; delta > 0.0001 || delta < -0.0001 {
		t.Fatalf("weightedCost = %v, want %v", c.weightedCost, wantCost)
	}
	if c.officialUSDToday != 2.0 || c.weightedSpendCNYToday != 0.4 || c.weightedCostToday != 0.2 {
		t.Fatalf("today cost = %+v", c)
	}
}

// TestDashboardCostByHistoryExcludesProbeAndZeroUSD 证明：
// probe 事件不参与成本；usage_logs.total_cost <= 0 的不参与。
// dashboardCostByHistory 的 SQL 只统计真实 usage_logs 且 total_cost > 0。
// 这里通过返回空结果集模拟（SQL 已过滤），验证空时返回空 map 不报错。
func TestDashboardCostByHistoryExcludesProbeAndZeroUSD(t *testing.T) {
	store, mock := newCostStore(t)

	mock.ExpectQuery("FROM usage_logs ul").
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{
			"group_id", "account_id", "official_usd", "weighted_spend_cny", "official_usd_today", "weighted_spend_cny_today",
		})) // 空结果（所有 success 事件的 official_usd_used 都 <=0 或只有 probe）

	got, err := store.dashboardCostByHistory(context.Background())
	if err != nil {
		t.Fatalf("dashboardCostByHistory: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("expected empty cost map (no success usd>0), got %d entries", len(got))
	}
}

// TestDashboardEndToEndUsesHistoryWeightedCost 端到端验证：
// 多账号、不同历史价，最终 group 综合成本按历史加权而非当前价。
// acct-1: 当前价 0.72，但历史加权后 official_usd=3.5, spend=0.35（说明历史价更低）。
// acct-2: 当前价 0.36，历史加权后 official_usd=1.5, spend=0.45（历史价更高）。
// 综合成本 = (0.35+0.45)/(3.5+1.5) = 0.8/5.0 = 0.16（与当前价算的 0.612 不同）。
func TestDashboardEndToEndUsesHistoryWeightedCost(t *testing.T) {
	store, mock := newCostStore(t)

	mock.ExpectQuery("FROM subpilot_runtime_settings").
		WillReturnRows(runtimeConfigRows("false", "false", "900", "0", "7"))
	mock.ExpectQuery("FROM groups g").
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "name", "platform", "rate_multiplier", "auto_assign_accounts_by_rate", "auto_assign_max_rate", "enabled", "forced_account_id", "forced_fallback", "preferred_account_id", "probe_interval_seconds", "max_acceptable_ttft_ms", "sticky_ttl_ms", "dispatch_strategy", "include_non_stream_usage",
		}).AddRow("group-a", "GPT PLUS", "openai", 1.0, false, nil, true, "", "smart", "", 60, 2500, 86400000, "stable_first", true))
	mock.ExpectQuery("FROM accounts a").
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "name", "platform", "status", "schedulable", "priority", "concurrency", "rate_multiplier",
			"group_id", "group_name", "channel_enabled", "manual_priority", "max_concurrency", "cost_cny_per_official_usd", "probe_interval_seconds", "probe_model", "probe_prompt", "probe_as_claude_code", "credentials",
		}).
			AddRow("acct-1", "primary", "openai", "active", true, 10, 4, 1.0, "group-a", "GPT PLUS", true, 7, 9, 0.72, 45, "gpt-4.1-mini", "", false, `{}`).
			AddRow("acct-2", "secondary", "openai", "active", true, 8, 4, 1.0, "group-a", "GPT PLUS", true, 5, 8, 0.36, 45, "gpt-4.1-mini", "", false, `{}`))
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
		[]any{"group-a", "acct-1", 12, 11, 1, 2, 2, 0, 0, 0, 6, 5, 1, 0, 0, 0, 0, 321, 654, 0, 0, nil, nil},
		[]any{"group-a", "acct-2", 8, 8, 0, 1, 1, 0, 0, 0, 4, 4, 0, 0, 0, 0, 0, 280, 410, 0, 0, nil, nil},
	)
	// 历史加权成本（与当前价不同，证明用的是历史价而非当前价）。
	mock.ExpectQuery("FROM usage_logs ul").
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{
			"group_id", "account_id", "official_usd", "weighted_spend_cny", "official_usd_today", "weighted_spend_cny_today",
		}).
			AddRow("group-a", "acct-1", 3.5, 0.35, 2.0, 0.2). // 历史价 0.1（当前 0.72）
			AddRow("group-a", "acct-2", 1.5, 0.45, 1.0, 0.3)) // 历史价 0.3（当前 0.36）
	mock.ExpectQuery("WITH params").
		WithArgs("acct-1", "group-a", 2500).
		WillReturnRows(sqlmock.NewRows([]string{
			"source", "status", "ttft_ms", "ping_ms", "checked_at", "model", "message",
		}))
	mock.ExpectQuery("WITH params").
		WithArgs("acct-2", "group-a", 2500).
		WillReturnRows(sqlmock.NewRows([]string{
			"source", "status", "ttft_ms", "ping_ms", "checked_at", "model", "message",
		}))

	got, err := store.DashboardData(context.Background())
	if err != nil {
		t.Fatalf("DashboardData: %v", err)
	}
	if len(got.Groups) != 1 {
		t.Fatalf("groups len = %d, want 1", len(got.Groups))
	}
	g := got.Groups[0]
	// 综合成本应按历史加权：0.8/5.0 = 0.16，而非当前价算的 0.612。
	if g.CompositeCost24h < 0.1599 || g.CompositeCost24h > 0.1601 {
		t.Fatalf("CompositeCost24h = %v, want ~0.16 (history-weighted, not 0.612)", g.CompositeCost24h)
	}
	if g.SpendCNY24h < 0.7999 || g.SpendCNY24h > 0.8001 {
		t.Fatalf("SpendCNY24h = %v, want ~0.8 (history-weighted)", g.SpendCNY24h)
	}
	if g.OfficialUSD24h != 5.0 {
		t.Fatalf("OfficialUSD24h = %v, want 5.0", g.OfficialUSD24h)
	}
}

// TestDashboardFallsBackToRateMultiplierWhenHistoryCostIsZero 证明：
// 若历史/配置成本价为 0（管理员尚未配置成本，只改了其他字段），24h 成本不能显示为 0，
// 应回退到账号 rate_multiplier 作为当前有效成本兜底。
func TestDashboardFallsBackToRateMultiplierWhenHistoryCostIsZero(t *testing.T) {
	store, mock := newCostStore(t)

	mock.ExpectQuery("FROM subpilot_runtime_settings").
		WillReturnRows(runtimeConfigRows("false", "false", "900", "0", "7"))
	mock.ExpectQuery("FROM groups g").
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "name", "platform", "rate_multiplier", "auto_assign_accounts_by_rate", "auto_assign_max_rate", "enabled", "forced_account_id", "forced_fallback", "preferred_account_id", "probe_interval_seconds", "max_acceptable_ttft_ms", "sticky_ttl_ms", "dispatch_strategy", "include_non_stream_usage",
		}).AddRow("group-a", "Speed", "openai", 1.0, false, nil, true, "", "smart", "", 60, 2500, 86400000, "stable_first", true))
	mock.ExpectQuery("FROM accounts a").
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "name", "platform", "status", "schedulable", "priority", "concurrency", "rate_multiplier",
			"group_id", "group_name", "channel_enabled", "manual_priority", "max_concurrency", "cost_cny_per_official_usd", "probe_interval_seconds", "probe_model", "probe_prompt", "probe_as_claude_code", "credentials",
		}).
			AddRow("acct-1", "primary", "openai", "active", true, 10, 4, 0.25, "group-a", "Speed", true, 7, 9, 0.0, 45, "gpt-4.1-mini", "", false, `{}`))
	mock.ExpectQuery("(?s)FROM usage_logs ul.*FULL OUTER JOIN failure_metrics").
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{
			"group_id", "account_id", "requests_24h", "successes_24h", "degraded_successes_24h", "severe_slow_successes_24h", "failures_24h",
			"requests_today", "successes_today", "failures_today",
			"requests_5m", "successes_5m", "failures_5m", "degraded_successes_5m", "severe_slow_successes_5m",
			"requests_30m", "successes_30m", "failures_30m", "degraded_successes_30m", "severe_slow_successes_30m",
			"official_usd_24h", "official_usd_today", "p50_ttft_ms", "p90_ttft_ms",
			"auth_error", "quota_exhausted", "rate_limited", "overloaded", "timeout", "network_error",
		}).AddRow("group-a", "acct-1", 10, 10, 0, 0, 0, 5, 5, 0, 2, 2, 0, 0, 0, 5, 5, 0, 0, 0, 4.0, 2.0, 300, 500, 0, 0, 0, 0, 0, 0))
	expectDashboardErrorDetails(mock)
	expectDispatchEventMetrics(mock,
		[]any{"group-a", "acct-1", 10, 10, 0, 2, 2, 0, 0, 0, 5, 5, 0, 0, 0, 0, 0, 300, 500, 0, 0, nil, nil},
	)
	// 历史查询能看到 4 美元用量，但没有有效成本价（weighted_spend=0）。
	mock.ExpectQuery("FROM usage_logs ul").
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{
			"group_id", "account_id", "official_usd", "weighted_spend_cny", "official_usd_today", "weighted_spend_cny_today",
		}).AddRow("group-a", "acct-1", 4.0, 0.0, 2.0, 0.0))
	mock.ExpectQuery("WITH params").
		WithArgs("acct-1", "group-a", 2500).
		WillReturnRows(sqlmock.NewRows([]string{
			"source", "status", "ttft_ms", "ping_ms", "checked_at", "model", "message",
		}))

	got, err := store.DashboardData(context.Background())
	if err != nil {
		t.Fatalf("DashboardData: %v", err)
	}
	if len(got.Channels) != 1 {
		t.Fatalf("channels len = %d, want 1", len(got.Channels))
	}
	channel := got.Channels[0]
	if channel.CompositeCost24h != 0.25 {
		t.Fatalf("channel CompositeCost24h = %v, want fallback rate_multiplier 0.25", channel.CompositeCost24h)
	}
	if got.Groups[0].CompositeCost24h != 0.25 || got.Groups[0].SpendCNY24h != 1.0 {
		t.Fatalf("group cost = %+v, want composite=0.25 spend=1.0", got.Groups[0])
	}
}

// TestApplyGroupCostMetricsUsesRawHistorySpend 证明分组成本汇总使用未四舍五入的
// weightedSpendCNY / officialUSD 原始值，而不是用卡片展示用的 CompositeCost24h 反推。
func TestApplyGroupCostMetricsUsesRawHistorySpend(t *testing.T) {
	groups := []httpapi.DashboardGroupDTO{{ID: "group-a", Name: "Speed"}}
	channels := []httpapi.DashboardChannelDTO{
		{
			ID:               "acct-1",
			Group:            httpapi.DashboardGroupDTO{ID: "group-a"},
			OfficialUSD24h:   3,
			CompositeCost24h: 0.3333,
		},
		{
			ID:               "acct-2",
			Group:            httpapi.DashboardGroupDTO{ID: "group-a"},
			OfficialUSD24h:   3,
			CompositeCost24h: 0.3333,
		},
	}
	rawCosts := map[dashboardEventMetricKey]dashboardCost24h{
		{groupID: "group-a", accountID: "acct-1"}: {officialUSD: 3, weightedSpendCNY: 1.0, hasWeightedCost: true},
		{groupID: "group-a", accountID: "acct-2"}: {officialUSD: 3, weightedSpendCNY: 1.0, hasWeightedCost: true},
	}

	got := applyGroupCostMetrics(groups, channels, rawCosts)
	if got[0].SpendCNY24h != 2.0 {
		t.Fatalf("SpendCNY24h = %v, want raw spend 2.0", got[0].SpendCNY24h)
	}
	if got[0].CompositeCost24h != 0.3333 {
		t.Fatalf("CompositeCost24h = %v, want round4(2/6)=0.3333", got[0].CompositeCost24h)
	}
}
