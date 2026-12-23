-- Dashboard timelines are aggregated by account across all active groups. Keep the
-- account-only lookup and ordering path indexed so one large account cannot exhaust
-- the best-effort timeline budget and make subsequent cards appear empty.

CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_usage_logs_account_created_desc
    ON usage_logs (account_id, created_at DESC)
    WHERE account_id IS NOT NULL;

CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_ops_error_logs_account_created_desc
    ON ops_error_logs (account_id, created_at DESC)
    WHERE account_id IS NOT NULL;

CREATE INDEX CONCURRENTLY IF NOT EXISTS subpilot_probe_runs_account_started_id_desc_idx
    ON subpilot_probe_runs (account_id, started_at DESC, id DESC);
