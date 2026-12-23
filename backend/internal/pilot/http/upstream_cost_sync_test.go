package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestUpstreamCostSyncUpdatesNewAPICostByMatchedAPIKeyGroup(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer system-token" {
			t.Fatalf("Authorization = %q", got)
		}
		if got := r.Header.Get("New-Api-User"); got != "99" {
			t.Fatalf("New-Api-User = %q", got)
		}
		switch r.URL.Path {
		case "/api/token/search":
			writeJSON(w, http.StatusOK, map[string]any{
				"success": true,
				"data": map[string]any{
					"items": []map[string]any{{"key": "sk-upstream-key", "group": "low"}},
				},
			})
		case "/api/user/self/groups":
			writeJSON(w, http.StatusOK, map[string]any{
				"success": true,
				"data": map[string]any{
					"low": map[string]any{"ratio": 0.8, "desc": "低价"},
				},
			})
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer upstream.Close()

	store := &recordingAdminStore{
		balanceAccount: ChannelBalanceAccountDTO{
			ID: 1, Name: "上游", Type: "newapi", BaseURL: upstream.URL, Key: "system-token", UpstreamUserID: 99,
			Enabled: true, RechargeMultiplier: 0.1, CostSyncEnabled: true,
		},
		costSources: []CostSyncSourceAccountDTO{{
			AccountID: "acct_1", AccountName: "线路1", BaseURL: upstream.URL, APIKey: "sk-upstream-key",
		}},
		channel: ChannelConfigDTO{AccountID: "acct_1", Enabled: true},
	}
	syncer := newUpstreamCostSyncer(store, upstream.Client())
	results, err := syncer.Run(context.Background())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(results) != 1 || !results[0].Success || results[0].NewCost != 0.08 || !results[0].Updated {
		t.Fatalf("results = %+v", results)
	}
	if store.channel.CostCNYPerOfficialUSD == nil || *store.channel.CostCNYPerOfficialUSD != 0.08 {
		t.Fatalf("channel cost = %+v", store.channel.CostCNYPerOfficialUSD)
	}
	if !store.balanceAccount.CostSyncLastSuccess {
		t.Fatalf("sync state not recorded: %+v", store.balanceAccount)
	}
	if len(store.costSnapshots) != 1 || store.costSnapshots[0].MultiplierSource != "normal" || store.costSnapshots[0].EffectiveMultiplier != 0.8 {
		t.Fatalf("cost snapshot = %+v", store.costSnapshots)
	}
}

func TestUpstreamCostSyncNewAPIUsesGroupsFallback(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/user/self/groups":
			writeJSON(w, http.StatusNotFound, map[string]any{"success": false, "message": "not found"})
		case "/api/user/groups":
			writeJSON(w, http.StatusOK, map[string]any{
				"success": true,
				"data": map[string]any{
					"low": map[string]any{"ratio": 0.6},
				},
			})
		case "/api/token/search":
			writeJSON(w, http.StatusOK, map[string]any{
				"success": true,
				"data": map[string]any{
					"items": []map[string]any{{"key": "sk-upstream-key", "group": "low"}},
				},
			})
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer upstream.Close()

	store := &recordingAdminStore{
		balanceAccount: ChannelBalanceAccountDTO{
			ID: 1, Name: "上游", Type: "newapi", BaseURL: upstream.URL, Key: "access-token", UpstreamUserID: 99,
			Enabled: true, RechargeMultiplier: 0.1, CostSyncEnabled: true,
		},
		costSources: []CostSyncSourceAccountDTO{{
			AccountID: "acct_1", AccountName: "线路1", BaseURL: upstream.URL, APIKey: "sk-upstream-key",
		}},
		channel: ChannelConfigDTO{AccountID: "acct_1", Enabled: true},
	}
	results, err := newUpstreamCostSyncer(store, upstream.Client()).Run(context.Background())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(results) != 1 || !results[0].Success || results[0].NewCost != 0.06 {
		t.Fatalf("results = %+v", results)
	}
}

