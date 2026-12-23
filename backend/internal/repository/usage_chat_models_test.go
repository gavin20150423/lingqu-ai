package repository

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

func TestChatModelMetricsQuery(t *testing.T) {
	db, mock := newSQLMock(t)
	repo := &usageLogRepository{sql: db}
	end := time.Now().UTC()
	start := end.Add(-24 * time.Hour)
	cols := []string{"model", "success_rate", "avg_ms", "ttft_ms"}
	mock.ExpectQuery(`FROM usage_logs ul WHERE ul.group_id = \$1 .*ul.actual_cost > 0 .*ul.actual_cost = 0 AND ul.output_tokens > 0.*FROM ops_error_logs e WHERE \$5::boolean AND e.group_id = \$1 .*NOT e.is_count_tokens .*e.status_code >= 400 .*SELECT DISTINCT ON .*request_key, success ASC`).
		WithArgs(int64(7), start, end, `{"a","b"}`, true).
		WillReturnRows(sqlmock.NewRows(cols).AddRow("a", 0.5, 200.5, 11).AddRow("b", 0, nil, nil))
	got, err := repo.GetChatModelMetrics(context.Background(), 7, []string{"a", "b"}, start, end, true)
	require.NoError(t, err)
	require.Len(t, got, 2)
	require.Equal(t, 0.5, *got[0].SuccessRate)
	require.Equal(t, 200.5, *got[0].AvgMS)
	require.Equal(t, 11.0, *got[0].TTFTMS)
	require.Equal(t, 0.0, *got[1].SuccessRate)
	require.Nil(t, got[1].AvgMS)
	require.Nil(t, got[1].TTFTMS)

	mock.ExpectQuery(`CASE WHEN \$5 THEN AVG`).
		WithArgs(int64(7), start, end, `{"a"}`, false).
		WillReturnRows(sqlmock.NewRows(cols).AddRow("a", nil, 80, nil))
	got, err = repo.GetChatModelMetrics(context.Background(), 7, []string{"a"}, start, end, false)
	require.NoError(t, err)
	require.Len(t, got, 1)
	require.Nil(t, got[0].SuccessRate)
	require.Equal(t, 80.0, *got[0].AvgMS)
	require.NoError(t, mock.ExpectationsWereMet())
}
