package sync

import "github.com/DATA-DOG/go-sqlmock"

func runtimeConfigRows(dispatchEnabled, probeEnabled string, interval, jitter, retention string) *sqlmock.Rows {
	return sqlmock.NewRows([]string{
		"dispatch_enabled",
		"dispatch_fail_open",
		"dispatch_select_timeout_ms",
		"dispatch_auto_bypass_failures",
		"dispatch_auto_recover",
		"probe_enabled",
		"probe_interval_seconds",
		"probe_image_interval_seconds",
		"probe_jitter_seconds",
		"probe_max_concurrent_accounts",
		"probe_timeout_seconds",
		"probe_retry_count",
		"alert_merge_window_minutes",
		"data_retention_days",
		"dispatch_oauth_preference",
	}).AddRow(dispatchEnabled, "true", "80", "3", "true", probeEnabled, interval, "1200", jitter, "8", "30", "1", "30", retention, "prefer_healthy")
}
