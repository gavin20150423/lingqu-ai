//go:build unit

package repository

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

func TestChannelReloadConsistentRead(t *testing.T) {
	repo, mock := newChannelModelPricingTimePricingRepo(t)
	mock.ExpectBegin()
	mock.ExpectQuery("FROM channels ORDER BY id").WillReturnRows(
		sqlmock.NewRows([]string{"id", "name", "description", "status", "model_mapping", "billing_model_source", "restrict_models", "features", "features_config", "apply_pricing_to_account_stats", "created_at", "updated_at"}).
			AddRow(7, "original", "", "active", "{}", "requested", false, "[]", "{}", false, time.Now(), time.Now()))
	mock.ExpectQuery("FROM channel_groups").WillReturnRows(
		sqlmock.NewRows([]string{"channel_id", "group_id"}).AddRow(7, 9))
	mock.ExpectQuery("FROM channel_model_pricing").WillReturnRows(modelPricingTimePricingRow(channelModelPricingTimePricingJSON))
	expectEmptyModelPricingIntervals(mock)
	mock.ExpectQuery("FROM channel_account_stats_pricing_rules").WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectQuery("FROM groups WHERE id").WillReturnRows(
		sqlmock.NewRows([]string{"id", "platform"}).AddRow(9, "openai"))
	mock.ExpectCommit()
	channels, platforms, err := repo.ReadChannelSnapshot(context.Background())
	require.NoError(t, err)
	require.Equal(t, "openai", platforms[9])
	require.Len(t, channels, 1)
	require.Equal(t, []int64{9}, channels[0].GroupIDs)
	require.Len(t, channels[0].ModelPricing, 1)
	require.NotNil(t, channels[0].ModelPricing[0].TimePricing)
	mock.ExpectBegin()
	mock.ExpectQuery("FROM channels ORDER BY id").WillReturnError(errors.New("query failed"))
	mock.ExpectRollback()
	_, _, err = repo.ReadChannelSnapshot(context.Background())
	require.Error(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}
