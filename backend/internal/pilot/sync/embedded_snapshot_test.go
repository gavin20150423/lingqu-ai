package sync

import (
	"context"
	"testing"

	httpapi "github.com/Wei-Shaw/sub2api/internal/pilot/http"
)

type editDuringLoad struct {
	state        snapshotState
	beforeReturn func()
}

func (l *editDuringLoad) LoadAll(context.Context) (snapshotState, error) {
	if l.beforeReturn != nil {
		l.beforeReturn()
	}
	return l.state, nil
}

func TestConcurrentConfigChangeWinsOverOldSnapshot(t *testing.T) {
	loader := &editDuringLoad{state: newSnapshotWithGroup("group-a", candidate("acct-1", "openai"))}
	cache := NewSnapshotCache(CacheConfig{DataLoader: loader})
	ctx := context.Background()
	if err := cache.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	loader.beforeReturn = func() {
		cfg := defaultGroupConfig("group-a")
		cfg.ForcedAccountID = "acct-1"
		cache.ApplyGroupConfig(cfg)
		cache.ApplyRuntimeConfig(httpapi.RuntimeConfigDTO{DispatchEnabled: true})
		cache.ApplyChannelScheduling("acct-1", false)
	}
	if err := cache.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	snap, err := cache.Snapshot(ctx, httpapi.SnapshotQuery{GroupID: "group-a", Platform: "openai"})
	if err != nil || snap.DispatchDisabled || snap.GroupConfig.ForcedAccountID != "acct-1" || len(snap.Candidates) != 1 || snap.Candidates[0].Enabled {
		t.Fatal("accepted administration change was replaced by stale data")
	}
}
