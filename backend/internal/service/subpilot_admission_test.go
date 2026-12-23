//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pilot/core"
	httpapi "github.com/Wei-Shaw/sub2api/internal/pilot/http"
	pilotruntime "github.com/Wei-Shaw/sub2api/internal/pilot/runtime"
	"github.com/Wei-Shaw/sub2api/internal/pilot/transport"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/stretchr/testify/require"
)

func pilotAdmissionAccount(id int64) Account {
	return Account{ID: id, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive,
		Schedulable: true, Concurrency: 1, GroupIDs: []int64{7},
		Extra: map[string]any{"openai_apikey_responses_websockets_v2_enabled": true}}
}

func TestSubPilotHardAdmissionAcrossGateways(t *testing.T) {
	ctx := t.Context()
	groupID := int64(7)
	for _, tc := range []struct {
		name string
		edit func(*Account)
	}{
		{"total", func(a *Account) { a.Extra["quota_limit"], a.Extra["quota_used"] = 10.0, 10.0 }},
		{"daily", func(a *Account) {
			a.Extra["quota_daily_limit"], a.Extra["quota_daily_used"], a.Extra["quota_daily_start"] = 10.0, 10.0, time.Now().UTC().Format(time.RFC3339)
		}},
		{"weekly", func(a *Account) {
			a.Extra["quota_weekly_limit"], a.Extra["quota_weekly_used"], a.Extra["quota_weekly_start"] = 10.0, 10.0, time.Now().UTC().Format(time.RFC3339)
		}},
		{"service-account-quota", func(a *Account) {
			a.Type = AccountTypeServiceAccount
			a.Extra["quota_limit"], a.Extra["quota_used"] = 10.0, 11.0
		}},
		{"private", func(a *Account) { owner := int64(42); a.OwnerUserID = &owner }},
		{"wrong-group", func(a *Account) { a.GroupIDs = []int64{8} }},
		{"manual-off", func(a *Account) { a.Schedulable = false }},
		{"expired", func(a *Account) {
			expired := time.Now().Add(-time.Hour)
			a.AutoPauseOnExpired = true
			a.ExpiresAt = &expired
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			account := pilotAdmissionAccount(11)
			tc.edit(&account)
			if tc.name == "total" || tc.name == "daily" || tc.name == "weekly" || tc.name == "service-account-quota" {
				require.True(t, account.IsQuotaExceeded())
			}
			repo := subPilotSoftCooldownAccountRepo{account: &account}
			openai := &OpenAIGatewayService{cfg: &config.Config{}, accountRepo: repo}
			gateway := &GatewayService{cfg: &config.Config{}, accountRepo: repo}
			for _, lastResort := range []bool{false, true} {
				require.Nil(t, openai.validateSubPilotOpenAIAccount(ctx, 11, &groupID, PlatformOpenAI, "gpt-5", false, OpenAIEndpointCapabilityResponses, OpenAIUpstreamTransportAny, "", []Account{account}, lastResort))
				require.Nil(t, gateway.validateSubPilotGatewayAccount(ctx, 11, &groupID, PlatformOpenAI, "gpt-5", []Account{account}, false, lastResort))
				_, err := openai.RevalidateSelectedOpenAIAccountForDispatch(ctx, &groupID, &account, OpenAIAccountDispatchRequirements{
					RequestedModel: "gpt-5", RequiredPlatform: PlatformOpenAI, RequiredTransport: OpenAIUpstreamTransportAny, SubPilotLastResort: lastResort,
				})
				require.ErrorIs(t, err, ErrNoAvailableAccounts)
			}
			require.Nil(t, openai.validateSubPilotOpenAIAccount(ctx, 11, &groupID, PlatformOpenAI, "gpt-5", false, OpenAIEndpointCapabilityResponses, OpenAIUpstreamTransportAny, "", nil, true))
			require.Nil(t, gateway.validateSubPilotGatewayAccount(ctx, 11, &groupID, PlatformOpenAI, "gpt-5", nil, false, true))
		})
	}
}

