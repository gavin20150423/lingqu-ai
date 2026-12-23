CREATE TABLE IF NOT EXISTS subpilot_channel_subscriptions (
    account_id text PRIMARY KEY,
    provider text NOT NULL DEFAULT 'token_gateway',
    email text NOT NULL,
    password_ciphertext text NOT NULL,
    quota_json jsonb NOT NULL DEFAULT '{}'::jsonb,
    quota_blocked boolean NOT NULL DEFAULT false,
    block_reason text NOT NULL DEFAULT '',
    blocked_until timestamptz,
    last_synced_at timestamptz,
    last_error text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS subpilot_channel_subscriptions_blocked_idx
    ON subpilot_channel_subscriptions (quota_blocked, blocked_until);
