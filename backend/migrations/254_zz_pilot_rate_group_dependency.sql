-- Migration 255 references the optional SubPilot account table while defining
-- SQL functions. Supply its normal defaults on fresh host-only installations.
-- Keep the old migration and any installed Pilot tables and bindings intact.
CREATE TABLE IF NOT EXISTS subpilot_channel_configs (
    id BIGSERIAL PRIMARY KEY,
    account_id TEXT NOT NULL UNIQUE,
    cost_cny_per_official_usd NUMERIC(18, 8) NOT NULL DEFAULT 0,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    manual_priority INTEGER NOT NULL DEFAULT 0,
    max_concurrency INTEGER NOT NULL DEFAULT 0,
    probe_interval_seconds INTEGER NOT NULL DEFAULT 0,
    probe_model TEXT,
    metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    probe_prompt TEXT NOT NULL DEFAULT '',
    probe_as_claude_code BOOLEAN NOT NULL DEFAULT FALSE,
    client_type TEXT NOT NULL DEFAULT '',
    suspended_until_ms BIGINT,
    dynamic_group_enabled BOOLEAN NOT NULL DEFAULT TRUE
);

-- An existing pre-preferences installation may have only the original fields.
ALTER TABLE subpilot_channel_configs ADD COLUMN IF NOT EXISTS dynamic_group_enabled BOOLEAN NOT NULL DEFAULT TRUE;
