-- Page across the user's keys and count statuses without loading job payloads.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_video_jobs_user_created_id
    ON video_jobs (user_id, created_at DESC, id DESC)
    INCLUDE (status, api_key_id);