func TestUpstreamCostSyncSeparatesMultipleAccountsOnSameBaseURL(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/user/self/groups":
			writeJSON(w, http.StatusOK, map[string]any{
				"success": true,
				"data": map[string]any{
					"openai": map[string]any{"ratio": 0.59},
					"claude": map[string]any{"ratio": 0.02},
				},
			})
		case "/api/token/search":
			token := r.URL.Query().Get("token")
			ownedGroup := ""
			switch r.Header.Get("Authorization") {
			case "Bearer openai-user-token":
				if token == "sk-openai" {
					ownedGroup = "openai"
				}
			case "Bearer claude-user-token":
				if token == "sk-claude" {
					ownedGroup = "claude"
				}
			default:
				t.Fatalf("unexpected authorization %q", r.Header.Get("Authorization"))
			}
			items := []map[string]any{}
			if ownedGroup != "" {
				items = append(items, map[string]any{"key": token, "group": ownedGroup})
			}
			writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": map[string]any{"items": items}})
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer upstream.Close()

	store := &recordingAdminStore{
		balanceAccounts: []ChannelBalanceAccountDTO{
			{ID: 1, Name: "worldclawpro OpenAI", Type: "newapi", BaseURL: upstream.URL, Key: "openai-user-token", UpstreamUserID: 101, Enabled: true, RechargeMultiplier: 1, CostSyncEnabled: true},
			{ID: 2, Name: "worldclawpro Claude", Type: "newapi", BaseURL: upstream.URL, Key: "claude-user-token", UpstreamUserID: 102, Enabled: true, RechargeMultiplier: 1, CostSyncEnabled: true},
		},
		costSources: []CostSyncSourceAccountDTO{
			{AccountID: "acct-openai", AccountName: "OpenAI", BaseURL: upstream.URL, APIKey: "sk-openai"},
			{AccountID: "acct-claude", AccountName: "Claude", BaseURL: upstream.URL, APIKey: "sk-claude"},
		},
		costSnapshots: []CostManagementAccountDTO{
			{BalanceAccountID: 1, AccountID: "acct-claude", Status: "failed"},
			{BalanceAccountID: 2, AccountID: "acct-openai", Status: "failed"},
		},
	}

	results, err := newUpstreamCostSyncer(store, upstream.Client()).Run(context.Background())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("results = %+v", results)
	}
	for _, result := range results {
		if !result.Success {
			t.Fatalf("unexpected failed result = %+v", result)
		}
	}
	if results[0].BalanceAccountID == results[1].BalanceAccountID {
		t.Fatalf("results should belong to separate balance accounts: %+v", results)
	}
	if len(store.costSnapshots) != 2 {
		t.Fatalf("stale cross-account snapshots were not removed: %+v", store.costSnapshots)
	}
	for _, snapshot := range store.costSnapshots {
		if (snapshot.BalanceAccountID == 1 && snapshot.AccountID != "acct-openai") ||
			(snapshot.BalanceAccountID == 2 && snapshot.AccountID != "acct-claude") {
			t.Fatalf("cross-account snapshot remains: %+v", snapshot)
		}
	}
}

func TestUpstreamCostSyncFailureDoesNotOverwriteCost(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"success": false, "message": "bad token"})
	}))
	defer upstream.Close()

	oldCost := 0.12
	store := &recordingAdminStore{
		balanceAccount: ChannelBalanceAccountDTO{
			ID: 1, Type: "newapi", BaseURL: upstream.URL, Key: "bad", UpstreamUserID: 99,
			Enabled: true, RechargeMultiplier: 0.1, CostSyncEnabled: true,
		},
		costSources: []CostSyncSourceAccountDTO{{
			AccountID: "acct_1", BaseURL: upstream.URL, APIKey: "sk-upstream-key", CostCNYPerOfficialUSD: &oldCost,
		}},
		channel: ChannelConfigDTO{AccountID: "acct_1", Enabled: true, CostCNYPerOfficialUSD: &oldCost},
	}
	results, err := newUpstreamCostSyncer(store, upstream.Client()).Run(context.Background())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(results) != 1 || results[0].Success || results[0].Message == "" {
		t.Fatalf("results = %+v", results)
	}
	if store.channel.CostCNYPerOfficialUSD == nil || *store.channel.CostCNYPerOfficialUSD != oldCost {
		t.Fatalf("cost overwritten: %+v", store.channel.CostCNYPerOfficialUSD)
	}
}

