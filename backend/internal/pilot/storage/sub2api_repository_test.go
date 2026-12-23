package storage

import (
	"context"
	"database/sql"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func newMockDB(t *testing.T) (*sql.DB, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db, mock
}

func TestListAccountsForAPIKeyResolvesGroupAndFiltersAccounts(t *testing.T) {
	db, mock := newMockDB(t)
	repo := NewSub2APIRepository(db)

	mock.ExpectQuery(regexp.QuoteMeta("SELECT k.group_id::text FROM api_keys k WHERE k.id = $1")).
		WithArgs("key-1").
		WillReturnRows(sqlmock.NewRows([]string{"group_id"}).AddRow("group-a"))
	mock.ExpectQuery("JOIN account_groups ag ON ag.account_id = a.id(?s).*a.deleted_at IS NULL(?s).*a.expires_at IS NULL(?s).*a.auto_pause_on_expired(?s).*ORDER BY ag.priority ASC, a.priority ASC, a.id ASC").
		WithArgs("group-a").
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "name", "platform", "type", "status", "schedulable", "group_priority", "account_priority", "concurrency", "rate_multiplier", "credentials",
		}).AddRow("acct-1", "primary", "openai", "setup-token", "active", true, 3, 10, 3, 1.25, `{"models":["gpt-4.1"]}`))

	got, err := repo.ListAccountsForAPIKey(context.Background(), "key-1")
	if err != nil {
		t.Fatalf("ListAccountsForAPIKey: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("accounts len = %d, want 1", len(got))
	}
	if got[0].ID != "acct-1" || got[0].GroupID != "group-a" || got[0].Type != "setup-token" {
		t.Fatalf("account = %+v, want acct-1 in group-a", got[0])
	}
	if got[0].GroupPriority != 3 || got[0].AccountPriority != 10 {
		t.Fatalf("native priorities = group %d account %d, want 3 then 10", got[0].GroupPriority, got[0].AccountPriority)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestListAccountsForGroupDoesNotReadAllAccounts(t *testing.T) {
	db, mock := newMockDB(t)
	repo := NewSub2APIRepository(db)

	mock.ExpectQuery("WHERE ag.group_id = \\$1(?s).*a.deleted_at IS NULL(?s).*a.expires_at IS NULL(?s).*a.auto_pause_on_expired(?s).*ORDER BY ag.priority ASC, a.priority ASC, a.id ASC").
		WithArgs("group-b").
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "name", "platform", "type", "status", "schedulable", "group_priority", "account_priority", "concurrency", "rate_multiplier", "credentials",
		}).AddRow("acct-2", "backup", "anthropic", "apikey", "active", false, 1, 4, 1, 1.0, `{}`))

	got, err := repo.ListAccountsForGroup(context.Background(), "group-b")
	if err != nil {
		t.Fatalf("ListAccountsForGroup: %v", err)
	}
	if len(got) != 1 || got[0].ID != "acct-2" || got[0].GroupID != "group-b" {
		t.Fatalf("accounts = %+v, want only acct-2 in group-b", got)
	}
	if got[0].GroupPriority != 1 || got[0].AccountPriority != 4 {
		t.Fatalf("native priorities = group %d account %d, want 1 then 4", got[0].GroupPriority, got[0].AccountPriority)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestResolveGroupForAPIKeyReadsGroupMetadata(t *testing.T) {
	db, mock := newMockDB(t)
	repo := NewSub2APIRepository(db)

	mock.ExpectQuery("JOIN groups g ON g.id = k.group_id").
		WithArgs("key-2").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow("group-c", "paid users"))

	got, err := repo.ResolveGroupForAPIKey(context.Background(), "key-2")
	if err != nil {
		t.Fatalf("ResolveGroupForAPIKey: %v", err)
	}
	if got.ID != "group-c" || got.Name != "paid users" {
		t.Fatalf("group = %+v, want group-c paid users", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestResolveGroupReadsExplicitGroupMetadata(t *testing.T) {
	db, mock := newMockDB(t)
	repo := NewSub2APIRepository(db)

	mock.ExpectQuery("FROM groups WHERE id = \\$1").
		WithArgs("group-a").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow("group-a", "速度专线"))

	got, err := repo.ResolveGroup(context.Background(), "", "group-a")
	if err != nil {
		t.Fatalf("ResolveGroup: %v", err)
	}
	if got.ID != "group-a" || got.Name != "速度专线" {
		t.Fatalf("group = %+v, want group-a 速度专线", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestResolveGroupFallsBackToAPIKeyMetadata(t *testing.T) {
	db, mock := newMockDB(t)
	repo := NewSub2APIRepository(db)

	mock.ExpectQuery("JOIN groups g ON g.id = k.group_id").
		WithArgs("key-2").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow("group-c", "稳定专线"))

	got, err := repo.ResolveGroup(context.Background(), "key-2", "")
	if err != nil {
		t.Fatalf("ResolveGroup: %v", err)
	}
	if got.ID != "group-c" || got.Name != "稳定专线" {
		t.Fatalf("group = %+v, want group-c 稳定专线", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestEstimateOfficialUSDFromUsageLogPrefersActualCost(t *testing.T) {
	got := EstimateOfficialUSDFromUsageLog(sql.NullFloat64{Float64: 3.5, Valid: true}, sql.NullFloat64{Float64: 20, Valid: true}, sql.NullFloat64{Float64: 2, Valid: true})
	if got != 3.5 {
		t.Fatalf("official usd = %f, want actual_cost 3.5", got)
	}
}

func TestEstimateOfficialUSDFromUsageLogFallsBackToTotalCostDividedByMultiplier(t *testing.T) {
	got := EstimateOfficialUSDFromUsageLog(sql.NullFloat64{}, sql.NullFloat64{Float64: 20, Valid: true}, sql.NullFloat64{Float64: 2, Valid: true})
	if got != 10 {
		t.Fatalf("official usd = %f, want 10", got)
	}
}
