//go:build unit

package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

type priceReviewRepo struct {
	*mockChannelRepository
}

func (r priceReviewRepo) WritePriceCenterTx(context.Context, *sql.Tx, *Channel) error {
	panic("stale price proposals must not reach the writer")
}

func TestPriceCenterConfirmGuards(t *testing.T) {
	ctx := context.Background()
	for _, scenario := range []string{"different actor", "expired", "stale version", "newer quote"} {
		t.Run(scenario, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer db.Close()
			center := PriceCenter{db: db, channels: &ChannelService{repo: priceReviewRepo{&mockChannelRepository{}}}}
			mock.ExpectBegin()
			consume := mock.ExpectQuery("DELETE FROM price_center_previews WHERE id=.* AND actor_id=.* AND expires_at>NOW").WithArgs("preview", 7)
			rows := sqlmock.NewRows([]string{"channel_id", "version", "payload"})
			if scenario == "different actor" || scenario == "expired" {
				consume.WillReturnRows(rows)
			} else {
				stamp := time.Now().UTC().Truncate(time.Microsecond)
				record := PriceRecord{Plan: standardPricePlan(), CheckedAt: &stamp}
				snap := priceSnapshot{Records: []PriceRecord{record}}
				proposal, err := json.Marshal(priceProposal{Previous: snap, Next: snap})
				require.NoError(t, err)
				consume.WillReturnRows(rows.AddRow(1, stamp, proposal))
				update := mock.ExpectQuery("UPDATE channels SET updated_at=.*WHERE id=.*AND updated_at=").WithArgs(1, stamp)
				result := sqlmock.NewRows([]string{"updated_at"})
				if scenario == "newer quote" {
					update.WillReturnRows(result.AddRow(stamp.Add(time.Minute)))
					mock.ExpectQuery("SELECT plan_key,checked_at FROM price_center_plans WHERE channel_id=.*FOR UPDATE").WithArgs(1).WillReturnRows(
						sqlmock.NewRows([]string{"plan_key", "checked_at"}).AddRow(PricePlanKey(record.Plan), stamp.Add(time.Second)))
				} else {
					update.WillReturnRows(result)
				}
			}
			mock.ExpectRollback()
			require.ErrorContains(t, center.Confirm(ctx, 7, "preview"), "PRICE_CHANGED")
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

func TestPriceCenterPreviewIsNonMutating(t *testing.T) {
	center, ch, _, req := newPriceSimulationFixture()
	ch.UpdatedAt = time.Now().UTC().Truncate(time.Microsecond)
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	center.db = db
	mock.ExpectQuery("SELECT plan,checked_at,pending,check_error").WithArgs(ch.ID).WillReturnRows(
		sqlmock.NewRows([]string{"plan", "checked_at", "pending", "check_error"}))
	mock.ExpectQuery("SELECT id,platform FROM groups").WithArgs("{10,20}").WillReturnRows(
		sqlmock.NewRows([]string{"id", "platform"}).AddRow(10, PlatformComposite).AddRow(20, PlatformOpenAI))
	mock.ExpectExec("DELETE FROM price_center_previews WHERE expires_at").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery("INSERT INTO price_center_previews").WithArgs(sqlmock.AnyArg(), ch.ID, 42, ch.UpdatedAt, sqlmock.AnyArg()).WillReturnRows(
		sqlmock.NewRows([]string{"expires_at"}).AddRow(ch.UpdatedAt.Add(15 * time.Minute)))
	r := ReviewRequest{ChannelID: ch.ID, Version: ch.UpdatedAt, Plans: req.Plans}
	preview, err := center.Preview(context.Background(), 42, r)
	require.NoError(t, err)
	require.NotEmpty(t, preview.ID)
	require.Len(t, preview.Changes, 1)
	d := preview.Changes[0]
	require.Nil(t, d.Before)
	require.Nil(t, d.OldCost)
	require.InDelta(t, 1.5e-6, *d.After.InputPrice, 1e-15)
	require.InDelta(t, .8e-6, *d.Cost.InputPrice, 1e-15)
	require.Empty(t, ch.ModelPricing)
	require.Empty(t, ch.AccountStatsPricingRules)
	require.NoError(t, mock.ExpectationsWereMet())
}
