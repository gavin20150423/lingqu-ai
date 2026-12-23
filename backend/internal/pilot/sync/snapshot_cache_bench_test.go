package sync

import (
	"context"
	"fmt"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pilot/core"
	httpapi "github.com/Wei-Shaw/sub2api/internal/pilot/http"
)

// makeLargeSnapshot 构造一个较大快照（多分组、每分组多账号），用于衡量
// select 热路径读内存快照的耗时，确认它处于微秒级且不触发任何 DB 查询。
func makeLargeSnapshot() snapshotState {
	state := snapshotState{
		groupByID:     map[string]*groupSnapshot{},
		apiKeyToGroup: map[string]string{},
	}
	for g := 0; g < 5; g++ {
		groupID := fmt.Sprintf("group-%d", g)
		byPlatform := map[string][]core.ChannelCandidate{}
		for i := 0; i < 40; i++ {
			id := fmt.Sprintf("acct-%d-%d", g, i)
			c := core.ChannelCandidate{
				AccountID:      id,
				Name:           id,
				Platform:       "openai",
				GroupIDs:       []string{groupID},
				Enabled:        true,
				HealthStatus:   core.HealthHealthy,
				MaxConcurrency: 10,
				SuccessRate24h: 0.99,
			}
			byPlatform["openai"] = append(byPlatform["openai"], c)
		}
		state.groupByID[groupID] = &groupSnapshot{
			groupID:              groupID,
			groupConfig:          defaultGroupConfig(groupID),
			candidatesByPlatform: byPlatform,
		}
		state.apiKeyToGroup[fmt.Sprintf("key-%d", g)] = groupID
	}
	return state
}

func BenchmarkSnapshotHotPath(b *testing.B) {
	loader := &fakeLoader{state: makeLargeSnapshot()}
	cache := NewSnapshotCache(CacheConfig{DataLoader: loader})
	if err := cache.Refresh(context.Background()); err != nil {
		b.Fatalf("refresh: %v", err)
	}
	query := httpapi.SnapshotQuery{GroupID: "group-0", Platform: "openai"}
	ctx := context.Background()

	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := cache.Snapshot(ctx, query); err != nil {
			b.Fatalf("Snapshot: %v", err)
		}
	}
}