func TestSubPilotPrivacyAndUpstreamRestrictions(t *testing.T) {
	gid := int64(7)
	a := pilotAdmissionAccount(11)
	ctx := context.WithValue(t.Context(), ctxkey.Group, &Group{ID: gid, Platform: PlatformOpenAI, Hydrated: true, Status: StatusActive, RequirePrivacySet: true})
	o := &OpenAIGatewayService{cfg: &config.Config{}, accountRepo: subPilotSoftCooldownAccountRepo{account: &a}}
	for _, lastResort := range []bool{false, true} {
		require.Nil(t, o.validateSubPilotOpenAIAccount(ctx, 11, &gid, PlatformOpenAI, "gpt-5", false, OpenAIEndpointCapabilityResponses, OpenAIUpstreamTransportAny, "", []Account{a}, lastResort))
		_, err := o.RevalidateSelectedOpenAIAccountForDispatch(ctx, &gid, &a, OpenAIAccountDispatchRequirements{RequiredPlatform: PlatformOpenAI, RequestedModel: "gpt-5", SubPilotLastResort: lastResort})
		require.ErrorIs(t, err, ErrNoAvailableAccounts)
	}
	a.Extra["privacy_mode"] = PrivacyModeTrainingOff
	require.NotNil(t, o.validateSubPilotOpenAIAccount(ctx, 11, &gid, PlatformOpenAI, "gpt-5", false, OpenAIEndpointCapabilityResponses, OpenAIUpstreamTransportAny, "", nil, true))
	f := newLoadAwareRestrictionFixture(t, true, nil, nil)
	accounts := f.svc.accountRepo.(*mockAccountRepoForPlatform).accounts
	for _, lastResort := range []bool{false, true} {
		require.Nil(t, f.svc.validateSubPilotGatewayAccount(f.ctx, 1, &f.groupID, PlatformAnthropic, "claude-fable-5-1", accounts, false, lastResort))
		require.NotNil(t, f.svc.validateSubPilotGatewayAccount(f.ctx, 2, &f.groupID, PlatformAnthropic, "claude-fable-5-1", accounts, false, lastResort))
	}
}

func TestSubPilotNativeFallbackHonorsChannelRestrictions(t *testing.T) {
	const model = "claude-fable-5-1"
	for _, forcePlatform := range []bool{false, true} {
		for _, routed := range []bool{false, true} {
			var routes map[string][]int64
			if routed {
				routes = map[string][]int64{model: {1}}
			}
			f := newLoadAwareRestrictionFixture(t, true, map[string]int64{"sticky": 1}, routes)
			f.svc.cfg.Gateway.Scheduling.LoadBatchEnabled = false
			repo := f.svc.accountRepo.(*mockAccountRepoForPlatform)
			for i := range repo.accounts {
				repo.accounts[i].GroupIDs = []int64{f.groupID}
			}
			ctx := f.ctx
			if forcePlatform {
				ctx = context.WithValue(ctx, ctxkey.ForcePlatform, PlatformAnthropic)
			}
			sel, err := f.svc.SelectAccountWithLoadAwareness(ctx, &f.groupID, "sticky", model, nil, "", 0)
			require.NoError(t, err)
			require.Equal(t, int64(2), sel.Account.ID, "forced=%v,routed=%v", forcePlatform, routed)
			if sel.ReleaseFunc != nil {
				sel.ReleaseFunc()
			}
		}
	}
}

type pilotAdmissionSnapshot struct {
	*embeddedPilotFixture
	clientType string
	forcedID   string
}

func (s pilotAdmissionSnapshot) Snapshot(ctx context.Context, q httpapi.SnapshotQuery) (httpapi.ChannelSnapshot, error) {
	snap, err := s.embeddedPilotFixture.Snapshot(ctx, q)
	if len(snap.Candidates) > 0 {
		snap.Candidates[0].ClientType = s.clientType
	}
	snap.GroupConfig = httpapi.GroupConfigDTO{GroupID: "7", Enabled: true, ForcedAccountID: s.forcedID, ForcedFallback: "reject"}
	return snap, err
}

func setupPilotAdmission(t *testing.T, clientType, forcedID string) (*embeddedPilotFixture, *OpenAIGatewayService, context.Context) {
	t.Helper()
	resetOpenAIAdvancedSchedulerSettingCacheForTest()
	f := newEmbeddedPilotFixture(t, false)
	server := httpapi.NewServer(httpapi.ServerConfig{Runtime: f.store, SnapshotProvider: pilotAdmissionSnapshot{f, clientType, forcedID}, AdminStore: f, EventSink: f, Sub2APIProbeSecret: embeddedProbeKey, DispatchSharedSecret: "test-admission"})
	t.Cleanup(server.Wait)
	f.local = transport.Local{Handler: server, DispatchSecret: "test-admission"}
	f.install(t)
	cfg := newSchedulerTestOpenAIWSV2Config()
	cfg.Gateway.SubPilot = f.cfg
	svc := &OpenAIGatewayService{cfg: cfg, accountRepo: schedulerTestOpenAIAccountRepo{accounts: []Account{pilotAdmissionAccount(11)}}, cache: &schedulerTestGatewayCache{}, rateLimitService: newOpenAIAdvancedSchedulerRateLimitService("true"), concurrencyService: NewConcurrencyService(schedulerTestConcurrencyCache{})}
	return f, svc, WithSubPilotAPIKeyID(context.WithValue(t.Context(), ctxkey.ClientRequestID, "test-client"), 23)
}

