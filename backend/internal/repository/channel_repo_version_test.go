//go:build unit

package repository

import (
	"context"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestChannelUpdateFieldsPreservesOmittedData(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	ctx := context.Background()
	repo := &channelRepository{db: db}
	now := time.Date(2026, 8, 20, 15, 30, 10, 123456000, time.UTC)
	ch := &service.Channel{
		ID: 42, Name: "new name", UpdatedAt: now, ApplyPricingToAccountStats: true,
		GroupIDs: []int64{1}, ModelPricing: []service.ChannelModelPricing{{ID: 101}},
		AccountStatsPricingRules: []service.AccountStatsPricingRule{{ID: 501}},
		// An untouched JSON column must not be marshaled at all.
		FeaturesConfig: map[string]any{"opaque": make(chan int)},
	}
	stamp := func(t time.Time) *sqlmock.Rows {
		return sqlmock.NewRows([]string{"updated_at"}).AddRow(t)
	}
	version := now.Add(time.Microsecond)
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta("UPDATE channels SET name = $1, updated_at = clock_timestamp() WHERE id = $2 AND updated_at = $3 RETURNING updated_at")).
		WithArgs(ch.Name, ch.ID, now).WillReturnRows(stamp(version))
	mock.ExpectCommit()
	require.NoError(t, repo.UpdateFields(ctx, ch, &service.UpdateChannelInput{Name: ch.Name}))
	require.Equal(t, version, ch.UpdatedAt)

	next := version.Add(time.Microsecond)
	ch.ModelPricing = []service.ChannelModelPricing{}
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta("UPDATE channels SET updated_at = clock_timestamp() WHERE id = $1 AND updated_at = $2 RETURNING updated_at")).
		WithArgs(ch.ID, version).WillReturnRows(stamp(next))
	mock.ExpectExec(regexp.QuoteMeta("DELETE FROM channel_model_pricing WHERE channel_id = $1")).
		WithArgs(ch.ID).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	require.NoError(t, repo.UpdateFields(ctx, ch, &service.UpdateChannelInput{ModelPricing: &ch.ModelPricing}))
	require.Equal(t, next, ch.UpdatedAt)

	ch.ApplyPricingToAccountStats = false
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta("UPDATE channels SET apply_pricing_to_account_stats = $1, updated_at = clock_timestamp() WHERE id = $2 AND updated_at = $3 RETURNING updated_at")).
		WithArgs(false, ch.ID, next).WillReturnRows(stamp(next.Add(time.Microsecond)))
	mock.ExpectCommit()
	require.NoError(t, repo.UpdateFields(ctx, ch, &service.UpdateChannelInput{ApplyPricingToAccountStats: &ch.ApplyPricingToAccountStats}))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestChannelUpdateChecksVersionBeforeReplacingPricing(t *testing.T) {
	for _, scenario := range []string{"concurrent change", "deleted", "updated"} {
		t.Run(scenario, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer db.Close()
			now := time.Date(2026, 8, 20, 15, 30, 10, 123456000, time.UTC)
			ch := &service.Channel{ID: 42, UpdatedAt: now, ModelPricing: []service.ChannelModelPricing{}}
			mock.ExpectBegin()
			update := mock.ExpectQuery(`UPDATE channels SET .*WHERE id = \$10 AND updated_at = \$11 RETURNING updated_at`).
				WithArgs(ch.Name, ch.Description, ch.Status, sqlmock.AnyArg(), ch.BillingModelSource, ch.RestrictModels,
					ch.Features, sqlmock.AnyArg(), ch.ApplyPricingToAccountStats, ch.ID, now)
			rows := sqlmock.NewRows([]string{"updated_at"})
			var expectedErr error
			expectedTime := now
			if scenario == "updated" {
				expectedTime = now.Add(time.Microsecond)
				update.WillReturnRows(rows.AddRow(expectedTime))
				mock.ExpectExec(`DELETE FROM channel_model_pricing WHERE channel_id = \$1`).
					WithArgs(ch.ID).WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectCommit()
			} else {
				update.WillReturnRows(rows)
				exists := scenario != "deleted"
				mock.ExpectQuery(`SELECT EXISTS`).WithArgs(ch.ID).
					WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(exists))
				mock.ExpectRollback()
				expectedErr = service.ErrChannelVersionConflict
				if !exists {
					expectedErr = service.ErrChannelNotFound
				}
			}
			require.ErrorIs(t, NewChannelRepository(db).Update(context.Background(), ch), expectedErr)
			require.Equal(t, expectedTime, ch.UpdatedAt)
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}
