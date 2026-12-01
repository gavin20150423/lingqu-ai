package migrations

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestMigration255UnifiesDynamicGroupPriceBasis 锁住「动态分组按成本价单一判定」。
//
// 背景（2026-12-01，账号 1036 xrelayai-0035 在多个动态分组里一会有一会没有）：
// 213/251/252 的系统函数用 accounts.rate_multiplier（计费倍率，正常 1.0）比
// auto_assign_max_rate（成本价门槛 0.06/0.09），另一套生产手工加入的 B 链用
// cost_cny_per_official_usd 比同一门槛。两种量纲互相打架 → 绑定反复删插。
// 255 把两条链统一为成本价口径。
func TestMigration255UnifiesDynamicGroupPriceBasis(t *testing.T) {
	content, err := FS.ReadFile("255_unify_dynamic_rate_group_cost_basis.sql")
	require.NoError(t, err)
	sql := string(content)

	// 必须提供统一的成本价口径函数，并让 A 链旧函数改用它们。
	require.Contains(t, sql, "FUNCTION dynamic_rate_group_effective_rate")
	require.Contains(t, sql, "cost_cny_per_official_usd")
	require.Contains(t, sql, "FUNCTION dynamic_rate_group_account_allowed")

	// 覆盖 A 链两个函数（CREATE OR REPLACE 生效于 213/251 的定义）。
	require.Contains(t, sql, "FUNCTION sync_dynamic_rate_group(")
	require.Contains(t, sql, "FUNCTION sync_dynamic_rate_groups_for_account()")

	// 关键回归：不得再出现裸的 rate_multiplier 直比门槛，必须经 effective_rate。
	require.NotContains(t, sql, "a.rate_multiplier <= g.auto_assign_max_rate")
	require.NotContains(t, sql, "NEW.rate_multiplier <= g.auto_assign_max_rate")
	require.Contains(t, sql, "dynamic_rate_group_effective_rate(a.id, a.rate_multiplier) <= g.auto_assign_max_rate")
	require.Contains(t, sql, "dynamic_rate_group_effective_rate(NEW.id, NEW.rate_multiplier) <= g.auto_assign_max_rate")

	// 251 的可用性过滤必须保留。
	require.Contains(t, sql, "a.status = 'active'")
	require.Contains(t, sql, "a.schedulable = TRUE")
	require.Contains(t, sql, "NEW.status = 'active'")

	// 本迁移只 CREATE OR REPLACE 函数（252 的触发器已存在、监听列正确），不重建触发器。
	require.NotContains(t, sql, "CREATE TRIGGER trg_sync_dynamic_rate_groups_for_account")

	// 必须带存量重算，让既有绑定立即收敛。
	require.Contains(t, sql, "PERFORM sync_dynamic_rate_group(gid)")
}

// TestMigration255LeavesHistoricalFilesIntact 守护「不许改已应用的迁移文件」。
// 213/251/252 已在生产执行，只能在 255 里 CREATE OR REPLACE 覆盖其函数。
func TestMigration255LeavesHistoricalFilesIntact(t *testing.T) {
	for _, name := range []string{
		"213_dynamic_rate_groups.sql",
		"251_dynamic_rate_group_skip_disabled_accounts.sql",
		"252_dynamic_rate_group_trigger_watches_availability.sql",
	} {
		content, err := FS.ReadFile(name)
		require.NoError(t, err)
		require.Contains(t, string(content), "rate_multiplier",
			"historical migration %s must not be edited in place", name)
	}
}
