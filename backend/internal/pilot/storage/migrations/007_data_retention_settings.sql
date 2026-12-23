-- 007_data_retention_settings.sql
-- 监控/探测数据保留策略。调度只依赖最近 24h，UI 只展示近 60 次记录；
-- 默认保留 7 天，后台可调整为 1 / 3 / 7 天。

INSERT INTO subpilot_runtime_settings (key, value, updated_at)
VALUES ('data_retention_days', '7', now())
ON CONFLICT (key) DO NOTHING;

CREATE INDEX IF NOT EXISTS subpilot_events_created_idx
    ON subpilot_events (created_at);

CREATE INDEX IF NOT EXISTS subpilot_probe_runs_started_idx
    ON subpilot_probe_runs (started_at);
