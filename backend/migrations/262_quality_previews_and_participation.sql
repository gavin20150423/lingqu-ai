-- Enrollment is opt-in, independent from the saved schedule. Existing plans
-- retain their settings and published history but do not incur new charges.
ALTER TABLE channel_quality_plans
    ADD COLUMN IF NOT EXISTS participating BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS previews JSONB NOT NULL DEFAULT '{}'::jsonb;

UPDATE channel_quality_plans p SET queued_at=NULL, next_run_at=NULL,
    history=(SELECT COALESCE(jsonb_agg(s.item ORDER BY s.n), '[]'::jsonb)
             FROM jsonb_array_elements(p.history) WITH ORDINALITY AS s(item,n)
             WHERE s.n <= 12)
WHERE NOT participating;

CREATE INDEX IF NOT EXISTS channel_quality_owner_group_idx
    ON channel_quality_plans (owner_id,group_id);
