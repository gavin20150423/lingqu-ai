package sync

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	httpapi "github.com/Wei-Shaw/sub2api/internal/pilot/http"
	"github.com/stretchr/testify/require"
)

type savedReviewPeriod struct{}

func (savedReviewPeriod) Match(value driver.Value) bool {
	raw, ok := value.(string)
	var doc reviewDocument
	return ok && json.Unmarshal([]byte(raw), &doc) == nil && doc.Settings != nil &&
		doc.Settings.IntervalMinutes == 0 && doc.Settings.AlertEnabled && doc.Settings.AlertThresholdPercent == 17 &&
		doc.Checked == 98 && len(doc.Items) == 1 && doc.Items[0].Status == "pending" && doc.Items[0].After == 0.43
}

func TestPilotTaskSchedulePreservesQuotesAndAlertSettings(t *testing.T) {
	db, mock := newMockDB(t)
	key := reviewPrefix + "costs"
	doc := reviewDocument{
		Settings: &httpapi.CostManagementSettingsDTO{IntervalMinutes: 35, AlertEnabled: true, AlertThresholdPercent: 17},
		Checked:  98, Items: []httpapi.PriceProposal{{ID: "q1", Status: "pending", After: 0.43}},
	}
	raw, err := json.Marshal(doc)
	require.NoError(t, err)
	mock.ExpectQuery("SELECT value FROM subpilot_runtime_settings").WithArgs(key).WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow(string(raw)))
	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO subpilot_runtime_settings").WithArgs(key).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery("SELECT value FROM subpilot_runtime_settings .* FOR UPDATE").WithArgs(key).WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow(string(raw)))
	mock.ExpectExec("INSERT INTO subpilot_runtime_settings").WithArgs(key, savedReviewPeriod{}).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO subpilot_runtime_settings").WithArgs(taskPrefix+"cost", sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	require.NoError(t, NewAdminStore(db).SaveTaskSchedule(context.Background(), "cost", TaskSchedule{Seconds: 35 * 60, Enabled: false}))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestPilotTaskScheduleBalanceDoesNotRewriteCostInterval(t *testing.T) {
	db, mock := newMockDB(t)
	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO subpilot_runtime_settings").WithArgs("channel_balance_auto_refresh_minutes", "25").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO subpilot_runtime_settings").WithArgs(taskPrefix+"balance", sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	require.NoError(t, NewAdminStore(db).SaveTaskSchedule(context.Background(), "balance", TaskSchedule{Seconds: 25 * 60, Enabled: true}))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestPilotTaskCorruptHistoryDoesNotBecomeASuccess(t *testing.T) {
	db, mock := newMockDB(t)
	mock.ExpectQuery("SELECT value FROM subpilot_runtime_settings").WithArgs(taskPrefix + "history_probe").WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow("["))
	var records []any
	require.ErrorIs(t, NewAdminStore(db).LoadTaskHistory(context.Background(), "probe", &records), ErrTaskHistoryCorrupt)
	require.Empty(t, records)
	require.NoError(t, mock.ExpectationsWereMet())
}
