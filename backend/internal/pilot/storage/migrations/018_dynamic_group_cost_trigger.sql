-- The pricing configuration is owned by SubPilot, while dynamic memberships are
-- maintained by the shared gavin2api database functions when available.
DO $$
DECLARE
    group_id BIGINT;
BEGIN
    IF to_regclass('public.subpilot_channel_configs') IS NOT NULL
       AND to_regprocedure('sync_dynamic_rate_groups_for_channel_config()') IS NOT NULL THEN
        EXECUTE 'DROP TRIGGER IF EXISTS trg_sync_dynamic_rate_groups_for_channel_config ON subpilot_channel_configs';
        EXECUTE '
            CREATE TRIGGER trg_sync_dynamic_rate_groups_for_channel_config
            AFTER INSERT OR UPDATE OF cost_cny_per_official_usd
            ON subpilot_channel_configs
            FOR EACH ROW
            EXECUTE FUNCTION sync_dynamic_rate_groups_for_channel_config()';
        FOR group_id IN SELECT id FROM groups WHERE auto_assign_accounts_by_rate AND deleted_at IS NULL LOOP
            PERFORM sync_dynamic_rate_group(group_id);
        END LOOP;
    END IF;
END;
$$;
