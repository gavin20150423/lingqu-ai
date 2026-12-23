//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

func newPriceSimulationFixture() (*PriceCenter, *Channel, *Group, PriceSample) {
	ch := &Channel{ID: 90, GroupIDs: []int64{10, 20}, Status: StatusActive}
	group := &Group{ID: 10, Platform: PlatformComposite, RateMultiplier: 0.8}
	repo := &mockChannelRepository{getByIDFn: func(context.Context, int64) (*Channel, error) {
		return ch.Clone(), nil
	}}
	center := &PriceCenter{
		channels: NewChannelService(repo, &groupPlatformRepoStub{group: group}, nil, nil, nil),
		billing:  newTestBillingService(),
	}
	return center, ch, group, PriceSample{
		ChannelID: ch.ID, GroupID: group.ID, Plans: []ModelPricePlan{standardPricePlan()},
		At: time.Date(2026, 8, 24, 2, 0, 0, 0, time.UTC), Input: 1000, Output: 500, Read: 200, Write: 60,
	}
}

func TestPriceCenterSimulateScopedAccountAndPeak(t *testing.T) {
	s, ch, group, sample := newPriceSimulationFixture()
	group.SubscriptionType = SubscriptionTypeSubscription
	group.PeakRateEnabled, group.PeakRateMultiplier = true, 1.5
	group.PeakStart, group.PeakEnd = "00:00", "23:59"
	sample.Plans[0].AccountIDs = []int64{1, 2}
	sample.Plans[0].Base.CacheReadPrice = testPtrFloat64(0.1e-6)
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	s.db = db
	for _, slot := range []struct {
		add  time.Duration
		time float64
	}{{0, 2}, {2 * time.Hour, 1}} {
		// 账号 1 仅属于其它分组。账号 2 命中试算分组与本次采购范围。
		mock.ExpectQuery("SELECT id,platform FROM groups").WithArgs("{10,20}").WillReturnRows(
			sqlmock.NewRows([]string{"id", "platform"}).AddRow(10, PlatformComposite).AddRow(20, PlatformOpenAI))
		mock.ExpectQuery("SELECT a.platform,a.id,a.name").WithArgs("{10,20}").WillReturnRows(
			sqlmock.NewRows([]string{"platform", "id", "name", "rate", "groups", "long_context"}).
				AddRow(PlatformOpenAI, 1, "other", 0.1, "{20}", nil).
				AddRow(PlatformOpenAI, 2, "selected", 0.7, "{10}", true))
		req := sample
		req.At = req.At.Add(slot.add)
		result, err := s.Simulate(context.Background(), req)
		require.NoError(t, err)
		require.Len(t, result, 1)
		row := result[0]
		require.Equal(t, int64(2), row.AccountID)
		require.Equal(t, "selected", row.AccountName)
		require.Equal(t, 0.7, row.AccountRate)
		require.Equal(t, 0.8, row.GroupRate)
		require.Equal(t, 1.5, row.GroupPeak)
		require.Equal(t, slot.time, row.ModelPeak)
		require.Equal(t, slot.time, row.CostPeak)
		base := (1000*1e-6 + 500*2e-6 + 200*0.1e-6 + 60*1.25e-6) * slot.time
		wantSale, wantCost := base*1.5*0.8*1.5, base*0.8*0.7
		require.InDelta(t, wantSale, row.Income, 1e-12)
		require.NotNil(t, row.Cost)
		require.NotNil(t, row.Profit)
		require.InDelta(t, wantCost, *row.Cost, 1e-12)
		require.InDelta(t, wantSale-wantCost, *row.Profit, 1e-12)
	}
	require.NoError(t, mock.ExpectationsWereMet())
	require.Nil(t, s.channels.cache.Load(), "simulation must never publish the draft to the gateway")
	require.Empty(t, ch.ModelPricing)
	require.Empty(t, ch.AccountStatsPricingRules)
}

