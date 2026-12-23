package sync

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

// TestLoadGroupsAndAPIKeysToleratesGrouplessKey 锁死 2026-09-27 起的生产事故：
//
//	api_keys.group_id 允许 NULL（后台建的"无分组"密钥）。当一条这样的密钥存在时，
//	`SELECT id::text, group_id::text FROM api_keys` 会在 rows.Scan 时抛
//	"converting NULL to string is unsupported"，loadGroupsAndAPIKeys 整段失败 →
//	snapshot refresh failed → 调度器一直吃旧快照，且任何新容器都 ready 不了
//	（候选预验证因此被挡住，生产看起来却"健康"因为它早就 ready 了）。
//
// SQL 用 COALESCE 将缺失的分组 ID 映射为空字符串，保留无分组密钥。
func TestLoadGroupsAndAPIKeysToleratesGrouplessKey(t *testing.T) {
	db, mock := newMockDB(t)

	groupRows := sqlmock.NewRows([]string{"id", "name"}).
		AddRow("16", "jp-cc max").
		AddRow("8", "ccmax-claude")
	mock.ExpectQuery(`SELECT id::text, COALESCE\(name, ''\) FROM groups`).
		WillReturnRows(groupRows)

	// key 206 的 group_id 在库里是 NULL；COALESCE 发生在数据库侧，所以这里喂
	// 的是 COALESCE 之后的结果（空串）。真正的回归防线是下面那条 ExpectQuery
	// 的正则——它把 SQL 文本钉死为 COALESCE(...)，谁把修复回退成 group_id::text
	// 这个用例就会失败。
	keyRows := sqlmock.NewRows([]string{"id", "group_id"}).
		AddRow("206", "").
		AddRow("32", "16")
	mock.ExpectQuery(`SELECT id::text, COALESCE\(group_id::text, ''\) FROM api_keys`).
		WillReturnRows(keyRows)

	loader := &DBLoader{db: db, now: time.Now, metricsTTL: time.Minute}
	groups, apiKeyMap, err := loader.loadGroupsAndAPIKeys(context.Background())
	if err != nil {
		t.Fatalf("无分组密钥不应导致快照加载失败：%v", err)
	}
	if len(groups) != 2 {
		t.Fatalf("groups=%d, want 2", len(groups))
	}
	if got := apiKeyMap["206"]; got != "" {
		t.Fatalf("无分组密钥应映射为空串，得到 %q", got)
	}
	if got := apiKeyMap["32"]; got != "16" {
		t.Fatalf("api_keys[32]=%q, want 16", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sqlmock 未满足：%v", err)
	}
}
