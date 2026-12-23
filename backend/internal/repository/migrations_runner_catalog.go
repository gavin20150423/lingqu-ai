package repository

import (
	"context"
	"database/sql"
	"fmt"
)

// These data-only migrations belonged to one installation. Match filenames,
// never sequence numbers: e.g. the other two 243 files change the schema.
// The caller still verifies and records the original embedded file checksum.
// A no-op is permanent, so later adding a group cannot trigger a surprise seed.
const (
	catalogLegacy   = "236_seed_gpt_ccmax_kiro_subscription_catalog.sql"
	catalogSeed     = "239_seed_subscription_catalog_v2.sql"
	catalogCleanup  = "240_hide_misconfigured_subscription_test_groups.sql"
	catalogCurrency = "243_mark_subscription_plan_prices_cny.sql"
	catalogCopy     = "245_refresh_subscription_commercial_copy.sql"
)

// Avoid 239's instance-specific numeric fallback IDs on unrelated databases.
// Never convert an administrator's ordinary group into a subscription group.
// An installation stopped at 239 may already have 236's four GPT plans.
const catalogSourcesSQL = `
SELECT (
    SELECT count(DISTINCT g.name) FROM groups g
    JOIN account_groups ag ON ag.group_id = g.id
    JOIN accounts a ON a.id = ag.account_id AND a.deleted_at IS NULL
    WHERE g.deleted_at IS NULL AND g.name IN (
        '下游-ccmax-claude','下游-kiro-claude-90%缓','openai-plus','Gemini',
        '国模 gm x0.35','Grok','jp-image','jp-gemini-image')
) = 8 AND NOT EXISTS (
    SELECT 1 FROM groups g WHERE g.deleted_at IS NULL AND g.name IN ` + catalogNames + `
    AND NOT (
        g.name='GPT 订阅' AND g.subscription_type='subscription'
        AND NOT EXISTS (SELECT 1 FROM account_groups WHERE group_id=g.id)
        AND (SELECT count(*) FROM subscription_plans WHERE group_id=g.id)=4
        AND (SELECT count(DISTINCT name) FROM subscription_plans
             WHERE group_id=g.id AND product_name=g.name AND name IN ('入门','标准','专业','旗舰')
             AND entitlements ? 'gpt')=4
    )
)`

const catalogNames = `('CCMax Claude 订阅','Kiro Claude 订阅','GPT 订阅','Gemini 订阅',
    '国模订阅','Grok 订阅','GPT Image 2.5 订阅','GPT Image订阅','香蕉生图订阅','nano banana订阅')`

// 246 renames both image products. Treat aliases as the same logical series.
// A disabled formal plan remains a member; an unrelated or legacy plan does not.
const catalogRowsSQL = `
SELECT p.* FROM subscription_plans p
WHERE p.name IN ('Basic','Plus','Standard','Pro','Ultra') AND EXISTS (
    SELECT 1 FROM groups g
    WHERE g.id=p.group_id AND g.deleted_at IS NULL AND g.subscription_type='subscription'
    AND g.name IN ` + catalogNames + `
    AND replace(replace(g.name,'GPT Image 2.5 订阅','GPT Image订阅'),'香蕉生图订阅','nano banana订阅')
      = replace(replace(p.product_name,'GPT Image 2.5 订阅','GPT Image订阅'),'香蕉生图订阅','nano banana订阅')
)`

func executeTransactionalMigration(ctx context.Context, tx *sql.Tx, name, content string) error {
	switch name {
	case catalogLegacy, catalogSeed:
		var ready bool
		if err := tx.QueryRowContext(ctx, catalogSourcesSQL).Scan(&ready); err != nil {
			return err
		}
		if !ready {
			return nil
		}
	case catalogCleanup, "241_refresh_subscription_plan_descriptions.sql",
		"242_refresh_subscription_plan_copy.sql", catalogCurrency,
		"244_remove_price_claims_from_subscription_copy.sql", catalogCopy,
		"246_refresh_subscription_image_unit_copy.sql":
		// An empty catalog is valid. Reject a partial, duplicate, or split
		// catalog before any cleanup, price change, copy update or rename.
		var plans, groups, pairs int
		err := tx.QueryRowContext(ctx, `SELECT count(*), count(DISTINCT group_id),
			count(DISTINCT (replace(replace(product_name,'GPT Image 2.5 订阅','GPT Image订阅'),'香蕉生图订阅','nano banana订阅'),name))
			FROM (`+catalogRowsSQL+`) catalog`).Scan(&plans, &groups, &pairs)
		if err != nil {
			return err
		}
		if plans == 0 {
			return nil
		}
		if plans != 40 || groups != 8 || pairs != 40 {
			return fmt.Errorf("incomplete subscription catalog: expected 8 groups with 5 unique tiers each, found %d groups, %d plans, %d unique tiers", groups, plans, pairs)
		}

		// Limit the released statements to updatable views in this transaction.
		// 243 and the final checks in 245 otherwise include 236's retired GPT
		// plans. 240 must not retire non-subscription or account-bound groups.
		// Drop explicitly because database/sql reuses the connection on commit.
		switch name {
		case catalogCurrency, catalogCopy:
			content = "CREATE TEMP VIEW subscription_plans AS " + catalogRowsSQL + ";\n" + content + "\nDROP VIEW pg_temp.subscription_plans;"
		case catalogCleanup:
			content = `CREATE TEMP VIEW groups AS
				SELECT g.* FROM groups g WHERE g.subscription_type='subscription'
				AND NOT EXISTS (SELECT 1 FROM account_groups ag WHERE ag.group_id=g.id);
` + content + "\nDROP VIEW pg_temp.groups;"
		}
	}
	_, err := tx.ExecContext(ctx, content)
	return err
}