func TestUpstreamCostSyncSub2APIRatesEndpointMissingDoesNotPanic(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/sub2api/billing":
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
		case "/api/v1/auth/login":
			writeJSON(w, http.StatusOK, map[string]any{
				"success": true,
				"data": map[string]any{
					"access_token": "sub2api-token",
				},
			})
		case "/api/v1/keys":
			writeJSON(w, http.StatusOK, map[string]any{
				"success": true,
				"data": []map[string]any{
					{"key": "sk-upstream-key", "group_id": "low"},
				},
			})
		case "/api/v1/groups/available":
			writeJSON(w, http.StatusOK, map[string]any{
				"success": true,
				"data": []map[string]any{
					{"id": "low", "name": "低价", "rate_multiplier": 0.8},
				},
			})
		case "/api/v1/groups/rates":
			writeJSON(w, http.StatusNotFound, map[string]any{"success": false, "message": "not found"})
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer upstream.Close()

	store := &recordingAdminStore{
		balanceAccount: ChannelBalanceAccountDTO{
			ID: 1, Name: "上游", Type: "sub2api", BaseURL: upstream.URL, Sub2APIEmail: "ops@example.com", Sub2APIPassword: "secret",
			Enabled: true, RechargeMultiplier: 0.1, CostSyncEnabled: true,
		},
		costSources: []CostSyncSourceAccountDTO{{
			AccountID: "acct_1", AccountName: "线路1", BaseURL: upstream.URL, APIKey: "sk-upstream-key",
		}},
		channel: ChannelConfigDTO{AccountID: "acct_1", Enabled: true},
	}
	results, err := newUpstreamCostSyncer(store, upstream.Client()).Run(context.Background())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(results) != 1 || !results[0].Success || results[0].NewCost != 0.08 {
		t.Fatalf("results = %+v", results)
	}
}

func TestUpstreamCostSyncSub2APIUsesKeyBillingEndpointFirst(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/sub2api/billing" {
			t.Fatalf("unexpected compatibility request %s", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer sk-upstream-key" {
			t.Fatalf("Authorization = %q", got)
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"object":                    "sub2api.key_billing",
			"schema_version":            1,
			"billing_scope":             "token",
			"group_id":                  "video-standard",
			"group_name":                "视频标准",
			"group_rate_multiplier":     0.8,
			"user_rate_multiplier":      0.6,
			"resolved_rate_multiplier":  0.6,
			"peak_rate_enabled":         false,
			"effective_rate_multiplier": 0.6,
			"observed_at":               "2026-09-02T08:00:00Z",
		})
	}))
	defer upstream.Close()

	oldCost := 0.08
	store := &recordingAdminStore{
		balanceAccount: ChannelBalanceAccountDTO{
			ID: 1, Name: "上游", Type: "sub2api", BaseURL: upstream.URL,
			Enabled: true, RechargeMultiplier: 0.1, CostSyncEnabled: true,
		},
		costSources: []CostSyncSourceAccountDTO{{
			AccountID: "acct_1", AccountName: "线路1", BaseURL: upstream.URL,
			APIKey: "sk-upstream-key", CostCNYPerOfficialUSD: &oldCost,
		}},
		channel: ChannelConfigDTO{AccountID: "acct_1", Enabled: true, CostCNYPerOfficialUSD: &oldCost},
	}
	results, err := newUpstreamCostSyncer(store, upstream.Client()).Run(context.Background())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(results) != 1 || !results[0].Success || results[0].GroupID != "video-standard" || results[0].GroupMultiplier != 0.6 || results[0].MultiplierSource != "key_billing_user" || results[0].NewCost != 0.06 {
		t.Fatalf("results = %+v", results)
	}
	if results[0].NormalMultiplier == nil || *results[0].NormalMultiplier != 0.8 || results[0].DedicatedMultiplier == nil || *results[0].DedicatedMultiplier != 0.6 {
		t.Fatalf("multiplier details = %+v", results[0])
	}
	if store.channel.CostCNYPerOfficialUSD == nil || *store.channel.CostCNYPerOfficialUSD != 0.06 {
		t.Fatalf("channel cost = %+v", store.channel.CostCNYPerOfficialUSD)
	}
}

