package service

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

func TestPriceWatchSameSourceRate(t *testing.T) {
	amount := func(v float64) *float64 { return &v }
	boundary := 200
	source := ChannelModelPricing{
		Models: []string{"a"}, InputPrice: amount(1e-6), OutputPrice: amount(2e-6),
		CacheReadPrice: amount(0), CacheWrite1hPrice: amount(3e-6), CacheWrite12hPrice: amount(4e-6),
		Intervals: []PricingInterval{
			{MinTokens: 100, MaxTokens: &boundary, InputPrice: amount(2e-6), OutputPrice: amount(4e-6)},
			{MinTokens: 200, InputPrice: amount(3e-6), OutputPrice: amount(5e-6)},
		},
	}
	local := source.Clone()
	local.ID, local.ChannelID, local.Platform, local.Models = 1, 2, "openai", []string{"alias"}
	local.UpdatedAt = time.Now()
	local.Intervals[0].ID, local.Intervals[0].TierLabel, local.Intervals[0].SortOrder = 3, "long", 1
	local.Intervals[0], local.Intervals[1] = local.Intervals[1], local.Intervals[0]
	local.TimePricing = &ChannelTimePricing{
		Timezone: "Asia/Shanghai", WeekdaysOnly: true,
		Periods: []ChannelTimePricingPeriod{
			{StartTime: "14:00", EndTime: "18:00", Multiplier: 2},
			{StartTime: "09:00", EndTime: "12:00", Multiplier: 2},
		},
	}
	require.True(t, SameSourceRate(local, source), "the source has no schedule")
	require.False(t, sameTrackedRate(ModelPricePlan{Base: local, SourceSchedule: true}, source), "provider removed a previously published peak window")
	require.True(t, sameTrackedRate(ModelPricePlan{Base: local}, source), "manual schedule independent of online rates")
	require.Equal(t, 200, local.Intervals[0].MinTokens, "comparison must not modify the saved plan")
	require.False(t, SameSourceRate(source, local), "a new source schedule is a change")
	source.TimePricing = &ChannelTimePricing{
		Timezone: "Asia/Shanghai", WeekdaysOnly: true,
		Periods: []ChannelTimePricingPeriod{
			{StartTime: "09:00:00", EndTime: "12:00:00", Multiplier: 2},
			{StartTime: "14:00:00", EndTime: "18:00:00", Multiplier: 2},
		},
	}
	require.True(t, SameSourceRate(local, source))
	for _, change := range []func(*ChannelModelPricing){
		func(p *ChannelModelPricing) { p.InputPrice = amount(1e-6 + 1e-12) },
		func(p *ChannelModelPricing) { p.CacheReadPrice = nil },
		func(p *ChannelModelPricing) { p.CacheWrite1hPrice = amount(2e-6) },
		func(p *ChannelModelPricing) { p.CacheWrite12hPrice = nil },
		func(p *ChannelModelPricing) { p.Intervals[0].MaxTokens = nil },
		func(p *ChannelModelPricing) { p.Intervals[1].OutputPrice = amount(8e-6) },
		func(p *ChannelModelPricing) { p.Intervals = nil },
		func(p *ChannelModelPricing) { p.TimePricing.WeekdaysOnly = false },
		func(p *ChannelModelPricing) { p.TimePricing.Periods[1].Multiplier = 1.5 },
	} {
		changed := source.Clone()
		change(&changed)
		require.False(t, SameSourceRate(local, changed))
	}
}

const priceWatchUpdateSQL = `UPDATE price_center_plans SET checked_at = NOW\(\), check_error = \$4, pending = CASE WHEN \$4 = '' THEN \$5::jsonb ELSE pending END WHERE channel_id = \$1 AND plan_key = \$2 AND revision = \$3 AND checked_at IS NOT DISTINCT FROM \$6::timestamptz`

