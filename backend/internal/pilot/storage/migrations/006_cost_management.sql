-- 006_cost_management.sql
-- 上游成本管理：保存每个上游账号/API key 的当前成本快照与同步历史。

CREATE TABLE IF NOT EXISTS subpilot_cost_sync_snapshots (
    balance_account_id BIGINT NOT NULL,
    balance_account_name TEXT NOT NULL DEFAULT '',
    upstream_type TEXT NOT NULL DEFAULT '',
    base_url TEXT NOT NULL DEFAULT '',
    account_id TEXT NOT NULL,
    account_name TEXT NOT NULL DEFAULT '',
    api_key_fingerprint TEXT NOT NULL DEFAULT '',
    group_id TEXT NOT NULL DEFAULT '',
    group_name TEXT NOT NULL DEFAULT '',
    normal_multiplier NUMERIC(18, 8),
    dedicated_multiplier NUMERIC(18, 8),
    effective_multiplier NUMERIC(18, 8) NOT NULL DEFAULT 0,
    multiplier_source TEXT NOT NULL DEFAULT 'unknown',
    recharge_multiplier NUMERIC(18, 8) NOT NULL DEFAULT 1,
    calculated_cost NUMERIC(18, 8) NOT NULL DEFAULT 0,
    previous_cost NUMERIC(18, 8) NOT NULL DEFAULT 0,
    current_config_cost NUMERIC(18, 8) NOT NULL DEFAULT 0,
    change_percent NUMERIC(18, 8) NOT NULL DEFAULT 0,
    status TEXT NOT NULL DEFAULT 'unknown',
    message TEXT NOT NULL DEFAULT '',
    locked BOOLEAN NOT NULL DEFAULT false,
    last_sync_time BIGINT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (balance_account_id, account_id)
);

CREATE INDEX IF NOT EXISTS subpilot_cost_sync_snapshots_base_url_idx
    ON subpilot_cost_sync_snapshots (base_url, balance_account_id);

CREATE INDEX IF NOT EXISTS subpilot_cost_sync_snapshots_status_idx
    ON subpilot_cost_sync_snapshots (status, last_sync_time DESC);

CREATE TABLE IF NOT EXISTS subpilot_cost_sync_history (
    id BIGSERIAL PRIMARY KEY,
    balance_account_id BIGINT NOT NULL,
    balance_account_name TEXT NOT NULL DEFAULT '',
    upstream_type TEXT NOT NULL DEFAULT '',
    base_url TEXT NOT NULL DEFAULT '',
    account_id TEXT NOT NULL DEFAULT '',
    account_name TEXT NOT NULL DEFAULT '',
    api_key_fingerprint TEXT NOT NULL DEFAULT '',
    group_id TEXT NOT NULL DEFAULT '',
    group_name TEXT NOT NULL DEFAULT '',
    normal_multiplier NUMERIC(18, 8),
    dedicated_multiplier NUMERIC(18, 8),
    effective_multiplier NUMERIC(18, 8) NOT NULL DEFAULT 0,
    multiplier_source TEXT NOT NULL DEFAULT 'unknown',
    recharge_multiplier NUMERIC(18, 8) NOT NULL DEFAULT 1,
    calculated_cost NUMERIC(18, 8) NOT NULL DEFAULT 0,
    previous_cost NUMERIC(18, 8) NOT NULL DEFAULT 0,
    current_config_cost NUMERIC(18, 8) NOT NULL DEFAULT 0,
    change_percent NUMERIC(18, 8) NOT NULL DEFAULT 0,
    status TEXT NOT NULL DEFAULT 'unknown',
    message TEXT NOT NULL DEFAULT '',
    locked BOOLEAN NOT NULL DEFAULT false,
    success BOOLEAN NOT NULL DEFAULT false,
    notified BOOLEAN NOT NULL DEFAULT false,
    sync_time BIGINT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS subpilot_cost_sync_history_balance_idx
    ON subpilot_cost_sync_history (balance_account_id, created_at DESC);

CREATE INDEX IF NOT EXISTS subpilot_cost_sync_history_account_idx
    ON subpilot_cost_sync_history (account_id, created_at DESC);

CREATE INDEX IF NOT EXISTS subpilot_cost_sync_history_base_url_idx
    ON subpilot_cost_sync_history (base_url, created_at DESC);

INSERT INTO subpilot_runtime_settings (key, value, updated_at)
VALUES
    ('cost_management_alert_threshold_percent', '20', now()),
    ('cost_management_alert_enabled', 'true', now())
ON CONFLICT (key) DO NOTHING;
