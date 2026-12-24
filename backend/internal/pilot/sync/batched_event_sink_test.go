package sync

import (
	"regexp"
	"testing"
	"time"

	httpapi "github.com/Wei-Shaw/sub2api/internal/pilot/http"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestBatchedEventSinkFlushesMultipleEventsInOneInsert(t *testing.T) {
	db, mock := newMockDB(t)
	sink := &BatchedEventSink{db: db}
	now := time.Date(2026, 7, 14, 3, 0, 0, 0, time.UTC)
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO subpilot_events (")+".*"+
		regexp.QuoteMeta("NULLIF($10::numeric,0)")+".*"+
		regexp.QuoteMeta("NULLIF($23::numeric,0)")).
		WithArgs(
			"req-1", "group-1", "", "acct-1", "success", 0, "", 120, 80, 0.5, "stream", (*bool)(nil), now,
			"req-2", "group-1", "", "acct-2", "failure", 502, "overloaded", 0, 0, 0.0, "", (*bool)(nil), now,
		).
		WillReturnResult(sqlmock.NewResult(0, 2))

	sink.flush([]httpapi.DispatchEvent{
		{Type: httpapi.EventSuccess, RequestID: "req-1", GroupID: "group-1", AccountID: "acct-1", LatencyMS: 120, FirstTokenMS: 80, OfficialUSDUsed: 0.5, RequestType: "stream", OccurredAt: now},
		{Type: httpapi.EventFailure, RequestID: "req-2", GroupID: "group-1", AccountID: "acct-2", StatusCode: 502, ErrorType: "overloaded", OccurredAt: now},
	})
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}
