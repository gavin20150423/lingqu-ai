package admin

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

type reloadTestReader struct {
	service.ChannelRepository
	err error
}

func (r *reloadTestReader) ReadChannelSnapshot(context.Context) ([]service.Channel, map[int64]string, error) {
	return []service.Channel{{ID: 1, Name: "private-channel"}}, map[int64]string{}, r.err
}

func TestConfigReloadReportsAppliedRevisionOnly(t *testing.T) {
	require.Nil(t, activePilot.Load())
	previous := expectedPilot.Swap(nil)
	t.Cleanup(func() { expectedPilot.Store(previous) })
	source := &reloadTestReader{}
	r := NewConfigReloader(service.NewChannelService(source, nil, nil, nil, nil))
	ctx := context.Background()
	first, err := r.Reload(ctx)
	require.NoError(t, err)
	result, ok := first.(reloadResult)
	require.True(t, ok)
	require.True(t, result.Applied)
	require.Equal(t, uint64(1), result.Revision)
	require.Equal(t, "disabled_or_external", result.Pilot)
	require.Equal(t, 1, result.Channels)
	require.Contains(t, result.RestartRequired, "database")
	require.Contains(t, result.RestartRequired, "secrets")
	require.NotEmpty(t, result.AppliedAt)
	body, err := json.Marshal(first)
	require.NoError(t, err)
	require.NotContains(t, string(body), "private-channel")
	source.err = errors.New("private connection string")
	failed, err := r.Reload(ctx)
	require.Error(t, err)
	require.NotContains(t, err.Error(), "private")
	result, ok = failed.(reloadResult)
	require.True(t, ok)
	require.False(t, result.Applied)
	require.Equal(t, "channels", result.Stage)
	require.Equal(t, uint64(1), result.Revision)
	require.Empty(t, result.AppliedAt)
	source.err = nil
	expectedPilot.Store(&pilotRequirements{dispatch: true})
	failed, err = r.Reload(ctx)
	require.Error(t, err)
	result, ok = failed.(reloadResult)
	require.True(t, ok)
	require.Equal(t, "ownership", result.Stage)
	expectedPilot.Store(nil)
	second, err := r.Reload(ctx)
	require.NoError(t, err)
	result, ok = second.(reloadResult)
	require.True(t, ok)
	require.Equal(t, uint64(2), result.Revision)
}
