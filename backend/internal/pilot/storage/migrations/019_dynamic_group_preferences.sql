-- Keep dynamic-group membership and account preferences owned by SubPilot.
ALTER TABLE subpilot_channel_configs
    ADD COLUMN IF NOT EXISTS dynamic_group_enabled BOOLEAN NOT NULL DEFAULT TRUE;

CREATE INDEX IF NOT EXISTS idx_subpilot_channel_configs_dynamic_group
    ON subpilot_channel_configs (account_id, dynamic_group_enabled);

-- Image-generation accounts use hand-entered costs. Existing image-group
-- members are opted out once; ordinary accounts remain enabled by default.
UPDATE subpilot_channel_configs cfg
SET dynamic_group_enabled = FALSE,
    updated_at = now()
WHERE EXISTS (
    SELECT 1
    FROM account_groups ag
    JOIN groups image_group ON image_group.id = ag.group_id
    WHERE ag.account_id::text = cfg.account_id
      AND image_group.deleted_at IS NULL
      AND image_group.name ~* '(image|生图)'
);

CREATE OR REPLACE FUNCTION dynamic_rate_group_account_allowed(
    p_account_id BIGINT,
    p_rate NUMERIC
)
RETURNS BOOLEAN
LANGUAGE sql
STABLE
AS $$
    SELECT COALESCE((
        SELECT cfg.dynamic_group_enabled
        FROM subpilot_channel_configs cfg
        WHERE cfg.account_id = p_account_id::text
        LIMIT 1
    ), TRUE)
    AND NOT EXISTS (
        SELECT 1
        FROM account_groups image_membership
        JOIN groups image_group ON image_group.id = image_membership.group_id
        WHERE image_membership.account_id = p_account_id
          AND image_group.deleted_at IS NULL
          AND image_group.name ~* '(image|生图)'
    )
    AND p_rate IS NOT NULL;
$$;

CREATE OR REPLACE FUNCTION dynamic_rate_group_effective_rate(
    p_account_id BIGINT,
    p_default NUMERIC
)
RETURNS NUMERIC
LANGUAGE sql
STABLE
AS $$
    SELECT COALESCE(
        (SELECT NULLIF(cfg.cost_cny_per_official_usd, 0)
         FROM subpilot_channel_configs cfg
         WHERE cfg.account_id = p_account_id::text
         LIMIT 1),
        p_default
    );
$$;

CREATE OR REPLACE FUNCTION sync_dynamic_rate_group(p_group_id BIGINT)
RETURNS VOID
LANGUAGE plpgsql
AS $$
BEGIN
    DELETE FROM account_groups ag
    USING groups g, accounts a
    WHERE ag.group_id = g.id
      AND ag.account_id = a.id
      AND g.id = p_group_id
      AND ag.auto_managed = TRUE
      AND (
          NOT g.auto_assign_accounts_by_rate
          OR g.auto_assign_max_rate IS NULL
          OR g.deleted_at IS NOT NULL
          OR a.deleted_at IS NOT NULL
          OR a.platform IS DISTINCT FROM g.platform
          OR NOT dynamic_rate_group_account_allowed(
              a.id,
              dynamic_rate_group_effective_rate(a.id, a.rate_multiplier)
          )
      );

    INSERT INTO account_groups (account_id, group_id, priority, created_at, auto_managed)
    SELECT a.id, g.id, 50, now(), TRUE
    FROM accounts a
    CROSS JOIN groups g
    WHERE g.id = p_group_id
      AND g.auto_assign_accounts_by_rate = TRUE
      AND g.auto_assign_max_rate IS NOT NULL
      AND g.deleted_at IS NULL
      AND a.deleted_at IS NULL
      AND a.platform = g.platform
      AND dynamic_rate_group_account_allowed(
          a.id,
          dynamic_rate_group_effective_rate(a.id, a.rate_multiplier)
      )
      AND dynamic_rate_group_effective_rate(a.id, a.rate_multiplier) <= g.auto_assign_max_rate
    ON CONFLICT (account_id, group_id)
    DO UPDATE SET auto_managed = TRUE;
END;
$$;

