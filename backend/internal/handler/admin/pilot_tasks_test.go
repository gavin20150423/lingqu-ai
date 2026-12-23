//go:build unit

package admin

import (
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

func TestPilotQualityTaskUsesPlanEvidence(t *testing.T) {
	next := time.Unix(500, 0)
	score := 68
	plans := []service.QualityPlan{
		{Enabled: true, Participating: false, Next: &next, QualityReport: service.QualityReport{History: []service.QualitySample{
			{CheckedAt: time.Unix(100, 0), Score: &score},
			{CheckedAt: time.Unix(200, 0), Status: "invalid"},
		}}},
		{Enabled: false, Participating: true, QualityReport: service.QualityReport{History: []service.QualitySample{
			{CheckedAt: time.Unix(400, 0), Status: "unscored"},
			{CheckedAt: time.Unix(300, 0), Status: "judge_failed"},
		}}},
	}
	result := qualityTask(plans, nil)
	require.False(t, result.Enabled)
	require.Zero(t, result.NextAt)
	require.Equal(t, "success", result.Last.Status)
	require.Zero(t, result.Last.StartedAt)
	require.Equal(t, int64(400), result.Last.FinishedAt)
	require.Equal(t, "partial", result.History[1].Status)
	require.Equal(t, "failed", result.History[2].Status)
	require.Contains(t, result.History[3].Message, "68 分")
	plans[0].Participating = true
	result = qualityTask(plans, nil)
	require.True(t, result.Enabled)
	require.Equal(t, next.Unix(), result.NextAt)
	require.False(t, result.CanRun)
	require.False(t, result.CanToggle)
	require.False(t, qualityTask(nil, service.ErrChannelMonitorDisabled).Available)
}
