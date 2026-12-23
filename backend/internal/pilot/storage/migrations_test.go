package storage

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// readAllMigrations 读取 migrations 目录下所有 .sql 文件并拼接为单一字符串。
// migration 不按版本号分库执行（无 runner），统一扫描校验所有表/列定义。
func readAllMigrations(t *testing.T) []byte {
	t.Helper()
	files, err := filepath.Glob("migrations/*.sql")
	if err != nil {
		t.Fatalf("glob migrations: %v", err)
	}
	if len(files) == 0 {
		t.Fatal("no migration sql files found")
	}
	var combined []byte
	for _, f := range files {
		body, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("read migration %s: %v", f, err)
		}
		combined = append(combined, body...)
		combined = append(combined, '\n')
	}
	return combined
}

func TestSubPilotMigrationCreatesOnlyPrefixedOwnedTables(t *testing.T) {
	body := readAllMigrations(t)

	matches := regexp.MustCompile(`(?i)CREATE\s+TABLE\s+IF\s+NOT\s+EXISTS\s+([a-zA-Z0-9_]+)`).FindAllSubmatch(body, -1)
	if len(matches) == 0 {
		t.Fatal("migration creates no tables")
	}

	want := map[string]bool{
		"subpilot_channel_configs":          false,
		"subpilot_channel_balance_accounts": false,
		"subpilot_group_configs":            false,
		"subpilot_events":                   false,
		"subpilot_probe_runs":               false,
		"subpilot_runtime_snapshots":        false,
		"subpilot_channel_cost_history":     false,
		"subpilot_cost_sync_snapshots":      false,
		"subpilot_cost_sync_history":        false,
		"subpilot_runtime_settings":         false,
	}
	for _, match := range matches {
		name := string(match[1])
		if !regexp.MustCompile(`^subpilot_`).MatchString(name) {
			t.Fatalf("owned table %q does not use subpilot_ prefix", name)
		}
		if _, ok := want[name]; ok {
			want[name] = true
		}
	}
	for name, seen := range want {
		if !seen {
			t.Fatalf("migration missing table %s", name)
		}
	}
}

func TestCostManagementMigrationDefinesSnapshotHistoryAndSettings(t *testing.T) {
	body := readAllMigrations(t)
	normalized := strings.Join(strings.Fields(strings.ToLower(string(body))), " ")

	required := []string{
		"subpilot_cost_sync_snapshots (",
		"balance_account_id bigint not null",
		"account_id text not null",
		"normal_multiplier numeric(18, 8)",
		"dedicated_multiplier numeric(18, 8)",
		"effective_multiplier numeric(18, 8) not null default 0",
		"multiplier_source text not null default 'unknown'",
		"recharge_multiplier numeric(18, 8) not null default 1",
		"calculated_cost numeric(18, 8) not null default 0",
		"current_config_cost numeric(18, 8) not null default 0",
		"change_percent numeric(18, 8) not null default 0",
		"primary key (balance_account_id, account_id)",
		"subpilot_cost_sync_history (",
		"success boolean not null default false",
		"notified boolean not null default false",
		"cost_management_alert_threshold_percent",
		"cost_management_alert_enabled",
	}
	for _, item := range required {
		if !strings.Contains(normalized, item) {
			t.Fatalf("cost management migration missing %q", item)
		}
	}
}

func TestChannelBalanceMigrationDefinesAccountsAndSettings(t *testing.T) {
	body := readAllMigrations(t)
	normalized := strings.Join(strings.Fields(strings.ToLower(string(body))), " ")

	required := []string{
		"subpilot_channel_balance_accounts (",
		"name text not null",
		"type text not null",
		"base_url text not null",
		"recharge_url text not null default ''",
		"key text not null",
		"upstream_user_id bigint not null default 0",
		"enabled boolean not null default true",
		"balance numeric(18, 8) not null default 0",
		"unit text not null default 'usd'",
		"balance_updated_time bigint not null default 0",
		"threshold numeric(18, 8) not null default 0",
		"alert_enabled boolean not null default false",
		"alert_cooldown_hours integer not null default 24",
		"last_alert_time bigint not null default 0",
		"contact_channel text not null default ''",
		"contact_info text not null default ''",
		"remark text not null default ''",
		"billing_identity text not null default ''",
		"balance_exchange_rate numeric(18, 8) not null default 1",
		"check (type in ('newapi', 'sub2api', 'futureapi'))",
		"channel_balance_auto_refresh_minutes",
		"notification_bark_enabled",
		"notification_dingtalk_enabled",
	}
	for _, item := range required {
		if !strings.Contains(normalized, item) {
			t.Fatalf("channel balance migration missing %q", item)
		}
	}
}

func TestRuntimeSettingsMigrationDefinesRuntimeSwitches(t *testing.T) {
	body := readAllMigrations(t)
	normalized := strings.Join(strings.Fields(strings.ToLower(string(body))), " ")

	required := []string{
		"subpilot_runtime_settings (",
		"key text primary key",
		"value text not null",
		"dispatch_enabled",
		"probe_enabled",
		"probe_jitter_seconds",
		"data_retention_days",
		"values ('data_retention_days', '7'",
		"false",
	}
	for _, item := range required {
		if !strings.Contains(normalized, item) {
			t.Fatalf("runtime settings migration missing %q", item)
		}
	}
}