func TestUpstreamCostSyncSub2APIFailureIdentifiesLoginPhase(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/sub2api/billing" {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
			return
		}
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "message": "invalid credentials"})
	}))
	defer upstream.Close()

	store := &recordingAdminStore{
		balanceAccount: ChannelBalanceAccountDTO{
			ID: 1, Name: "上游", Type: "sub2api", BaseURL: upstream.URL, Sub2APIEmail: "ops@example.com", Sub2APIPassword: "wrong",
			Enabled: true, RechargeMultiplier: 0.1, CostSyncEnabled: true,
		},
		costSources: []CostSyncSourceAccountDTO{{
			AccountID: "acct_1", AccountName: "线路1", BaseURL: upstream.URL, APIKey: "sk-upstream-key",
		}},
	}
	results, err := newUpstreamCostSyncer(store, upstream.Client()).Run(context.Background())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(results) != 1 || results[0].Success || !strings.Contains(results[0].Message, "Sub2API 登录失败") || !strings.Contains(results[0].Message, "invalid credentials") {
		t.Fatalf("results = %+v", results)
	}
}

func TestUpstreamCostSyncSub2APIFallsBackToConfiguredTokenWhenLoginNeedsTurnstile(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/sub2api/billing":
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
		case "/api/v1/auth/login":
			writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "message": "turnstile verification failed"})
		case "/api/v1/keys":
			if got := r.Header.Get("Authorization"); got != "Bearer configured-token" {
				t.Fatalf("Authorization = %q", got)
			}
			writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": []map[string]any{{"key": "sk-upstream-key", "group_id": "low"}}})
		case "/api/v1/groups/available":
			writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": []map[string]any{{"id": "low", "name": "低价", "rate_multiplier": 0.8}}})
		case "/api/v1/groups/rates":
			writeJSON(w, http.StatusNotFound, map[string]any{"success": false, "message": "not found"})
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer upstream.Close()

	store := &recordingAdminStore{
		balanceAccount: ChannelBalanceAccountDTO{
			ID: 1, Name: "上游", Type: "sub2api", BaseURL: upstream.URL, Key: "configured-token", Sub2APIEmail: "ops@example.com", Sub2APIPassword: "secret",
			Enabled: true, RechargeMultiplier: 0.1, CostSyncEnabled: true,
		},
		costSources: []CostSyncSourceAccountDTO{{
			AccountID: "acct_1", AccountName: "线路1", BaseURL: upstream.URL, APIKey: "sk-upstream-key",
		}},
		channel: ChannelConfigDTO{AccountID: "acct_1", Enabled: true},
	}
	results, err := newUpstreamCostSyncer(store, upstream.Client()).Run(context.Background())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(results) != 1 || !results[0].Success || results[0].NewCost != 0.08 {
		t.Fatalf("results = %+v", results)
	}
}

