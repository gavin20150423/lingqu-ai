package service

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type chatMetricsStub struct {
	UsageLogRepository
	calls int
	group int64
	span  time.Duration
}

func (r *chatMetricsStub) GetChatModelMetrics(_ context.Context, group int64, models []string, start, end time.Time, enabled bool) ([]ChatModelMetric, error) {
	r.calls++
	r.group = group
	r.span = end.Sub(start)
	metric := ChatModelMetric{Model: models[0]}
	if enabled {
		rate := 0.75
		metric.SuccessRate = &rate
	}
	return []ChatModelMetric{metric}, nil
}

func TestChatModelMetricsIsolation(t *testing.T) {
	repo := &chatMetricsStub{}
	s := NewUsageService(repo, nil, nil, nil)
	query := func(group int64, models []string, enabled bool) []ChatModelMetric {
		t.Helper()
		result, err := s.ChatModelMetrics(context.Background(), group, models, enabled)
		require.NoError(t, err)
		return result
	}
	require.Empty(t, query(1, nil, true))
	require.Equal(t, 0, repo.calls)
	models := []string{"public"}
	require.Equal(t, 0.75, *query(1, models, true)[0].SuccessRate)
	require.Equal(t, 24*time.Hour, repo.span)
	require.Len(t, query(1, models, true), 1)
	require.Equal(t, 1, repo.calls)
	require.Len(t, query(2, models, true), 1)
	require.Equal(t, int64(2), repo.group)
	require.Equal(t, "other", query(1, []string{"other"}, true)[0].Model)
	got := query(1, []string{"other"}, false)
	require.Equal(t, 4, repo.calls)
	raw, err := json.Marshal(got)
	require.NoError(t, err)
	require.JSONEq(t, `[{"model":"other","success_rate":null,"avg_ms":null,"ttft_ms":null}]`, string(raw))
}
