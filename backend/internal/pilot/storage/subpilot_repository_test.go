package storage

import (
	"context"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestEffectiveGroupCost24hUsesSubPilotEventsAndUsageLogFallback(t *testing.T) {
	db, mock := newMockDB(t)
	now := time.Date(2026, 6, 13, 12, 0, 0, 0, time.UTC)
	repo := NewSubPilotRepository(db, func() time.Time { return now })

	mock.ExpectQuery(regexp.QuoteMeta("subpilot_events")).
		WithArgs("group-a", now.Add(-24*time.Hour)).
		WillReturnRows(sqlmock.NewRows([]string{"account_id", "official_usd", "cost_cny_per_official_usd"}).
			AddRow("acct-1", 100.0, 0.8).
			AddRow("acct-2", 50.0, 0.6))

	got, err := repo.EffectiveGroupCost24h(context.Background(), "group-a")
	if err != nil {
		t.Fatalf("EffectiveGroupCost24h: %v", err)
	}
	if got.OfficialUSD != 150 {
		t.Fatalf("official usd = %f, want 150", got.OfficialUSD)
	}
	if got.CostCNYPerOfficialUSD != "0.7333" {
		t.Fatalf("cost = %q, want 0.7333", got.CostCNYPerOfficialUSD)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}