func TestUpstreamCostSyncSub2APIUsesDedicatedMultiplierWhenAvailable(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/sub2api/billing":
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
		case "/api/v1/auth/login":
			writeJSON(w, http.StatusOK, map[string]any{
				"success": true,
				"data":    map[string]any{"access_token": "sub2api-token"},
			})
		case "/api/v1/keys":
			writeJSON(w, http.StatusOK, map[string]any{
				"success": true,
				"data": []map[string]any{
					{"key": "sk-upstream-key", "group_id": "low"},
				},
			})
		case "/api/v1/groups/available":
			writeJSON(w, http.StatusOK, map[string]any{
				"success": true,
				"data": []map[string]any{
					{"id": "low", "name": "低价", "rate_multiplier": 0.8},
				},
			})
		case "/api/v1/groups/rates":
			writeJSON(w, http.StatusOK, map[string]any{
				"success": true,
				"data":    map[string]any{"low": 0.6},
			})
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer upstream.Close()

	oldCost := 0.08
	store := &recordingAdminStore{
		balanceAccount: ChannelBalanceAccountDTO{
			ID: 1, Name: "上游", Type: "sub2api", BaseURL: upstream.URL, Sub2APIEmail: "ops@example.com", Sub2APIPassword: "secret",
			Enabled: true, RechargeMultiplier: 0.1, CostSyncEnabled: true,
		},
		costSources: []CostSyncSourceAccountDTO{{
			AccountID: "acct_1", AccountName: "线路1", BaseURL: upstream.URL, APIKey: "sk-upstream-key", CostCNYPerOfficialUSD: &oldCost,
		}},
		channel: ChannelConfigDTO{AccountID: "acct_1", Enabled: true, CostCNYPerOfficialUSD: &oldCost},
	}
	results, err := newUpstreamCostSyncer(store, upstream.Client()).Run(context.Background())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(results) != 1 || !results[0].Success || results[0].GroupMultiplier != 0.6 || results[0].NormalMultiplier == nil || *results[0].NormalMultiplier != 0.8 || results[0].DedicatedMultiplier == nil || *results[0].DedicatedMultiplier != 0.6 || results[0].MultiplierSource != "dedicated" || results[0].NewCost != 0.06 {
		t.Fatalf("results = %+v", results)
	}
	if store.channel.CostCNYPerOfficialUSD == nil || *store.channel.CostCNYPerOfficialUSD != 0.06 {
		t.Fatalf("channel cost = %+v", store.channel.CostCNYPerOfficialUSD)
	}
	if len(store.costSnapshots) != 1 || store.costSnapshots[0].CalculatedCost != 0.06 || store.costSnapshots[0].CurrentConfigCost != 0.08 || store.costSnapshots[0].ChangePercent != -25 {
		t.Fatalf("cost snapshots = %+v", store.costSnapshots)
	}
}

func TestUpstreamCostSyncSub2APIUsesImageMultiplierForImageProbeModel(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/sub2api/billing":
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
		case "/api/v1/auth/login":
			writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": map[string]any{"access_token": "sub2api-token"}})
		case "/api/v1/keys":
			writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": []map[string]any{{"key": "sk-upstream-key", "group_id": "image"}}})
		case "/api/v1/groups/available":
			writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": []map[string]any{{
				"id": "image", "name": "image", "rate_multiplier": 0.8,
				"image_rate_independent": true, "image_rate_multiplier": 0.25,
			}}})
		case "/api/v1/groups/rates":
			writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": map[string]any{"image": 0.6}})
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer upstream.Close()

	store := &recordingAdminStore{
		balanceAccount: ChannelBalanceAccountDTO{
			ID: 1, Name: "upstream", Type: "sub2api", BaseURL: upstream.URL,
			Sub2APIEmail: "ops@example.com", Sub2APIPassword: "secret",
			Enabled: true, RechargeMultiplier: 0.1, CostSyncEnabled: true,
		},
		costSources: []CostSyncSourceAccountDTO{{
			AccountID: "acct_1", AccountName: "image channel", BaseURL: upstream.URL,
			APIKey: "sk-upstream-key", ProbeModel: "gpt-image-2",
		}},
		channel: ChannelConfigDTO{AccountID: "acct_1", Enabled: true},
	}

	results, err := newUpstreamCostSyncer(store, upstream.Client()).Run(context.Background())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(results) != 1 || !results[0].Success || results[0].GroupMultiplier != 0.25 || results[0].MultiplierSource != "image" || results[0].NewCost != 0.025 {
		t.Fatalf("results = %+v", results)
	}
	if results[0].NormalMultiplier == nil || *results[0].NormalMultiplier != 0.8 || results[0].DedicatedMultiplier == nil || *results[0].DedicatedMultiplier != 0.6 {
		t.Fatalf("multiplier details = %+v", results[0])
	}
}

