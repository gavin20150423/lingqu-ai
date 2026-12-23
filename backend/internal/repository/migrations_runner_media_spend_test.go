package repository

import (
	"database/sql"
	"testing"
	"testing/fstest"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

func TestMediaSpendIndexRetry(t *testing.T) {
	raw, err := migrations.FS.ReadFile(mediaSpendIndexMigration)
	require.NoError(t, err)
	files := fstest.MapFS{mediaSpendIndexMigration: &fstest.MapFile{Data: raw}}
	for _, tc := range []struct {
		name        string
		initial     string
		after       string
		expectError string
	}{
		{"new", "absent", "healthy", ""},
		{"already built", "healthy", "healthy", ""},
		{"interrupted during build", "invalid", "healthy", ""},
		{"interrupted during validation", "not validated", "healthy", ""},
		{"other object", "conflict", "", "conflicting object"},
		{"active build", "building", "", "not ready"},
		{"being dropped", "dead", "", "not ready"},
		{"not usable after create", "absent", "invalid", "verify migration"},
		{"conflict after create", "absent", "conflict", "verify migration"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer func() { _ = db.Close() }()
			prepareMigrationsBootstrapExpectations(mock)
			mock.ExpectQuery("SELECT checksum FROM schema_migrations").WithArgs(mediaSpendIndexMigration).
				WillReturnError(sql.ErrNoRows)
			expectCheck := func(state string) {
				rows := sqlmock.NewRows([]string{"schema", "matches", "valid", "ready", "live", "building"})
				if state != "absent" {
					rows.AddRow("tenant", state != "conflict", state == "healthy", state != "invalid", state != "dead", state == "building")
				}
				mock.ExpectQuery("SELECT ns.nspname,").WithArgs(mediaSpendIndex).WillReturnRows(rows)
			}
			expectCheck(tc.initial)
			if tc.initial == "invalid" || tc.initial == "not validated" {
				mock.ExpectExec(`DROP INDEX CONCURRENTLY IF EXISTS "tenant"\.` + mediaSpendIndex).WillReturnResult(sqlmock.NewResult(0, 0))
			}
			if tc.after != "" {
				mock.ExpectExec("CREATE INDEX CONCURRENTLY IF NOT EXISTS " + mediaSpendIndex).WillReturnResult(sqlmock.NewResult(0, 0))
				expectCheck(tc.after)
			}
			if tc.expectError == "" {
				mock.ExpectExec("INSERT INTO schema_migrations").WithArgs(mediaSpendIndexMigration, sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(1, 1))
			}
			mock.ExpectExec("SELECT pg_advisory_unlock").WithArgs(migrationsAdvisoryLockID).WillReturnResult(sqlmock.NewResult(0, 1))
			err = applyMigrationsFS(t.Context(), db, files)
			if tc.expectError == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tc.expectError)
			}
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

func TestMediaSpendIndexDefinitionPostgres(t *testing.T) {
	db := catalogTestDB(t)
	raw, err := migrations.FS.ReadFile(mediaSpendIndexMigration)
	require.NoError(t, err)
	ctx := t.Context()
	_, err = db.ExecContext(ctx, `
		CREATE TABLE usage_logs(user_id bigint, actual_cost numeric(20,10));
		CREATE TABLE unrelated(user_id bigint, actual_cost numeric(20,10))`)
	require.NoError(t, err)
	for _, definition := range []string{
		"ON unrelated (user_id) INCLUDE (actual_cost) WHERE actual_cost > 0",
		"ON usage_logs (user_id) INCLUDE (actual_cost) WHERE actual_cost >= 0",
		"ON usage_logs (user_id DESC) INCLUDE (actual_cost) WHERE actual_cost > 0",
		"ON usage_logs (user_id) WHERE actual_cost > 0",
	} {
		_, err = db.ExecContext(ctx, "CREATE INDEX "+mediaSpendIndex+" "+definition)
		require.NoError(t, err)
		require.ErrorContains(t, prepareNonTransactionalMigration(ctx, db, mediaSpendIndexMigration), "conflicting object")
		_, err = db.ExecContext(ctx, "DROP INDEX "+mediaSpendIndex)
		require.NoError(t, err)
	}
	require.NoError(t, prepareNonTransactionalMigration(ctx, db, mediaSpendIndexMigration))
	_, err = db.ExecContext(ctx, string(raw))
	require.NoError(t, err)
	require.NoError(t, checkMediaSpendIndex(ctx, db, false))
	require.NoError(t, prepareNonTransactionalMigration(ctx, db, mediaSpendIndexMigration))
}
