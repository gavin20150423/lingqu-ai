-- 008_dashboard_timeline_indexes.sql
-- Dashboard timeline loads recent bars per account/group. These composite indexes keep
-- per-account timeline queries from scanning 7-day table ranges during cache refresh.

CREATE INDEX IF NOT EXISTS idx_usage_logs_account_group_created_desc
    ON usage_logs (account_id, group_id, created_at DESC)
    WHERE account_id IS NOT NULL AND group_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_ops_error_logs_account_group_created_desc
    ON ops_error_logs (account_id, group_id, created_at DESC)
    WHERE account_id IS NOT NULL AND group_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS subpilot_probe_runs_account_group_started_idx
    ON subpilot_probe_runs (account_id, group_id, started_at DESC);

CREATE INDEX IF NOT EXISTS subpilot_events_failure_account_group_created_idx
    ON subpilot_events (account_id, group_id, created_at DESC)
    WHERE event_type = 'failure' AND error_type <> 'model_error';
