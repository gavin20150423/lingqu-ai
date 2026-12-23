package httpapi

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPriceReviewCollectsMultiplierWithoutApplyingIt(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/sub2api/billing" {
			t.Errorf("unexpected request %s", r.URL.Path)
			w.WriteHeader(404)
			return
		}
		writeJSON(w, 200, map[string]any{
			"object": "sub2api.key_billing", "schema_version": 1, "billing_scope": "token", "group_id": "demo",
			"group_rate_multiplier": 0.8, "user_rate_multiplier": 0.6, "resolved_rate_multiplier": 0.6,
			"effective_rate_multiplier": 0.6, "peak_rate_enabled": false,
		})
	}))
	defer upstream.Close()
	cost := 0.8
	store := &recordingAdminStore{
		balanceAccount: ChannelBalanceAccountDTO{ID: 1, Name: "sample", Type: "sub2api", BaseURL: upstream.URL, Enabled: true, RechargeMultiplier: 0.5, CostSyncEnabled: true},
		costSources:    []CostSyncSourceAccountDTO{{AccountID: "9", BaseURL: upstream.URL, APIKey: "fixture", CostCNYPerOfficialUSD: &cost}},
		channel:        ChannelConfigDTO{AccountID: "9", Enabled: true, CostCNYPerOfficialUSD: &cost},
	}
	u := newUpstreamCostSyncer(store, upstream.Client())
	u.reviewOnly = true
	results, err := u.Run(context.Background())
	if err != nil || len(results) != 1 || !results[0].Success || results[0].NewCost != 0.3 || results[0].Updated {
		t.Fatalf("unexpected review result: %v", err)
	}
	if store.channel.CostCNYPerOfficialUSD == nil || *store.channel.CostCNYPerOfficialUSD != 0.8 {
		t.Fatal("scan changed existing cost")
	}
}

type targetedPriceStore struct {
	recordingAdminStore
	cmd    PriceReviewCommand
	quotes []PriceProposal
}

func (s *targetedPriceStore) PriceReview(context.Context, string, bool) (PriceReview, error) {
	return PriceReview{Targets: []PriceTarget{{ID: "target", AccountID: "9", Cost: s.channel.CostCNYPerOfficialUSD}}}, nil
}
func (s *targetedPriceStore) ChangePriceReview(_ context.Context, cmd PriceReviewCommand, quotes []PriceProposal, _, _ int) ([]PriceProposal, error) {
	s.cmd, s.quotes = cmd, quotes
	return quotes, nil
}

func TestTargetedPriceCheckOnlyStagesSelectedSupplier(t *testing.T) {
	t.Setenv("SUBPILOT_OPERATIONS_HOSTS", "127.0.0.1")
	supplier := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{
			"object": "sub2api.key_billing", "schema_version": 1, "billing_scope": "token", "group_id": "demo",
			"group_rate_multiplier": 0.8, "user_rate_multiplier": 0.6, "resolved_rate_multiplier": 0.6,
			"effective_rate_multiplier": 0.6, "peak_rate_enabled": false,
		})
	}))
	defer supplier.Close()
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("unselected upstream was contacted")
		w.WriteHeader(404)
	}))
	defer other.Close()
	cost := 0.8
	store := &targetedPriceStore{}
	store.balanceAccounts = []ChannelBalanceAccountDTO{
		{ID: 7, Type: "sub2api", BaseURL: supplier.URL, Enabled: true, CostSyncEnabled: true, RechargeMultiplier: 0.5},
		{ID: 8, Type: "sub2api", BaseURL: other.URL, Enabled: true, CostSyncEnabled: true, RechargeMultiplier: 1},
	}
	store.costSources = []CostSyncSourceAccountDTO{
		{AccountID: "9", BaseURL: supplier.URL, APIKey: "fixture", CostCNYPerOfficialUSD: &cost},
		{AccountID: "10", BaseURL: other.URL, APIKey: "fixture2", CostCNYPerOfficialUSD: &cost},
	}
	store.channel.CostCNYPerOfficialUSD = &cost
	api := NewServer(ServerConfig{AdminToken: "secret-token", AdminStore: store})
	defer api.Wait()
	resp := authed(api, "POST", "/v1/admin/price-review", `{"kind":"costs","action":"scan","actor":5,"balance_account_id":7}`)
	if resp.Code != 200 || store.cmd.BalanceID == nil || *store.cmd.BalanceID != 7 || len(store.quotes) != 1 ||
		store.quotes[0].BalanceID != 7 || store.quotes[0].After != 0.3 || *store.channel.CostCNYPerOfficialUSD != 0.8 {
		t.Fatalf("targeted review failed, status=%d, quotes=%d", resp.Code, len(store.quotes))
	}
}

func TestManualCheckHandlersValidateScopeAndReportBusy(t *testing.T) {
	var ids []string
	var scopes []int64
	api := NewServer(ServerConfig{AdminToken: "secret-token", AdminStore: &targetedPriceStore{},
		ManualCheck: func(_ context.Context, id string, scope int64) (CheckResult, error) {
			ids = append(ids, id)
			scopes = append(scopes, scope)
			return CheckResult{}, ErrCheckBusy
		},
	})
	defer api.Wait()
	for _, body := range []string{
		`{"kind":"costs","actor":1,"action":"scan","balance_account_id":0}`,
		`{"kind":"video","actor":1,"action":"scan","balance_account_id":7}`,
		`{"kind":"costs","actor":1,"action":"approve","balance_account_id":7}`,
	} {
		if resp := authed(api, "POST", "/v1/admin/price-review", body); resp.Code != 400 {
			t.Fatal("allowed invalid scope")
		}
	}
	for i, tc := range []struct {
		path, body, id string
		scope          int64
	}{
		{"price-review", `{"kind":"costs","actor":1,"action":"scan","balance_account_id":7}`, "cost", 7},
		{"price-review", `{"kind":"video","actor":1,"action":"scan"}`, "video", 0},
		{"channel-balances/accounts/7/refresh", "", "balance", 7},
		{"channel-balances/accounts/refresh", "", "balance", 0},
	} {
		resp := authed(api, "POST", "/v1/admin/"+tc.path, tc.body)
		if resp.Code != 409 || len(ids) != i+1 || ids[i] != tc.id || scopes[i] != tc.scope {
			t.Fatalf("unexpected task routing for %s", tc.path)
		}
	}
}

func TestPriceReviewValidCost(t *testing.T) {
	for _, n := range []float64{-0.1, 0, 0.123456789, 1e10, math.NaN(), math.Inf(1)} {
		if ValidPriceCost(n) {
			t.Errorf("accepted %v", n)
		}
	}
	if !ValidPriceCost(0.12345678) {
		t.Fatal("rejected eight-place cost")
	}
}
