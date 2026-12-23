//go:build unit

package repository

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestWritePriceCenterTxUsesCallerTransaction(t *testing.T) {
	for _, scenario := range []string{"success", "cost write failed"} {
		t.Run(scenario, func(t *testing.T) {
			repo, mock := newChannelModelPricingTimePricingRepo(t)
			ctx := context.Background()
			mock.ExpectBegin()
			tx, err := repo.db.BeginTx(ctx, nil)
			require.NoError(t, err)
			channel := &service.Channel{
				ID: 8, Name: "unchanged", GroupIDs: []int64{21},
				ModelPricing: []service.ChannelModelPricing{{Platform: service.PlatformOpenAI, Models: []string{"sale"}}},
				AccountStatsPricingRules: []service.AccountStatsPricingRule{{
					Name: "cost", AccountIDs: []int64{17},
					Pricing: []service.ChannelModelPricing{{Platform: service.PlatformOpenAI, Models: []string{"upstream"}}},
				}},
			}
			created := func(id int64) *sqlmock.Rows {
				return sqlmock.NewRows([]string{"id", "created_at", "updated_at"}).AddRow(id, time.Time{}, time.Time{})
			}
			mock.ExpectExec(`DELETE FROM channel_model_pricing WHERE channel_id = \$1`).
				WithArgs(int64(8)).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectQuery(`INSERT INTO channel_model_pricing `).WillReturnRows(created(11))
			mock.ExpectExec(`DELETE FROM channel_account_stats_pricing_rules WHERE channel_id = \$1`).
				WithArgs(int64(8)).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectQuery(`INSERT INTO channel_account_stats_pricing_rules `).
				WithArgs(int64(8), "cost", "{}", "{17}", 0).WillReturnRows(created(13))
			cost := mock.ExpectQuery(`INSERT INTO channel_account_stats_model_pricing `)
			if scenario == "success" {
				cost.WillReturnRows(created(17))
				require.NoError(t, repo.WritePriceCenterTx(ctx, tx, channel))
				mock.ExpectCommit()
				require.NoError(t, tx.Commit())
			} else {
				failed := errors.New("insert cost failed")
				cost.WillReturnError(failed)
				require.ErrorIs(t, repo.WritePriceCenterTx(ctx, tx, channel), failed)
				mock.ExpectRollback()
				require.NoError(t, tx.Rollback())
			}
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}
