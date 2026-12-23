-- 014_operations_settings.sql
-- Operational controls and durable notification deduplication.

INSERT INTO subpilot_runtime_settings (key, value, updated_at) VALUES
    ('dispatch_fail_open', 'true', now()),
    ('dispatch_select_timeout_ms', '80', now()),
    ('dispatch_auto_bypass_failures', '3', now()),
    ('dispatch_auto_recover', 'true', now()),
    ('probe_max_concurrent_accounts', '8', now()),
    ('probe_timeout_seconds', '30', now()),
    ('probe_retry_count', '1', now()),
    ('alert_merge_window_minutes', '30', now())
ON CONFLICT (key) DO NOTHING;

CREATE TABLE IF NOT EXISTS subpilot_notification_dedup (
    dedup_key TEXT PRIMARY KEY,
    last_sent_at BIGINT NOT NULL DEFAULT 0,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS subpilot_notification_dedup_last_sent_idx
    ON subpilot_notification_dedup (last_sent_at);
