-- Cover per-user lifetime totals without fetching every request body from the heap.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_usage_logs_user_positive_spend
    ON usage_logs (user_id) INCLUDE (actual_cost) WHERE actual_cost > 0;
