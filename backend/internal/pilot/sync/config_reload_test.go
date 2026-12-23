package sync

import (
	"context"
	"errors"
	"testing"

	httpapi "github.com/Wei-Shaw/sub2api/internal/pilot/http"
	"github.com/stretchr/testify/require"
)

func TestSnapshotReloadConflictRetainsAdminEdit(t *testing.T) {
	ctx := context.Background()
	loader := &fakeLoader{state: newSnapshotWithGroup("group-a", candidate("account-a", "openai"))}
	c := NewSnapshotCache(CacheConfig{DataLoader: loader})
	require.NoError(t, c.Refresh(ctx))
	old := c.current.Load()
	loader.state = newSnapshotWithGroup("group-b", candidate("account-b", "openai"))
	publish := func(commit func() error) error { return commit() }
	require.Error(t, c.Reload(ctx, func(func() error) error { return errors.New("channel conflict") }))
	require.Same(t, old, c.current.Load())
	require.Error(t, c.Reload(ctx, func(commit func() error) error {
		c.ApplyRuntimeConfig(httpapi.RuntimeConfigDTO{DispatchEnabled: true})
		return commit()
	}))
	require.True(t, c.current.Load().runtimeConfig.DispatchEnabled)
	require.Contains(t, c.current.Load().groupByID, "group-a")
	require.NoError(t, c.Reload(ctx, publish))
	require.Contains(t, c.current.Load().groupByID, "group-b")
	current := c.current.Load()
	loader.state = snapshotState{}
	require.Error(t, c.Reload(ctx, publish))
	loader.err = errors.New("load failure")
	require.Error(t, c.Reload(ctx, publish))
	require.Same(t, current, c.current.Load())
}
