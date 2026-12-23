//go:build unit

package service

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

type centerAccountStub struct {
	AccountRepository
	requested [][]int64
	accounts  map[int64][]Account
}

func (r *centerAccountStub) ListCatalogAccountsByGroupIDs(_ context.Context, ids []int64) (map[int64][]Account, error) {
	r.requested = append(r.requested, ids)
	out := make(map[int64][]Account)
	for _, id := range ids {
		out[id] = r.accounts[id]
	}
	return out, nil
}

func centerAccount(id int64, models map[string]any) Account {
	return Account{
		ID: id, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true,
		Credentials: map[string]any{"model_mapping": models},
	}
}

func TestModelCenterBatchScopeAndMetrics(t *testing.T) {
	groups := []Group{
		{ID: 1, Platform: PlatformOpenAI, Status: StatusActive},
		{ID: 2, Platform: PlatformOpenAI, Status: StatusActive},
		{ID: 3, Platform: PlatformOpenAI, Status: StatusActive, ModelAllowlist: GroupModelAllowlist{Enabled: true, Models: []string{"studio"}}},
		{ID: 4, Platform: PlatformOpenAI, Status: "disabled"},
	}
	a := centerAccount(1, map[string]any{
		"studio": "private-model", "gpt-image-1": "image", "codex-auto-review": "review",
		"studio-openai-compact": "compact", "family-*": "private-family",
	})
	a.Extra = map[string]any{UpstreamModelMetadataExtraKey: UpstreamModelMetadataSnapshot{
		Models: map[string]UpstreamModelMetadata{"private-model": {ContextWindow: 65536}},
	}}
	b := centerAccount(2, map[string]any{"studio": "private-copy", "other": "upstream"})
	repo := &centerAccountStub{accounts: map[int64][]Account{
		1: {a}, 3: {a, b}, 4: {b}, 999: {b},
	}}
	gw := &GatewayService{accountRepo: repo}
	svc := newPlazaServiceWithBilling(nil, groups, nil, nil)
	defaults := func(string) []string { return []string{"not-a-real-model"} }
	out, err := svc.CenterGroups(context.Background(), groups, gw, defaults, nil)
	require.NoError(t, err)
	require.Equal(t, [][]int64{{1, 2, 3}}, repo.requested)
	require.Len(t, out, 2)
	require.EqualValues(t, 1, out[0].ID)
	require.Len(t, out[0].Models, 1)
	require.Equal(t, "studio", out[0].Models[0].Name)
	require.EqualValues(t, 65536, out[0].Models[0].ContextWindow)
	require.Nil(t, out[0].Models[0].Pricing)
	require.Nil(t, out[0].Models[0].OfficialPricing)
	require.EqualValues(t, 3, out[1].ID)
	require.Len(t, out[1].Models, 1)
	require.Zero(t, out[1].Models[0].ContextWindow)
	ids, err := gw.CenterModelIDs(context.Background(), &groups[2], defaults, nil)
	require.NoError(t, err)
	require.Equal(t, []string{"studio"}, ids)
	require.Equal(t, []int64{3}, repo.requested[1])
}

func TestModelCenterRestrictedChannelOnlyExposesPublicAlias(t *testing.T) {
	group := Group{ID: 1, Status: StatusActive, Platform: PlatformOpenAI, RateMultiplier: 1.2, PeakRateEnabled: true, PeakRateMultiplier: 2}
	ch := plazaPricedChannel(10, "private-channel", []int64{1}, PlatformOpenAI, "private-target")
	ch.RestrictModels = true
	ch.ModelMapping = map[string]map[string]string{PlatformOpenAI: {"studio": "private-target"}}
	ch.ModelPricing[0].TimePricing = &ChannelTimePricing{Timezone: "Asia/Shanghai", Periods: []ChannelTimePricingPeriod{
		{StartTime: "00:30", EndTime: "08:30", Multiplier: 0.5},
	}}
	svc := newPlazaServiceWithBilling([]Channel{ch}, []Group{group}, map[int64]string{1: PlatformOpenAI}, nil)
	a := centerAccount(10, map[string]any{"private-target": "upstream-model", "not-priced": "other"})
	gw := &GatewayService{accountRepo: &centerAccountStub{accounts: map[int64][]Account{1: {a}}}, channelService: svc.resolver.channelService}
	out, err := svc.CenterGroups(context.Background(), []Group{group}, gw, nil, nil)
	require.NoError(t, err)
	require.Len(t, out, 1)
	require.Equal(t, 1.2, out[0].RateMultiplier)
	require.Equal(t, 2.0, out[0].PeakRateMultiplier)
	require.Len(t, out[0].Models, 1)
	m := out[0].Models[0]
	require.Equal(t, "studio", m.Name)
	require.NotNil(t, m.Pricing)
	require.NotNil(t, m.Pricing.InputPrice)
	require.InDelta(t, 3e-6, *m.Pricing.InputPrice, 1e-14)
	require.NotNil(t, m.TimePricing)
	require.Len(t, m.TimePricing.Periods, 1)
	require.Equal(t, 0.5, m.TimePricing.Periods[0].Multiplier)
	ids, err := gw.CenterModelIDs(context.Background(), &group, nil, nil)
	require.NoError(t, err)
	require.Equal(t, []string{"studio"}, ids)
}

