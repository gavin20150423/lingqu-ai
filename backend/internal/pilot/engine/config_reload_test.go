package engine

import (
	"context"
	"testing"

	pilotsync "github.com/Wei-Shaw/sub2api/internal/pilot/sync"
	"github.com/stretchr/testify/require"
)

func TestConfigReloadRejectsInvalidTaskBeforePublication(t *testing.T) {
	records := &jobMemory{configs: map[string]pilotsync.TaskSchedule{
		"balance": {Enabled: true, Seconds: -1},
	}, rows: make(map[string][]byte)}
	e := testJobs(t, Config{Background: true}, records)
	_, _, err := e.ReloadConfig(context.Background(), func(func() error) error {
		t.Fatal("must not publish invalid schedules")
		return nil
	})
	require.Error(t, err)
	require.Empty(t, records.rows)
	require.Equal(t, -1, records.configs["balance"].Seconds)
}