func TestUpstreamCostSyncLockedAccountRecordsSnapshotWithoutOverwrite(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/user/self/groups":
			writeJSON(w, http.StatusOK, map[string]any{
				"success": true,
				"data": map[string]any{
					"low": map[string]any{"ratio": 0.9},
				},
			})
		case "/api/token/search":
			writeJSON(w, http.StatusOK, map[string]any{
				"success": true,
				"data":    map[string]any{"items": []map[string]any{{"key": "sk-upstream-key", "group": "low"}}},
			})
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer upstream.Close()

	oldCost := 0.07
	store := &recordingAdminStore{
		balanceAccount: ChannelBalanceAccountDTO{
			ID: 1, Name: "上游", Type: "newapi", BaseURL: upstream.URL, Key: "system-token", UpstreamUserID: 99,
			Enabled: true, RechargeMultiplier: 0.1, CostSyncEnabled: true, CostSyncLocked: true,
		},
		costSources: []CostSyncSourceAccountDTO{{
			AccountID: "acct_1", AccountName: "线路1", BaseURL: upstream.URL, APIKey: "sk-upstream-key", CostCNYPerOfficialUSD: &oldCost,
		}},
		channel: ChannelConfigDTO{AccountID: "acct_1", Enabled: true, CostCNYPerOfficialUSD: &oldCost},
	}
	results, err := newUpstreamCostSyncer(store, upstream.Client()).Run(context.Background())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(results) != 1 || !results[0].Success || !results[0].Locked || results[0].NewCost != 0.09 {
		t.Fatalf("results = %+v", results)
	}
	if store.channel.CostCNYPerOfficialUSD == nil || *store.channel.CostCNYPerOfficialUSD != oldCost {
		t.Fatalf("locked cost overwritten: %+v", store.channel.CostCNYPerOfficialUSD)
	}
	if len(store.costSnapshots) != 1 || !store.costSnapshots[0].Locked || store.costSnapshots[0].Status != "locked" || store.costSnapshots[0].CalculatedCost != 0.09 || store.costSnapshots[0].CurrentConfigCost != oldCost {
		t.Fatalf("cost snapshots = %+v", store.costSnapshots)
	}
}

func TestUpstreamCostSyncSendsNotificationWhenCostIncreasesAboveThreshold(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/user/self/groups":
			writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": map[string]any{"low": map[string]any{"ratio": 1.0}}})
		case "/api/token/search":
			writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": map[string]any{"items": []map[string]any{{"key": "sk-upstream-key", "group": "low"}}}})
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer upstream.Close()

	oldCost := 0.05
	store := &recordingAdminStore{
		balanceAccount: ChannelBalanceAccountDTO{
			ID: 1, Name: "上游", Type: "newapi", BaseURL: upstream.URL, Key: "system-token", UpstreamUserID: 99,
			Enabled: true, RechargeMultiplier: 0.1, CostSyncEnabled: true,
		},
		costSources: []CostSyncSourceAccountDTO{{
			AccountID: "acct_1", AccountName: "线路1", BaseURL: upstream.URL, APIKey: "sk-upstream-key", CostCNYPerOfficialUSD: &oldCost,
		}},
		channel:            ChannelConfigDTO{AccountID: "acct_1", Enabled: true, CostCNYPerOfficialUSD: &oldCost},
		costSettings:       CostManagementSettingsDTO{AlertEnabled: true, AlertThresholdPercent: 20},
		notificationConfig: NotificationConfigDTO{BarkEnabled: true, BarkServerURL: "https://api.day.app", BarkDeviceKey: "device"},
	}
	notifier := &recordingNotifier{}
	syncer := newUpstreamCostSyncer(store, upstream.Client())
	syncer.notifier = notifier
	results, err := syncer.Run(context.Background())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(results) != 1 || !results[0].Success || results[0].NewCost != 0.1 {
		t.Fatalf("results = %+v", results)
	}
	if len(notifier.messages) != 1 || notifier.messages[0].Title == "" {
		t.Fatalf("notification messages = %+v", notifier.messages)
	}
	if len(store.costHistory) != 1 || !store.costHistory[0].Notified {
		t.Fatalf("cost history = %+v", store.costHistory)
	}
}

