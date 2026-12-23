-- Snapshot health metrics refresh every few seconds and correlate SubPilot reports
-- with usage_logs by request_id. Without this lookup index PostgreSQL may rescan the
-- 24-hour usage window for every SubPilot event.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_usage_logs_request_account_metrics
    ON usage_logs (request_id, account_id)
    INCLUDE (request_type, stream)
    WHERE request_id IS NOT NULL AND request_id <> '' AND account_id IS NOT NULL;

-- The per-group snapshot endpoint filters on group first and then on the 24-hour
-- window. Keep only event kinds consumed by the health aggregation in this index.
CREATE INDEX CONCURRENTLY IF NOT EXISTS subpilot_events_metrics_group_created_idx
    ON subpilot_events (group_id, created_at DESC)
    WHERE account_id IS NOT NULL AND event_type IN ('success', 'failure', 'probe');

CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_usage_logs_group_created_metrics
    ON usage_logs (group_id, created_at DESC)
    WHERE account_id IS NOT NULL AND group_id IS NOT NULL;

CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_ops_error_logs_group_created_metrics
    ON ops_error_logs (group_id, created_at DESC)
    WHERE account_id IS NOT NULL AND group_id IS NOT NULL;
