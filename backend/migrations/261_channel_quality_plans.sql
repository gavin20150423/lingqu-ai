-- Opt-in quality samples are separate from passive latency and uptime rollups.
-- No API key material, prompts, model responses or raw SVG are stored here.
CREATE TABLE IF NOT EXISTS channel_quality_plans (
    id BIGSERIAL PRIMARY KEY,
    owner_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    api_key_id BIGINT NOT NULL REFERENCES api_keys(id) ON DELETE CASCADE,
    group_id BIGINT NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    model VARCHAR(160) NOT NULL,
    interval_minutes INTEGER NOT NULL CHECK (interval_minutes BETWEEN 30 AND 10080),
    enabled BOOLEAN NOT NULL DEFAULT FALSE,
    published BOOLEAN NOT NULL DEFAULT FALSE,
    next_run_at TIMESTAMPTZ,
    queued_at TIMESTAMPTZ,
    lease_until TIMESTAMPTZ,
    generation BIGINT NOT NULL DEFAULT 0,
    history JSONB NOT NULL DEFAULT '[]'::jsonb,
    reference_scores JSONB NOT NULL DEFAULT '[]'::jsonb,
    last_error TEXT NOT NULL DEFAULT '',
    UNIQUE (group_id, model)
);
CREATE INDEX IF NOT EXISTS channel_quality_plans_due_idx
    ON channel_quality_plans(next_run_at) WHERE enabled;