func TestUpstreamCostSyncDoesNotNotifyBelowThreshold(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/user/self/groups":
			writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": map[string]any{"low": map[string]any{"ratio": 0.55}}})
		case "/api/token/search":
			writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": map[string]any{"items": []map[string]any{{"key": "sk-upstream-key", "group": "low"}}}})
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer upstream.Close()

	oldCost := 0.05
	store := &recordingAdminStore{
		balanceAccount: ChannelBalanceAccountDTO{
			ID: 1, Name: "上游", Type: "newapi", BaseURL: upstream.URL, Key: "system-token", UpstreamUserID: 99,
			Enabled: true, RechargeMultiplier: 0.1, CostSyncEnabled: true,
		},
		costSources: []CostSyncSourceAccountDTO{{
			AccountID: "acct_1", AccountName: "线路1", BaseURL: upstream.URL, APIKey: "sk-upstream-key", CostCNYPerOfficialUSD: &oldCost,
		}},
		channel:            ChannelConfigDTO{AccountID: "acct_1", Enabled: true, CostCNYPerOfficialUSD: &oldCost},
		costSettings:       CostManagementSettingsDTO{AlertEnabled: true, AlertThresholdPercent: 20},
		notificationConfig: NotificationConfigDTO{BarkEnabled: true, BarkServerURL: "https://api.day.app", BarkDeviceKey: "device"},
	}
	notifier := &recordingNotifier{}
	syncer := newUpstreamCostSyncer(store, upstream.Client())
	syncer.notifier = notifier
	if _, err := syncer.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(notifier.messages) != 0 {
		t.Fatalf("notification messages = %+v", notifier.messages)
	}
	if len(store.costHistory) != 1 || store.costHistory[0].Notified {
		t.Fatalf("cost history = %+v", store.costHistory)
	}
}

func TestUpstreamCostSyncDoesNotNotifyWhenMultiplierSyncFails(t *testing.T) {
	store := &recordingAdminStore{
		costSettings:       CostManagementSettingsDTO{AlertEnabled: true, AlertThresholdPercent: 20},
		notificationConfig: NotificationConfigDTO{BarkEnabled: true, BarkServerURL: "https://api.day.app", BarkDeviceKey: "device"},
	}
	notifier := &recordingNotifier{}
	syncer := newUpstreamCostSyncer(store, nil)
	syncer.notifier = notifier

	notified := syncer.maybeSendCostChangeNotification(context.Background(), CostManagementAccountDTO{
		BalanceAccountID: 1,
		AccountID:        "acct_1",
		Status:           "failed",
		Message:          "upstream timeout",
	}, UpstreamCostSyncResultDTO{Success: false, Message: "upstream timeout"})

	if notified {
		t.Fatal("failed multiplier sync should not be marked as notified")
	}
	if len(notifier.messages) != 0 {
		t.Fatalf("notification messages = %+v", notifier.messages)
	}
}
