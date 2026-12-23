-- 004_channel_balance_accounts.sql
-- 上游渠道余额管理与余额不足通知配置。

CREATE TABLE IF NOT EXISTS subpilot_channel_balance_accounts (
    id BIGSERIAL PRIMARY KEY,
    name TEXT NOT NULL,
    type TEXT NOT NULL,
    base_url TEXT NOT NULL,
    recharge_url TEXT NOT NULL DEFAULT '',
    key TEXT NOT NULL,
    upstream_user_id BIGINT NOT NULL DEFAULT 0,
    enabled BOOLEAN NOT NULL DEFAULT true,
    balance NUMERIC(18, 8) NOT NULL DEFAULT 0,
    unit TEXT NOT NULL DEFAULT 'USD',
    balance_updated_time BIGINT NOT NULL DEFAULT 0,
    threshold NUMERIC(18, 8) NOT NULL DEFAULT 0,
    alert_enabled BOOLEAN NOT NULL DEFAULT false,
    alert_cooldown_hours INTEGER NOT NULL DEFAULT 24,
    last_alert_time BIGINT NOT NULL DEFAULT 0,
    contact_channel TEXT NOT NULL DEFAULT '',
    contact_info TEXT NOT NULL DEFAULT '',
    remark TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT subpilot_channel_balance_type_check CHECK (type IN ('newapi', 'sub2api')),
    CONSTRAINT subpilot_channel_balance_contact_check CHECK (contact_channel IN ('', 'wechat', 'qq', 'telegram'))
);

CREATE INDEX IF NOT EXISTS subpilot_channel_balance_type_idx
    ON subpilot_channel_balance_accounts (type);

CREATE INDEX IF NOT EXISTS subpilot_channel_balance_enabled_idx
    ON subpilot_channel_balance_accounts (enabled);

ALTER TABLE subpilot_channel_balance_accounts
    ALTER COLUMN upstream_user_id TYPE BIGINT;

INSERT INTO subpilot_runtime_settings (key, value, updated_at)
VALUES ('channel_balance_auto_refresh_minutes', '0', now())
ON CONFLICT (key) DO NOTHING;

INSERT INTO subpilot_runtime_settings (key, value, updated_at)
VALUES
    ('notification_bark_enabled', 'false', now()),
    ('notification_bark_server_url', 'https://api.day.app', now()),
    ('notification_bark_device_key', '', now()),
    ('notification_bark_group', 'SubPilot', now()),
    ('notification_dingtalk_enabled', 'false', now()),
    ('notification_dingtalk_webhook', '', now()),
    ('notification_dingtalk_secret', '', now()),
    ('notification_last_test_time', '0', now()),
    ('notification_last_test_succeeded', 'false', now()),
    ('notification_last_test_message', '', now())
ON CONFLICT (key) DO NOTHING;
