-- Store procurement schedules and retain enough precision for discounted prices.
ALTER TABLE channel_account_stats_model_pricing
    ADD COLUMN IF NOT EXISTS time_pricing JSONB,
    ALTER COLUMN input_price TYPE NUMERIC(22,12),
    ALTER COLUMN output_price TYPE NUMERIC(22,12),
    ALTER COLUMN cache_write_price TYPE NUMERIC(22,12),
    ALTER COLUMN cache_read_price TYPE NUMERIC(22,12);

CREATE TABLE IF NOT EXISTS price_center_plans (
    channel_id BIGINT NOT NULL REFERENCES channels(id) ON DELETE CASCADE,
    plan_key TEXT NOT NULL,
    plan JSONB NOT NULL,
    revision BIGINT NOT NULL,
    checked_at TIMESTAMPTZ,
    pending JSONB,
    check_error TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (channel_id, plan_key)
);

CREATE TABLE IF NOT EXISTS price_center_history (
    id BIGSERIAL PRIMARY KEY,
    channel_id BIGINT NOT NULL REFERENCES channels(id) ON DELETE CASCADE,
    actor_id BIGINT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    version TIMESTAMPTZ NOT NULL,
    previous JSONB NOT NULL,
    changes JSONB NOT NULL,
    rollback_of BIGINT
);
CREATE INDEX IF NOT EXISTS idx_price_center_history_channel ON price_center_history(channel_id,id DESC);

CREATE TABLE IF NOT EXISTS price_center_previews (
    id TEXT PRIMARY KEY,
    actor_id BIGINT NOT NULL,
    channel_id BIGINT NOT NULL REFERENCES channels(id) ON DELETE CASCADE,
    version TIMESTAMPTZ NOT NULL,
    payload JSONB NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL DEFAULT NOW() + INTERVAL '15 minutes'
);
CREATE INDEX IF NOT EXISTS idx_price_center_previews_expiry ON price_center_previews(expires_at);