func TestSubPilotPreviousResponseOwnerAndUsageID(t *testing.T) {
	for _, transport := range []OpenAIUpstreamTransport{OpenAIUpstreamTransportResponsesWebsocketV2Ingress, OpenAIUpstreamTransportAny} {
		t.Run(string(transport), func(t *testing.T) {
			f, svc, ctx := setupPilotAdmission(t, "", "99")
			gid := int64(7)
			require.NoError(t, svc.getOpenAIWSStateStore().BindResponseAccount(ctx, gid, "resp_owner", 11, time.Hour))
			selectOwner := func(id string, excluded map[int64]struct{}) (*AccountSelectionResult, OpenAIAccountScheduleDecision, error) {
				return svc.SelectAccountWithSchedulerForCapability(ctx, &gid, id, "", "gpt-5", excluded, transport, OpenAIEndpointCapabilityResponses, false, false, true, PlatformOpenAI)
			}
			for _, id := range []string{"resp_absent", "resp_owner"} {
				sel, d, err := selectOwner(id, map[int64]struct{}{11: {}})
				require.ErrorIs(t, err, ErrPreviousResponseOwnerUnavailable)
				require.Nil(t, sel)
				require.False(t, d.StickyPreviousHit)
				require.Zero(t, f.store.Inflight("11"))
			}
			sel, d, err := selectOwner("resp_owner", nil)
			require.NoError(t, err)
			require.True(t, d.StickyPreviousHit)
			require.Equal(t, int64(11), sel.Account.ID)
			require.NotEmpty(t, sel.SubPilotLeaseID)
			require.Equal(t, "test-client", sel.SubPilotRequestID)
			require.Equal(t, 1, f.store.Inflight("11"))
			if sel.ReleaseFunc != nil {
				sel.ReleaseFunc()
			}
			billingID := resolveUsageBillingRequestID(ctx, "provider")
			require.Equal(t, "client:test-client", billingID)
			log := &UsageLog{APIKeyID: 23, AccountID: 11, RequestID: billingID, RequestedModel: "gpt-5"}
			gateway := &GatewayService{cfg: svc.cfg}
			gateway.reportSubPilotSuccess(context.Background(), log, &recordUsageCoreInput{APIKey: &APIKey{ID: 23, GroupID: &gid}, SubPilotRequestID: sel.SubPilotRequestID, SubPilotLeaseID: sel.SubPilotLeaseID, QuotaPlatform: PlatformOpenAI}, nil, 1)
			select {
			case event := <-f.events:
				require.Equal(t, sel.SubPilotRequestID, event.RequestID)
				require.Equal(t, billingID, log.RequestID)
				require.Zero(t, f.store.Inflight("11"))
			case <-time.After(3 * time.Second):
				t.Fatal("no Pilot usage event")
			}
			require.Equal(t, "test-client", subPilotSuccessRequestID(ctx, "", billingID))
			require.Equal(t, "dispatch-turn", subPilotSuccessRequestID(ctx, "dispatch-turn", billingID))
		})
	}
}

func TestSubPilotDroppedLocalReportReleasesOnlyItsLease(t *testing.T) {
	f := newEmbeddedPilotFixture(t, false)
	client, _ := f.install(t)
	acquire := func(id string) string {
		lease := f.store.AcquireLease("11", id, 3, 60000, pilotruntime.LeaseMetadata{})
		require.True(t, lease.Acquired)
		return lease.LeaseID
	}
	other := acquire("other")
	dropped := acquire("dropped")
	report := subPilotReportSuccessRequest{AccountID: "11", RequestID: "dropped", LeaseID: dropped}
	// A private queue without a reader deterministically exercises overflow.
	client.enqueueReportTo(make(chan subPilotReportJob), subPilotReportSuccessPath, report)
	require.Equal(t, 1, f.store.Inflight("11"))
	failed := acquire("timed-out")
	expired, cancel := context.WithCancel(t.Context())
	cancel()
	client.reportFailure(expired, subPilotReportFailureRequest{AccountID: "11", RequestID: "timed-out", LeaseID: failed})
	client.releaseUnreportedLease(report)
	require.Equal(t, 1, f.store.Inflight("11"))
	require.True(t, f.store.ReleaseLease(other).Active)
	require.Zero(t, f.store.Inflight("11"))
	require.Empty(t, f.events)
}

