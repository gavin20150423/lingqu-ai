package sync

import (
	"context"
	"database/sql"
	"regexp"
	"testing"
	"time"

	httpapi "github.com/Wei-Shaw/sub2api/internal/pilot/http"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestAdminStoreRuntimeConfigReadsAndSavesDataRetentionDays(t *testing.T) {
	db, mock := newMockDB(t)
	store := NewAdminStore(db)

	mock.ExpectQuery("FROM subpilot_runtime_settings").
		WillReturnRows(runtimeConfigRows("true", "false", "120", "15", "3"))

	got, err := store.GetRuntimeConfig(context.Background())
	if err != nil {
		t.Fatalf("GetRuntimeConfig: %v", err)
	}
	if !got.DispatchEnabled || got.ProbeEnabled || got.ProbeIntervalSeconds != 120 || got.ProbeImageIntervalSeconds != 1200 || got.ProbeJitterSeconds != 15 || got.DataRetentionDays != 3 {
		t.Fatalf("runtime config = %+v", got)
	}

	mock.ExpectBegin()
	for _, setting := range [][2]string{
		{"dispatch_enabled", "true"},
		{"dispatch_oauth_preference", "prefer_healthy"},
		{"dispatch_fail_open", "true"},
		{"dispatch_select_timeout_ms", "80"},
		{"dispatch_auto_bypass_failures", "3"},
		{"dispatch_auto_recover", "true"},
		{"probe_enabled", "false"},
		{"probe_interval_seconds", "120"},
		{"probe_image_interval_seconds", "1200"},
		{"probe_jitter_seconds", "12"},
		{"probe_max_concurrent_accounts", "8"},
		{"probe_timeout_seconds", "30"},
		{"probe_retry_count", "1"},
		{"alert_merge_window_minutes", "30"},
		{"data_retention_days", "1"},
	} {
		mock.ExpectExec("INSERT INTO subpilot_runtime_settings").
			WithArgs(setting[0], setting[1]).
			WillReturnResult(sqlmock.NewResult(1, 1))
	}
	mock.ExpectCommit()

	if err := store.SaveRuntimeConfig(context.Background(), httpapi.RuntimeConfigDTO{
		DispatchEnabled: true, DispatchFailOpen: true, DispatchSelectTimeoutMS: 80,
		DispatchOAuthPreference:    "prefer_healthy",
		DispatchAutoBypassFailures: 3, DispatchAutoRecover: true,
		ProbeEnabled: false, ProbeIntervalSeconds: 120, ProbeImageIntervalSeconds: 1200, ProbeJitterSeconds: 12,
		ProbeMaxConcurrentAccounts: 8, ProbeTimeoutSeconds: 30, ProbeRetryCount: 1,
		AlertMergeWindowMinutes: 30, DataRetentionDays: 1,
	}); err != nil {
		t.Fatalf("SaveRuntimeConfig: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestAdminStoreCleanupRetainedDataDeletesEventsAndProbeRuns(t *testing.T) {
	db, mock := newMockDB(t)
	store := NewAdminStore(db)

	mock.ExpectExec(regexp.QuoteMeta(`DELETE FROM subpilot_events
WHERE id IN (
	SELECT id FROM subpilot_events
	WHERE created_at < $1
	ORDER BY created_at, id
	LIMIT $2
)`)).
		WithArgs(sqlmock.AnyArg(), dataRetentionDeleteBatchSize).
		WillReturnResult(sqlmock.NewResult(0, 12))
	mock.ExpectExec(regexp.QuoteMeta(`DELETE FROM subpilot_probe_runs
WHERE id IN (
	SELECT id FROM subpilot_probe_runs
	WHERE started_at < $1
	ORDER BY started_at, id
	LIMIT $2
)`)).
		WithArgs(sqlmock.AnyArg(), dataRetentionDeleteBatchSize).
		WillReturnResult(sqlmock.NewResult(0, 34))

	result, err := store.CleanupRetainedData(context.Background(), 7)
	if err != nil {
		t.Fatalf("CleanupRetainedData: %v", err)
	}
	if result.EventsDeleted != 12 || result.ProbeRunsDeleted != 34 {
		t.Fatalf("cleanup result = %+v", result)
	}
	if !result.Cutoff.Before(time.Now()) {
		t.Fatalf("cutoff should be in the past, got %s", result.Cutoff)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestAdminStoreCleanupRetainedDataUsesShortBatches(t *testing.T) {
	db, mock := newMockDB(t)
	store := NewAdminStore(db)

	eventsDelete := regexp.QuoteMeta(`DELETE FROM subpilot_events
WHERE id IN (
	SELECT id FROM subpilot_events
	WHERE created_at < $1
	ORDER BY created_at, id
	LIMIT $2
)`)
	mock.ExpectExec(eventsDelete).
		WithArgs(sqlmock.AnyArg(), dataRetentionDeleteBatchSize).
		WillReturnResult(sqlmock.NewResult(0, dataRetentionDeleteBatchSize))
	mock.ExpectExec(eventsDelete).
		WithArgs(sqlmock.AnyArg(), dataRetentionDeleteBatchSize).
		WillReturnResult(sqlmock.NewResult(0, 3))
	mock.ExpectExec("DELETE FROM subpilot_probe_runs").
		WithArgs(sqlmock.AnyArg(), dataRetentionDeleteBatchSize).
		WillReturnResult(sqlmock.NewResult(0, 0))

	result, err := store.CleanupRetainedData(context.Background(), 7)
	if err != nil {
		t.Fatalf("CleanupRetainedData: %v", err)
	}
	if result.EventsDeleted != dataRetentionDeleteBatchSize+3 || result.ProbeRunsDeleted != 0 {
		t.Fatalf("cleanup result = %+v", result)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestAdminStoreClaimsNotificationDedupWindow(t *testing.T) {
	db, mock := newMockDB(t)
	store := NewAdminStore(db)

	mock.ExpectQuery("INSERT INTO subpilot_notification_dedup").
		WithArgs("cost:1:acct:failed", int64(1000), int64(400)).
		WillReturnRows(sqlmock.NewRows([]string{"dedup_key"}).AddRow("cost:1:acct:failed"))
	claimed, err := store.ClaimNotificationDedup(context.Background(), "cost:1:acct:failed", 10, 1000)
	if err != nil || !claimed {
		t.Fatalf("claimed=%v err=%v", claimed, err)
	}

	mock.ExpectQuery("INSERT INTO subpilot_notification_dedup").
		WithArgs("cost:1:acct:failed", int64(1100), int64(500)).
		WillReturnError(sql.ErrNoRows)
	claimed, err = store.ClaimNotificationDedup(context.Background(), "cost:1:acct:failed", 10, 1100)
	if err != nil || claimed {
		t.Fatalf("claimed=%v err=%v, want merged", claimed, err)
	}
}

func TestNormalizeDataRetentionDaysAllowsOnlySupportedValues(t *testing.T) {
	for _, days := range []int{1, 3, 7} {
		got, err := NormalizeDataRetentionDays(days)
		if err != nil || got != days {
			t.Fatalf("NormalizeDataRetentionDays(%d) = %d, %v", days, got, err)
		}
	}
	if _, err := NormalizeDataRetentionDays(2); err == nil {
		t.Fatal("NormalizeDataRetentionDays(2) should fail")
	}
	if got, err := NormalizeDataRetentionDays(0); err != nil || got != 7 {
		t.Fatalf("NormalizeDataRetentionDays(0) = %d, %v; want default 7", got, err)
	}
}