func TestPriceCenterSimulateGroupOverridePreservesPurchasePeak(t *testing.T) {
	s, ch, group, req := newPriceSimulationFixture()
	group.ModelPricing = []ChannelModelPricing{{
		Models: []string{"shared-model"}, InputPrice: testPtrFloat64(3e-6), OutputPrice: testPtrFloat64(5e-6),
	}}
	req.Read, req.Write = 0, 0
	other := standardPricePlan()
	other.Model, other.Upstream, other.SaleOnly = "local-only", "unknown-upstream", true
	req.Plans = append(req.Plans, other)
	rows, err := simulateModelPrices(context.Background(), s.billing, ch, group, nil, req)
	require.NoError(t, err)
	require.Len(t, rows, 2)
	require.True(t, rows[0].GroupOverride)
	require.Equal(t, 1.0, rows[0].ModelPeak)
	require.Equal(t, 2.0, rows[0].CostPeak)
	require.Equal(t, 1.0, rows[0].AccountRate)
	require.Zero(t, rows[0].AccountID)
	require.InDelta(t, (1000*3e-6+500*5e-6)*0.8, rows[0].Income, 1e-12)
	require.NotNil(t, rows[0].Cost)
	require.InDelta(t, (1000*1e-6+500*2e-6)*0.8*2, *rows[0].Cost, 1e-12)
	require.False(t, rows[1].GroupOverride)
	require.Nil(t, rows[1].Cost)
	require.Nil(t, rows[1].Profit)
}

func TestPriceCenterSimulateLongContextAndExplicitZeroAccountRate(t *testing.T) {
	s, ch, group, req := newPriceSimulationFixture()
	req.AccountID = 3
	req.Plans[0].Base.Intervals = []PricingInterval{{
		MinTokens: 1000, InputPrice: testPtrFloat64(4e-6), OutputPrice: testPtrFloat64(8e-6),
	}}
	req.Write = 0
	for _, enabled := range []bool{false, true} {
		accounts := []PriceAccount{{ID: 3, Platform: PlatformOpenAI, Rate: 0, Groups: []int64{10}, longContextGate: &enabled}}
		rows, err := simulateModelPrices(context.Background(), s.billing, ch, group, accounts, req)
		require.NoError(t, err)
		require.Len(t, rows, 1)
		want := (1000*1e-6 + 500*2e-6) * 1.5 * 0.8 * 2
		if enabled {
			want *= 4 // 缓存读取计入选档，1000 + 200 > 1000。
		}
		require.InDelta(t, want, rows[0].Income, 1e-12)
		require.NotNil(t, rows[0].Cost)
		require.Zero(t, *rows[0].Cost)
		require.NotNil(t, rows[0].Profit)
		require.InDelta(t, want, *rows[0].Profit, 1e-12)
	}
}

func TestPriceCenterSimulateRejectsInvalidScopeOrUsage(t *testing.T) {
	s, ch, group, sample := newPriceSimulationFixture()
	for _, mutate := range []func(*PriceSample){
		func(r *PriceSample) { r.GroupID = 99 },
		func(r *PriceSample) { r.At = time.Time{} },
		func(r *PriceSample) { r.Read = -1 },
		func(r *PriceSample) { r.Input, r.Output, r.Read, r.Write = 0, 0, 0, 0 },
	} {
		req := sample
		mutate(&req)
		_, err := s.Simulate(context.Background(), req)
		require.Error(t, err)
	}
	group.Platform = PlatformGemini
	_, err := simulateModelPrices(context.Background(), s.billing, ch, group, nil, sample)
	require.ErrorContains(t, err, "平台不匹配")
	group.Platform = PlatformOpenAI
	sample.AccountID = 1
	accounts := []PriceAccount{{ID: 1, Platform: PlatformOpenAI, Rate: 1, Groups: []int64{20}}}
	_, err = simulateModelPrices(context.Background(), s.billing, ch, group, accounts, sample)
	require.ErrorContains(t, err, "账号不属于")
	group.Platform = PlatformComposite
	accounts[0].Platform, accounts[0].Groups = PlatformGemini, []int64{10}
	_, err = simulateModelPrices(context.Background(), s.billing, ch, group, accounts, sample)
	require.ErrorContains(t, err, "账号与试算模型平台不匹配")
}
