-- Optional, per-plan review through an administrator-owned gateway key.
-- A revoked/deleted review key must not silently switch to a different payer.
ALTER TABLE channel_quality_plans
    ADD COLUMN IF NOT EXISTS judge_key_id BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS judge_group_id BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS judge_model VARCHAR(160) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS scale_id UUID NOT NULL DEFAULT gen_random_uuid();
