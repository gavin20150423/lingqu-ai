-- 003_runtime_settings.sql
-- SubPilot 运行时全局配置。dispatch_enabled 是"是否接管真实请求调度"总开关；
-- probe_enabled 是"是否主动发起自动探测"总开关。
-- Sub2API 侧 GATEWAY_SUBPILOT_ENABLED=true 只表示允许调用 SubPilot；实际是否接管由这里控制。

CREATE TABLE IF NOT EXISTS subpilot_runtime_settings (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

INSERT INTO subpilot_runtime_settings (key, value, updated_at)
VALUES ('dispatch_enabled', 'false', now())
ON CONFLICT (key) DO NOTHING;

INSERT INTO subpilot_runtime_settings (key, value, updated_at)
VALUES ('probe_enabled', 'false', now())
ON CONFLICT (key) DO NOTHING;
