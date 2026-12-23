-- Restrict the scan to recent terminal outcomes for the selected accounts.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_video_jobs_account_finished_terminal
    ON video_jobs (account_id, finished_at DESC)
    INCLUDE (model, status)
    WHERE status IN ('completed', 'failed');