CREATE OR REPLACE FUNCTION sync_dynamic_rate_group_account(p_account_id BIGINT)
RETURNS VOID
LANGUAGE plpgsql
AS $$
DECLARE
    group_row RECORD;
    account_row RECORD;
    effective_rate NUMERIC;
BEGIN
    SELECT id, platform, rate_multiplier, deleted_at INTO account_row
    FROM accounts WHERE id = p_account_id;

    IF NOT FOUND THEN
        DELETE FROM account_groups WHERE account_id = p_account_id AND auto_managed = TRUE;
        RETURN;
    END IF;

    FOR group_row IN
        SELECT id, platform, auto_assign_accounts_by_rate, auto_assign_max_rate, deleted_at
        FROM groups
        WHERE auto_assign_accounts_by_rate = TRUE OR EXISTS (
            SELECT 1 FROM account_groups ag
            WHERE ag.group_id = groups.id AND ag.account_id = p_account_id AND ag.auto_managed = TRUE
        )
    LOOP
        effective_rate := dynamic_rate_group_effective_rate(account_row.id, account_row.rate_multiplier);
        IF group_row.auto_assign_accounts_by_rate
           AND group_row.auto_assign_max_rate IS NOT NULL
           AND group_row.deleted_at IS NULL
           AND account_row.deleted_at IS NULL
           AND account_row.platform = group_row.platform
           AND dynamic_rate_group_account_allowed(account_row.id, effective_rate)
           AND effective_rate <= group_row.auto_assign_max_rate THEN
            INSERT INTO account_groups (account_id, group_id, priority, created_at, auto_managed)
            VALUES (p_account_id, group_row.id, 50, now(), TRUE)
            ON CONFLICT (account_id, group_id) DO UPDATE SET auto_managed = TRUE;
        ELSE
            DELETE FROM account_groups
            WHERE account_id = p_account_id AND group_id = group_row.id AND auto_managed = TRUE;
        END IF;
    END LOOP;
END;
$$;

CREATE OR REPLACE FUNCTION sync_dynamic_rate_group_trigger()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
BEGIN
    PERFORM sync_dynamic_rate_group(NEW.id);
    RETURN NEW;
END;
$$;

CREATE OR REPLACE FUNCTION sync_dynamic_rate_groups_for_account()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
BEGIN
    PERFORM sync_dynamic_rate_group_account(NEW.id);
    RETURN NEW;
END;
$$;

CREATE OR REPLACE FUNCTION sync_dynamic_rate_groups_for_channel_config()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
BEGIN
    PERFORM sync_dynamic_rate_group_account(NEW.account_id::BIGINT);
    RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS trg_sync_dynamic_rate_group ON groups;
CREATE TRIGGER trg_sync_dynamic_rate_group
AFTER INSERT OR UPDATE OF platform, auto_assign_accounts_by_rate, auto_assign_max_rate, deleted_at
ON groups FOR EACH ROW EXECUTE FUNCTION sync_dynamic_rate_group_trigger();

DROP TRIGGER IF EXISTS trg_sync_dynamic_rate_groups_for_account ON accounts;
CREATE TRIGGER trg_sync_dynamic_rate_groups_for_account
AFTER INSERT OR UPDATE OF platform, rate_multiplier, deleted_at
ON accounts FOR EACH ROW EXECUTE FUNCTION sync_dynamic_rate_groups_for_account();

DROP TRIGGER IF EXISTS trg_sync_dynamic_rate_groups_for_channel_config ON subpilot_channel_configs;
CREATE TRIGGER trg_sync_dynamic_rate_groups_for_channel_config
AFTER INSERT OR UPDATE OF cost_cny_per_official_usd, dynamic_group_enabled
ON subpilot_channel_configs FOR EACH ROW EXECUTE FUNCTION sync_dynamic_rate_groups_for_channel_config();

DO $$
DECLARE group_id BIGINT;
BEGIN
    FOR group_id IN SELECT id FROM groups WHERE auto_assign_accounts_by_rate AND deleted_at IS NULL LOOP
        PERFORM sync_dynamic_rate_group(group_id);
    END LOOP;
END;
$$;