func TestSubPilotClientAccessOnNativePaths(t *testing.T) {
	f := newEmbeddedPilotFixture(t, false)
	ctx := t.Context()
	uninstall, err := InstallPilotDispatch(ctx, f.cfg, f.local, embeddedProbeKey, func(group, account, client string) bool {
		return group != "7" || account != "11" || client == core.ClientTypeClaudeCode
	})
	require.NoError(t, err)
	t.Cleanup(uninstall)
	cfg := testConfig()
	cfg.Gateway.SubPilot = f.cfg
	gid := int64(7)
	account := pilotAdmissionAccount(11)
	gateway := &GatewayService{
		cfg:                cfg,
		groupRepo:          &mockGroupRepoForGateway{singleAccounts: map[int64]int64{gid: account.ID}},
		accountRepo:        subPilotSoftCooldownAccountRepo{account: &account},
		concurrencyService: NewConcurrencyService(&mockConcurrencyCache{}),
	}
	sel, forced, err := gateway.tryForceSingleAccountGroup(ctx, &gid)
	require.NoError(t, err)
	require.False(t, forced)
	require.Nil(t, sel)
	cc := SetClaudeCodeClient(ctx, true)
	sel, forced, err = gateway.tryForceSingleAccountGroup(cc, &gid)
	require.NoError(t, err)
	require.True(t, forced)
	require.Equal(t, account.ID, sel.Account.ID)
	if sel.ReleaseFunc != nil {
		sel.ReleaseFunc()
	}
	require.Zero(t, f.store.Inflight("11"))
	oai := &OpenAIGatewayService{cfg: cfg, accountRepo: schedulerTestOpenAIAccountRepo{accounts: []Account{account, pilotAdmissionAccount(12)}}}
	visible, err := oai.listSchedulableAccounts(ctx, &gid, PlatformOpenAI)
	require.NoError(t, err)
	require.Len(t, visible, 1)
	require.Equal(t, int64(12), visible[0].ID)
	_, err = oai.RevalidateSelectedOpenAIAccountForDispatch(ctx, &gid, &account, OpenAIAccountDispatchRequirements{RequestedModel: "gpt-5", RequiredPlatform: PlatformOpenAI})
	require.ErrorIs(t, err, ErrNoAvailableAccounts)
	uninstall()
	require.True(t, gateway.gatewayAccountVisible(ctx, &account, &gid))
}

func TestSubPilotClientRestrictionAndForcedFallback(t *testing.T) {
	for _, tc := range []struct {
		name, clientType, forcedID string
		cc, allowed                bool
	}{
		{"ordinary-to-cc", core.ClientTypeClaudeCode, "", false, false},
		{"cc-to-ordinary", core.ClientTypeNormal, "", true, false},
		{"ordinary", core.ClientTypeNormal, "", false, true},
		{"cc", core.ClientTypeClaudeCode, "", true, true},
		{"forced-missing-can-switch", "", "99", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, svc, ctx := setupPilotAdmission(t, tc.clientType, tc.forcedID)
			ctx = SetClaudeCodeClient(ctx, tc.cc)
			gid := int64(7)
			selection, _, err := svc.SelectAccountWithScheduler(ctx, &gid, "", "", "gpt-5", nil, OpenAIUpstreamTransportAny, false)
			if !tc.allowed {
				require.Error(t, err)
				require.Nil(t, selection)
				require.Zero(t, f.store.Inflight("11"))
				return
			}
			require.NoError(t, err)
			require.Equal(t, int64(11), selection.Account.ID)
			if selection.ReleaseFunc != nil {
				selection.ReleaseFunc()
			}
			if tc.forcedID != "" {
				require.Empty(t, selection.SubPilotLeaseID)
			} else {
				require.NotEmpty(t, selection.SubPilotLeaseID)
				svc.ReleaseSubPilotLease(ctx, SubPilotFailureInput{Account: selection.Account, LeaseID: selection.SubPilotLeaseID, RequestID: selection.SubPilotRequestID})
				require.Eventually(t, func() bool { return f.store.Inflight("11") == 0 }, time.Second, time.Millisecond)
			}
		})
	}
}
