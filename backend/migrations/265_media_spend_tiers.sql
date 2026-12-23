-- Preserve explicit assignments made before automatic levels existed.
ALTER TABLE media_plans ADD COLUMN IF NOT EXISTS min_spend NUMERIC(16,2);
UPDATE media_plans SET min_spend = CASE tier WHEN 'vip' THEN 100 WHEN 'svip' THEN 500 ELSE 0 END
WHERE min_spend IS NULL;
ALTER TABLE media_plans ALTER COLUMN min_spend SET NOT NULL;

ALTER TABLE media_members ADD COLUMN IF NOT EXISTS tier_mode TEXT CHECK (tier_mode IN ('auto','manual'));
ALTER TABLE media_members ADD COLUMN IF NOT EXISTS consent_tier TEXT REFERENCES media_plans(tier);
UPDATE media_members
SET tier_mode = CASE WHEN tier = 'normal' THEN 'auto' ELSE 'manual' END,
    consent_tier = CASE WHEN consent_revision IS NOT NULL THEN tier END
WHERE tier_mode IS NULL;
ALTER TABLE media_members ALTER COLUMN tier_mode SET DEFAULT 'auto', ALTER COLUMN tier_mode SET NOT NULL;

-- Keep only the positive model spend total when history is pruned. No extra
-- trigger, transaction or counter lock on the live usage insert/settlement path.
CREATE TABLE IF NOT EXISTS media_archived_spend (
    user_id BIGINT PRIMARY KEY,
    amount NUMERIC(32,10) NOT NULL CHECK (amount >= 0)
);
CREATE OR REPLACE FUNCTION media_keep_archived_spend() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO media_archived_spend(user_id, amount)
    SELECT user_id, SUM(actual_cost) FROM removed_usage
    WHERE actual_cost > 0 GROUP BY user_id ORDER BY user_id
    ON CONFLICT (user_id) DO UPDATE SET amount = media_archived_spend.amount + EXCLUDED.amount;
    RETURN NULL;
END;
$$;
DROP TRIGGER IF EXISTS usage_logs_media_archive ON usage_logs;
CREATE TRIGGER usage_logs_media_archive AFTER DELETE ON usage_logs
REFERENCING OLD TABLE AS removed_usage
FOR EACH STATEMENT EXECUTE FUNCTION media_keep_archived_spend();

-- Match the admin usage report (balance + plan consumption). Video settlements
-- are already usage rows. Neither top-ups nor frozen funds are usage rows.
-- Keep users without a media_members row visible, even before first library use.
CREATE OR REPLACE VIEW media_user_tiers AS
SELECT u.id AS user_id,
       CASE WHEN m.tier_mode = 'manual' THEN m.tier
            WHEN s.spend >= svip.min_spend THEN 'svip'
            WHEN s.spend >= vip.min_spend THEN 'vip'
            ELSE 'normal' END AS tier,
       s.spend AS lifetime_spend,
       COALESCE(m.tier_mode, 'auto') AS tier_mode
FROM users u
LEFT JOIN media_members m ON m.user_id = u.id
LEFT JOIN media_archived_spend a ON a.user_id = u.id
JOIN media_plans vip ON vip.tier = 'vip'
JOIN media_plans svip ON svip.tier = 'svip'
CROSS JOIN LATERAL (
    SELECT COALESCE(SUM(l.actual_cost), 0) + COALESCE(a.amount, 0) AS spend
    FROM usage_logs l WHERE l.user_id = u.id AND l.actual_cost > 0
) s
WHERE u.deleted_at IS NULL;