func TestModelCenterImagePriceAndAvailability(t *testing.T) {
	group := Group{ID: 10, Status: StatusActive, Platform: PlatformOpenAI, ImagePrice1K: testPtrFloat64(0.05)}
	a := centerAccount(1, map[string]any{"gpt-image-1": "private-image"})
	gw := &GatewayService{accountRepo: &centerAccountStub{accounts: map[int64][]Account{10: {a}}}}
	svc := &ModelPlazaService{}
	out, err := svc.CenterGroups(context.Background(), []Group{group}, gw, nil, nil)
	require.NoError(t, err)
	require.Empty(t, out)
	group.AllowImageGeneration = true
	out, err = svc.CenterGroups(context.Background(), []Group{group}, gw, nil, nil)
	require.NoError(t, err)
	require.Len(t, out, 1)
	require.Len(t, out[0].Models, 1)
	p := out[0].Models[0].Pricing
	require.NotNil(t, p)
	require.Equal(t, BillingModeImage, p.BillingMode)
	require.Len(t, p.Intervals, 1)
	require.Equal(t, 0.05, *p.Intervals[0].PerRequestPrice)
}

func TestModelCenterUpstreamRestrictedAndAmbiguousPrices(t *testing.T) {
	g := Group{ID: 1, Platform: PlatformOpenAI}
	ch := plazaPricedChannel(3, "channel", []int64{1}, PlatformOpenAI, "first-target")
	ch.BillingModelSource = BillingModelSourceUpstream
	ch.RestrictModels = true
	cache := populateChannelCache([]Channel{ch}, map[int64]string{1: PlatformOpenAI})
	lk := &channelLookup{cache: cache, channel: cache.byID[3], platform: PlatformOpenAI}
	accounts := []Account{
		centerAccount(1, map[string]any{"public": "first-target"}),
		centerAccount(2, map[string]any{"public": "second-target", "blocked": "no-price"}),
	}
	models := centerPlatformModels(&g, PlatformOpenAI, accounts, lk, nil, nil)
	require.Equal(t, []centerModel{{name: "public", platform: PlatformOpenAI, billingName: "first-target"}}, models)
	lk.channel.RestrictModels = false
	g.ModelAllowlist = GroupModelAllowlist{Enabled: true, Models: []string{"public"}}
	models = centerPlatformModels(&g, PlatformOpenAI, accounts, lk, nil, nil)
	require.Equal(t, []centerModel{{name: "public", platform: PlatformOpenAI}}, models)
}

func TestModelCenterVideoUsesRetailOnly(t *testing.T) {
	a := Account{ID: 2, Type: AccountTypeAPIKey, Platform: PlatformXiaoAPI, Credentials: map[string]any{
		XiaoVideoProtocolCredentialKey: XiaoVideoProtocolOpenAISora,
		XiaoVideoPricingCredentialKey: []XiaoVideoPricingRule{
			{Model: "studio-video", Resolution: "720p", CostPerUnit: testPtrFloat64(0.00099), PricePerSecond: 55},
			{Model: "studio-video", Resolution: "1080p", PricePerSecond: 31},
			{Model: "retired", Resolution: "720p", PricePerSecond: 10},
		},
		"model_mapping":                    map[string]any{"studio-video": "private-video", "retired": "old"},
		xiaoVideoCapabilitiesCredentialKey: map[string]map[string]any{"private-video": {"resolutions": []string{"720p"}}},
	}}
	tariffs := videoTariffTable{
		{"studio-video", "720p"}:  {Model: "studio-video", Resolution: "720p", BillingUnit: "per_second", UnitPrice: 0.12, ReferenceVideoMultiplier: 1.5},
		{"studio-video", "1080p"}: {Model: "studio-video", Resolution: "1080p", BillingUnit: "per_second", UnitPrice: 0.22},
	}
	g := Group{Platform: PlatformXiaoAPI}
	require.Empty(t, centerVideoModels(&g, []Account{a}, nil))
	out := centerVideoModels(&g, []Account{a, a}, tariffs)
	require.Len(t, out, 1)
	require.Equal(t, "studio-video", out[0].name)
	require.Equal(t, []PlazaVideoTariff{{Resolution: "720p", BillingUnit: "per_second", UnitPrice: 0.12, ReferenceVideoMultiplier: 1.5}}, out[0].videoTariffs)
	encoded, err := json.Marshal(out[0].videoTariffs)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), "cost")
	require.NotContains(t, string(encoded), "private")
}