func TestSubPilotConfigMigrationsExposeHTTPUIFields(t *testing.T) {
	body := readAllMigrations(t)
	normalized := strings.Join(strings.Fields(strings.ToLower(string(body))), " ")

	want := []string{
		"probe_interval_seconds integer not null default 0",
		"probe_model text",
		"probe_prompt text not null default ''",
		"probe_as_claude_code boolean not null default false",
		"forced_account_id text",
		"forced_fallback text not null default 'smart'",
	}
	for _, column := range want {
		if !strings.Contains(normalized, column) {
			t.Fatalf("migration missing explicit config column %q", column)
		}
	}
	if strings.Count(normalized, "probe_interval_seconds integer not null default 0") != 2 {
		t.Fatalf("probe_interval_seconds should exist on channel and group configs")
	}
}

func TestDashboardTimelineMigrationDefinesCompositeIndexes(t *testing.T) {
	body := readAllMigrations(t)
	normalized := strings.Join(strings.Fields(strings.ToLower(string(body))), " ")

	required := []string{
		"idx_usage_logs_account_group_created_desc",
		"on usage_logs (account_id, group_id, created_at desc)",
		"idx_usage_logs_account_created_desc",
		"on usage_logs (account_id, created_at desc)",
		"idx_ops_error_logs_account_group_created_desc",
		"on ops_error_logs (account_id, group_id, created_at desc)",
		"idx_ops_error_logs_account_created_desc",
		"on ops_error_logs (account_id, created_at desc)",
		"subpilot_probe_runs_account_group_started_idx",
		"on subpilot_probe_runs (account_id, group_id, started_at desc)",
		"subpilot_probe_runs_account_started_id_desc_idx",
		"on subpilot_probe_runs (account_id, started_at desc, id desc)",
		"subpilot_events_failure_account_group_created_idx",
		"on subpilot_events (account_id, group_id, created_at desc)",
	}
	for _, item := range required {
		if !strings.Contains(normalized, item) {
			t.Fatalf("dashboard timeline migration missing %q", item)
		}
	}
}

func TestSnapshotMetricsMigrationDefinesQueryIndexes(t *testing.T) {
	body := readAllMigrations(t)
	normalized := strings.Join(strings.Fields(strings.ToLower(string(body))), " ")

	for _, item := range []string{
		"idx_usage_logs_request_account_metrics",
		"on usage_logs (request_id, account_id)",
		"include (request_type, stream)",
		"subpilot_events_metrics_group_created_idx",
		"on subpilot_events (group_id, created_at desc)",
		"idx_usage_logs_group_created_metrics",
		"on usage_logs (group_id, created_at desc)",
		"idx_ops_error_logs_group_created_metrics",
		"on ops_error_logs (group_id, created_at desc)",
	} {
		if !strings.Contains(normalized, item) {
			t.Fatalf("snapshot metrics migration missing %q", item)
		}
	}
}

// TestCostHistoryMigrationDefinesRequiredColumns 证明 002 migration 定义了
// 成本价格历史表的必需列与索引（用于按事件时间匹配历史价格）。
func TestCostHistoryMigrationDefinesRequiredColumns(t *testing.T) {
	body := readAllMigrations(t)
	normalized := strings.Join(strings.Fields(strings.ToLower(string(body))), " ")

	requiredColumns := []string{
		"subpilot_channel_cost_history (",
		"account_id text not null",
		"cost_cny_per_official_usd numeric(18, 8) not null",
		"effective_from timestamptz not null",
		"effective_to timestamptz",
	}
	for _, col := range requiredColumns {
		if !strings.Contains(normalized, col) {
			t.Fatalf("migration missing required column/definition %q", col)
		}
	}
	// 必须有按 account_id + effective_from 的索引（主查询路径）。
	if !strings.Contains(normalized, "subpilot_cost_history_account_from_idx") {
		t.Fatalf("migration missing cost_history account_from index")
	}
	if !strings.Contains(normalized, "subpilot_cost_history_one_open_idx") {
		t.Fatalf("migration missing one-open cost history unique index")
	}
	if !strings.Contains(normalized, "subpilot_events_success_cost_created_idx") {
		t.Fatalf("migration missing dashboard success cost partial index")
	}
	// 回填语句必须只对无历史记录的账号插入（避免重复）。
	if !strings.Contains(normalized, "and not exists (") {
		t.Fatalf("migration backfill should use NOT EXISTS to avoid duplicate history")
	}
}

func TestOperationsMigrationDefinesRuntimeControlsAndNotificationDedup(t *testing.T) {
	body := strings.ToLower(string(readAllMigrations(t)))
	for _, item := range []string{
		"dispatch_fail_open",
		"dispatch_select_timeout_ms",
		"dispatch_auto_bypass_failures",
		"dispatch_auto_recover",
		"probe_max_concurrent_accounts",
		"probe_timeout_seconds",
		"probe_retry_count",
		"alert_merge_window_minutes",
		"create table if not exists subpilot_notification_dedup",
	} {
		if !strings.Contains(body, item) {
			t.Fatalf("operations migration missing %q", item)
		}
	}
}

func TestDynamicGroupPreferencesMigrationOwnsMembershipRules(t *testing.T) {
	body := strings.ToLower(string(readAllMigrations(t)))
	for _, item := range []string{
		"dynamic_group_enabled boolean not null default true",
		"dynamic_rate_group_effective_rate",
		"dynamic_rate_group_account_allowed",
		"trg_sync_dynamic_rate_groups_for_channel_config",
		"image_group.name ~* '(image|生图)'",
	} {
		if !strings.Contains(body, strings.ToLower(item)) {
			t.Fatalf("dynamic group migration missing %q", item)
		}
	}
}
