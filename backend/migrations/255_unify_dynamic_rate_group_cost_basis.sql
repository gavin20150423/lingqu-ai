-- 动态速率分组：A/B 两套成员同步规则统一为「成本价」单一口径。
--
-- 背景（2026-12-01，账号 1036 xrelayai-0035 在多个动态分组里「一会有一会没有」）：
-- 生产库同时存在两套账号-动态分组同步逻辑，且用**两个不同量纲的价格字段**判断，互相覆盖：
--   A. sync_dynamic_rate_group / sync_dynamic_rate_groups_for_account（213/251/252，本仓库内）
--      用 accounts.rate_multiplier（计费倍率，正常为 1.0）比 auto_assign_max_rate
--      （成本价门槛，如 0.06/0.09）。量纲不同，1.0 恒大于门槛 → A 每次都把号删除。
--   B. sync_dynamic_rate_group_account（生产库直接手工加入，未进本仓库）
--      用 subpilot_channel_configs.cost_cny_per_official_usd（实际成本价）比门槛 → 每次都插回。
--
-- 于是只要 accounts 或 subpilot_channel_configs 任一被更新，对应触发器就删/插同一个绑定。
-- 实测：19 条 auto_managed 绑定中，按 rate_multiplier 判 0 条合法、按成本价判 19 条全合法
-- （100% 自相矛盾），6 个「成本低但 rate=1.0」的好号反复进出组（833/865/1034/1035/1036/1062）。
--
-- 修法（最小外科手术）：不改函数结构，只把 A 链两处「价格比较」与「allowed 判定」换成
-- 与 B 链完全一致的表达——成本价（dynamic_rate_group_effective_rate）+ 允许判定
-- （dynamic_rate_group_account_allowed，含 image 组排除与 dynamic_group_enabled 开关）。
-- 保留 251 的 active + schedulable 过滤。改完后 A ≡ B，无论哪张表被更新，结果都一致、幂等。
--
-- 为什么不删 B：B 也在生产跑，删它需要额外 DROP TRIGGER；保留两套但口径一致最安全
-- （任一侧触发都收敛到同一结果）。B 的函数若不存在则创建，保证本迁移可独立成立。

-- 1) 统一"有效费率"与"账号是否允许进动态组"（与 B 链一致）。
CREATE OR REPLACE FUNCTION dynamic_rate_group_effective_rate(p_account_id bigint, p_default numeric)
RETURNS numeric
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

CREATE OR REPLACE FUNCTION dynamic_rate_group_account_allowed(p_account_id bigint, p_rate numeric)
RETURNS boolean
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

-- 2) A 链：分组级同步。结构照 251，仅把「直接用 rate_multiplier 比门槛」的判定
--    换成成本价口径（dynamic_rate_group_effective_rate）+ allowed 判定。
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
      AND (
          (ag.auto_managed = TRUE AND NOT g.auto_assign_accounts_by_rate)
          OR (
              g.auto_assign_accounts_by_rate = TRUE
              AND (g.auto_assign_max_rate IS NULL
                   OR g.deleted_at IS NOT NULL
                   OR a.deleted_at IS NOT NULL
                   OR a.platform IS DISTINCT FROM g.platform
                   OR dynamic_rate_group_effective_rate(a.id, a.rate_multiplier) > g.auto_assign_max_rate
                   OR NOT dynamic_rate_group_account_allowed(a.id, dynamic_rate_group_effective_rate(a.id, a.rate_multiplier))
                   OR a.status IS DISTINCT FROM 'active'
                   OR a.schedulable = FALSE)
          )
      );

    INSERT INTO account_groups (account_id, group_id, priority, created_at, auto_managed)
    SELECT a.id, g.id, 50, NOW(), TRUE
    FROM accounts a
    CROSS JOIN groups g
    WHERE g.id = p_group_id
      AND g.auto_assign_accounts_by_rate = TRUE
      AND g.auto_assign_max_rate IS NOT NULL
      AND g.deleted_at IS NULL
      AND a.deleted_at IS NULL
      AND a.platform = g.platform
      AND dynamic_rate_group_effective_rate(a.id, a.rate_multiplier) <= g.auto_assign_max_rate
      AND dynamic_rate_group_account_allowed(a.id, dynamic_rate_group_effective_rate(a.id, a.rate_multiplier))
      AND a.status = 'active'
      AND a.schedulable = TRUE
    ON CONFLICT (account_id, group_id)
    DO UPDATE SET auto_managed = TRUE;
END;
$$;

-- 3) A 链：账号级触发器同步。结构照 251，同样换成成本价口径 + allowed 判定。
CREATE OR REPLACE FUNCTION sync_dynamic_rate_groups_for_account()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
BEGIN
    DELETE FROM account_groups ag
    USING groups g
    WHERE ag.account_id = NEW.id
      AND ag.group_id = g.id
      AND (
          (ag.auto_managed = TRUE AND NOT g.auto_assign_accounts_by_rate)
          OR (
              g.auto_assign_accounts_by_rate = TRUE
              AND (g.auto_assign_max_rate IS NULL
                   OR g.deleted_at IS NOT NULL
                   OR NEW.deleted_at IS NOT NULL
                   OR NEW.platform IS DISTINCT FROM g.platform
                   OR dynamic_rate_group_effective_rate(NEW.id, NEW.rate_multiplier) > g.auto_assign_max_rate
                   OR NOT dynamic_rate_group_account_allowed(NEW.id, dynamic_rate_group_effective_rate(NEW.id, NEW.rate_multiplier))
                   OR NEW.status IS DISTINCT FROM 'active'
                   OR NEW.schedulable = FALSE)
          )
      );

    INSERT INTO account_groups (account_id, group_id, priority, created_at, auto_managed)
    SELECT NEW.id, g.id, 50, NOW(), TRUE
    FROM groups g
    WHERE g.auto_assign_accounts_by_rate = TRUE
      AND g.auto_assign_max_rate IS NOT NULL
      AND g.deleted_at IS NULL
      AND NEW.deleted_at IS NULL
      AND NEW.platform = g.platform
      AND dynamic_rate_group_effective_rate(NEW.id, NEW.rate_multiplier) <= g.auto_assign_max_rate
      AND dynamic_rate_group_account_allowed(NEW.id, dynamic_rate_group_effective_rate(NEW.id, NEW.rate_multiplier))
      AND NEW.status = 'active'
      AND NEW.schedulable = TRUE
    ON CONFLICT (account_id, group_id)
    DO UPDATE SET auto_managed = TRUE;
    RETURN NEW;
END;
$$;

-- 4) B 链账号级函数（若不存在则建），与上面完全同口径，保证两条链结果一致。
CREATE OR REPLACE FUNCTION sync_dynamic_rate_group_account(p_account_id bigint)
RETURNS void
LANGUAGE plpgsql
AS $$
DECLARE
    group_row RECORD;
    account_row RECORD;
    effective_rate NUMERIC;
BEGIN
    SELECT id, platform, rate_multiplier, status, schedulable, deleted_at INTO account_row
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
           AND account_row.status = 'active'
           AND account_row.schedulable = TRUE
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

-- 5) 存量重算：按统一口径刷新所有动态分组，「一会有一会没有」立即收敛。
DO $$
DECLARE
    gid BIGINT;
BEGIN
    FOR gid IN
        SELECT id FROM groups
        WHERE auto_assign_accounts_by_rate = TRUE AND deleted_at IS NULL
    LOOP
        PERFORM sync_dynamic_rate_group(gid);
    END LOOP;
END;
$$;
