package repository

import (
	"context"
	"database/sql"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

func TestVideoTariffMigrationAndPersistence(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1)
	raw, err := migrations.FS.ReadFile("258_video_tariffs.sql")
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, string(raw))
	require.NoError(t, err)
	repo := NewVideoRepository(db)
	list := func() []service.VideoTariff {
		t.Helper()
		result, err := repo.ListVideoTariffs(ctx)
		require.NoError(t, err)
		return result
	}
	require.Equal(t, []service.VideoTariff{}, list())

	base := service.VideoTariff{
		Model: "public", Resolution: "480p", BillingUnit: "per_second",
		UnitPrice: 0.125, ReferenceVideoMultiplier: 1,
	}
	hd := base
	hd.Resolution = "720p"
	require.NoError(t, repo.UpsertVideoTariff(ctx, hd))
	require.NoError(t, repo.UpsertVideoTariff(ctx, base))
	require.Equal(t, []service.VideoTariff{base, hd}, list())

	base.BillingUnit, base.UnitPrice, base.ReferenceVideoMultiplier = "per_request", 0, 1.5
	require.NoError(t, repo.UpsertVideoTariff(ctx, base))
	require.Equal(t, []service.VideoTariff{base, hd}, list())
	invalid := base
	invalid.UnitPrice = -1
	require.Error(t, repo.UpsertVideoTariff(ctx, invalid))
	invalid = base
	invalid.ReferenceVideoMultiplier = 0.5
	require.Error(t, repo.UpsertVideoTariff(ctx, invalid))
	require.Equal(t, []service.VideoTariff{base, hd}, list())

	require.NoError(t, repo.DeleteVideoTariff(ctx, base.Model, base.Resolution))
	require.NoError(t, repo.DeleteVideoTariff(ctx, base.Model, base.Resolution))
	require.Equal(t, []service.VideoTariff{hd}, list())
}

func TestVideoStabilityTerminalIndex(t *testing.T) {
	raw, err := migrations.FS.ReadFile(videoStabilityIndexMigration)
	require.NoError(t, err)
	nonTx, err := validateMigrationExecutionMode(videoStabilityIndexMigration, string(raw))
	require.NoError(t, err)
	require.True(t, nonTx)
	require.Contains(t, string(raw), "CONCURRENTLY IF NOT EXISTS "+videoStabilityIndex)
	require.Contains(t, string(raw), "ON video_jobs (account_id, finished_at DESC)")
	require.Contains(t, string(raw), "WHERE status IN ('completed', 'failed')")

	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	mock.ExpectQuery("AND NOT i.indisvalid").WithArgs(videoStabilityIndex).
		WillReturnRows(sqlmock.NewRows([]string{"invalid"}).AddRow(true))
	mock.ExpectExec("DROP INDEX CONCURRENTLY IF EXISTS " + videoStabilityIndex).
		WillReturnResult(sqlmock.NewResult(0, 0))
	require.NoError(t, prepareNonTransactionalMigration(context.Background(), db, videoStabilityIndexMigration))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestVideoStabilityStatsQuery(t *testing.T) {
	ctx := context.Background()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	repo := NewVideoRepository(db)
	empty, err := repo.VideoStabilityStats(ctx, nil)
	require.NoError(t, err)
	require.Equal(t, []service.VideoStability{}, empty)

	mock.ExpectQuery(regexp.QuoteMeta(`
		COUNT(*) FILTER (WHERE status = 'completed') AS successes,
		COUNT(*) FILTER (WHERE status = 'failed') AS failures
		FROM video_jobs
		WHERE account_id = ANY($1::bigint[])
			AND finished_at >= NOW() - INTERVAL '24 hours' AND finished_at <= NOW()
			AND status IN ('completed', 'failed')
		GROUP BY account_id, model
	`)).WithArgs("{7,9}").WillReturnRows(sqlmock.NewRows([]string{"account_id", "model", "successes", "failures"}).
		AddRow(7, "public", 4, 1).AddRow(7, "other", 0, 2).AddRow(9, "public", 2, 0))
	got, err := repo.VideoStabilityStats(ctx, []int64{7, 9})
	require.NoError(t, err)
	require.Equal(t, []service.VideoStability{
		{AccountID: 7, Model: "public", Successes: 4, Failures: 1},
		{AccountID: 7, Model: "other", Successes: 0, Failures: 2},
		{AccountID: 9, Model: "public", Successes: 2, Failures: 0},
	}, got)
	require.NoError(t, mock.ExpectationsWereMet())
}
