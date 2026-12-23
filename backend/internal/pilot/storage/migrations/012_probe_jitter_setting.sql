-- 012_probe_jitter_setting.sql
-- 自动探测抖动秒数。0 表示不加随机抖动。

INSERT INTO subpilot_runtime_settings (key, value, updated_at)
VALUES ('probe_jitter_seconds', '0', now())
ON CONFLICT (key) DO NOTHING;