func TestPriceWatchCheckExactQuoteAndRevision(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	prior := time.Now().UTC().Truncate(time.Microsecond)
	input, updated, output := 1e-6, 1.5e-6, 4e-6
	plan := ModelPricePlan{
		Watch: true, Model: "local", Source: PriceSource{Kind: "models"},
		Provider: "provider", SourceModel: "Model", Currency: "USD",
		Base: ChannelModelPricing{InputPrice: &input, OutputPrice: &output},
	}
	q := SourceQuote{
		Provider: "provider", Model: "Model", Currency: "USD",
		Price: ChannelModelPricing{InputPrice: &updated, OutputPrice: &output},
	}
	pending, err := json.Marshal(q)
	require.NoError(t, err)
	result := sqlmock.NewRows([]string{"channel_id", "plan_key", "revision", "checked_at", "plan"})
	for _, name := range []string{"new", "same", "wrong-case", "wrong-provider", "wrong-unit", "unsupported", "disabled"} {
		w := plan
		switch name {
		case "same":
			w.Base = q.Price
		case "wrong-case":
			w.SourceModel = "model"
		case "wrong-provider":
			w.Provider = "other"
		case "wrong-unit":
			w.Currency = "CNY"
		case "unsupported":
			w.SourceModel = "invalid"
		case "disabled":
			w.Watch = false
		}
		raw, err := json.Marshal(w)
		require.NoError(t, err)
		result.AddRow(8, name, 12, prior, raw)
	}
	mock.ExpectQuery(`SELECT channel_id, plan_key, revision, checked_at, plan FROM price_center_plans WHERE plan @> .* AND channel_id = \$1`).
		WithArgs(8).WillReturnRows(result).RowsWillBeClosed()
	mock.ExpectExec(priceWatchUpdateSQL).WithArgs(8, "new", 12, "", string(pending), prior).
		WillReturnResult(sqlmock.NewResult(0, 0)) // concurrent plan revision won
	mock.ExpectExec(priceWatchUpdateSQL).WithArgs(8, "same", 12, "", nil, prior).
		WillReturnResult(sqlmock.NewResult(0, 1))
	for _, name := range []string{"wrong-case", "wrong-provider", "wrong-unit", "unsupported"} {
		mock.ExpectExec(priceWatchUpdateSQL).WithArgs(8, name, 12, sqlmock.AnyArg(), nil, prior).
			WillReturnResult(sqlmock.NewResult(0, 1))
	}
	var calls atomic.Int32
	s := &PriceCenter{db: db}
	s.catalogs.fetch = func(context.Context, PriceSource) ([]SourceQuote, error) {
		calls.Add(1)
		return []SourceQuote{q, {Provider: q.Provider, Model: "invalid", Currency: "USD", Issue: "tiers"}}, nil
	}
	require.Error(t, s.Check(context.Background(), 0))
	require.NoError(t, s.Check(context.Background(), 8))
	require.EqualValues(t, 1, calls.Load())
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestPriceWatchIndependentSourceFailuresKeepPending(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	mock.MatchExpectationsInOrder(false)
	result := sqlmock.NewRows([]string{"channel_id", "plan_key", "revision", "checked_at", "plan"})
	for _, kind := range []string{"basellm", "models"} {
		raw, err := json.Marshal(ModelPricePlan{
			Watch: true, Source: PriceSource{Kind: kind}, Provider: "vendor", Currency: "USD", SourceModel: "model",
		})
		require.NoError(t, err)
		result.AddRow(1, kind, 2, nil, raw)
	}
	mock.ExpectQuery(`SELECT channel_id.*price_center_plans`).WithArgs(1).WillReturnRows(result)
	mock.ExpectExec(priceWatchUpdateSQL).WithArgs(1, "basellm", 2, sqlmock.AnyArg(), nil, nil).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(priceWatchUpdateSQL).WithArgs(1, "models", 2, "", sqlmock.AnyArg(), nil).
		WillReturnResult(sqlmock.NewResult(0, 1))
	s := &PriceCenter{db: db}
	s.catalogs.fetch = func(_ context.Context, src PriceSource) ([]SourceQuote, error) {
		if src.Kind == "basellm" {
			return nil, errors.New("unavailable")
		}
		input, output := 1e-6, 5e-6
		return []SourceQuote{{
			Provider: "vendor", Currency: "USD", Model: "model",
			Price: ChannelModelPricing{InputPrice: &input, OutputPrice: &output},
		}}, nil
	}
	require.NoError(t, s.Check(context.Background(), 1))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestPriceWatchAutomaticDueFilterAndSingleLeader(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	s := &PriceCenter{db: db}
	mock.ExpectQuery(`SELECT pg_try_advisory_lock`).WillReturnRows(sqlmock.NewRows([]string{"locked"}).AddRow(false))
	require.NoError(t, s.checkWatchedPrices(context.Background(), 0))
	mock.ExpectQuery(`SELECT pg_try_advisory_lock`).WillReturnRows(sqlmock.NewRows([]string{"locked"}).AddRow(true))
	mock.ExpectQuery(`SELECT channel_id.*price_center_plans.*watch.*checked_at IS NULL.*24 hours.*check_error.*30 minutes`).
		WillReturnRows(sqlmock.NewRows([]string{"channel_id", "plan_key", "revision", "checked_at", "plan"}))
	mock.ExpectExec(`SELECT pg_advisory_unlock`).WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, s.checkWatchedPrices(context.Background(), 0))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	s.RunWatcher(ctx)
	require.NoError(t, mock.ExpectationsWereMet())
}
