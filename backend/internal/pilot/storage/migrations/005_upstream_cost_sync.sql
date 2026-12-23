-- 005_upstream_cost_sync.sql
-- 上游成本倍率同步配置与最近同步状态。

ALTER TABLE subpilot_channel_balance_accounts
    ADD COLUMN IF NOT EXISTS sub2api_email TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS sub2api_password TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS recharge_multiplier NUMERIC(18, 8) NOT NULL DEFAULT 1,
    ADD COLUMN IF NOT EXISTS cost_sync_enabled BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN IF NOT EXISTS cost_sync_locked BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN IF NOT EXISTS cost_sync_last_time BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS cost_sync_last_success BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN IF NOT EXISTS cost_sync_last_message TEXT NOT NULL DEFAULT '';

INSERT INTO subpilot_runtime_settings (key, value, updated_at)
VALUES ('upstream_cost_sync_interval_minutes', '0', now())
ON CONFLICT (key) DO NOTHING;
