//go:build unit

package service

import (
	"context"
	"encoding/json"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pilot/core"
	httpapi "github.com/Wei-Shaw/sub2api/internal/pilot/http"
	"github.com/Wei-Shaw/sub2api/internal/pilot/runtime"
	"github.com/Wei-Shaw/sub2api/internal/pilot/transport"
	"github.com/stretchr/testify/require"
)

// Use real dispatch handlers, request signing and lease accounting. Only the
// database-backed config/snapshot and event sink are replaced by memory.
type embeddedPilotFixture struct {
	httpapi.AdminStore
	enabled  atomic.Bool
	failOpen bool
	events   chan httpapi.DispatchEvent
	store    *runtime.MemoryStore
	local    transport.Local
	cfg      config.SubPilotConfig
}

const embeddedProbeKey = "test-runtime"

func newEmbeddedPilotFixture(t *testing.T, failOpen bool) *embeddedPilotFixture {
	t.Helper()
	f := &embeddedPilotFixture{
		failOpen: failOpen,
		events:   make(chan httpapi.DispatchEvent, 8),
		store:    runtime.NewMemoryStore(runtime.WithEmbeddedLeases()),
		cfg: config.SubPilotConfig{
			Enabled: true, BaseURL: "https://legacy-pilot.invalid", SharedSecret: "test-legacy",
			TimeoutMS: 500, FailOpen: !failOpen,
		},
	}
	f.enabled.Store(true)
	const signingKey = "test-dispatch"
	srv := httpapi.NewServer(httpapi.ServerConfig{
		Runtime: f.store, SnapshotProvider: f, AdminStore: f, EventSink: f,
		Sub2APIProbeSecret: embeddedProbeKey, DispatchSharedSecret: signingKey,
	})
	t.Cleanup(srv.Wait)
	f.local = transport.Local{Handler: srv, DispatchSecret: signingKey}
	return f
}

func (f *embeddedPilotFixture) GetRuntimeConfig(context.Context) (httpapi.RuntimeConfigDTO, error) {
	return httpapi.RuntimeConfigDTO{
		DispatchEnabled: f.enabled.Load(), DispatchFailOpen: f.failOpen, DispatchSelectTimeoutMS: 750,
		DispatchAutoBypassFailures: 1, DispatchAutoRecover: true,
	}, nil
}

func (f *embeddedPilotFixture) Snapshot(_ context.Context, q httpapi.SnapshotQuery) (httpapi.ChannelSnapshot, error) {
	if q.APIKeyID != "23" || q.Platform != PlatformOpenAI || q.GroupID != "7" || q.Model != "gpt-5" {
		return httpapi.ChannelSnapshot{}, nil
	}
	return httpapi.ChannelSnapshot{
		GroupID: q.GroupID,
		Candidates: []core.ChannelCandidate{{
			AccountID: "11", Platform: q.Platform, GroupIDs: []string{q.GroupID},
			Enabled: true, HealthStatus: core.HealthHealthy, MaxConcurrency: 1,
			Requests24h: 100, SuccessRate24h: 1,
		}},
	}, nil
}

func (f *embeddedPilotFixture) Publish(_ context.Context, event httpapi.DispatchEvent) error {
	f.events <- event
	return nil
}

func (f *embeddedPilotFixture) install(t *testing.T) (*subPilotClient, func()) {
	t.Helper()
	uninstall, err := InstallPilotDispatch(t.Context(), f.cfg, f.local, embeddedProbeKey)
	require.NoError(t, err)
	t.Cleanup(uninstall)
	client := newSubPilotClient(f.cfg)
	require.NotNil(t, client)
	require.NotSame(t, subPilotSharedHTTPClient, client.client)
	return client, uninstall
}

func embeddedPilotRequest(id string) subPilotSelectRequest {
	return subPilotSelectRequest{RequestID: id, APIKeyID: "23", Platform: PlatformOpenAI, GroupID: "7", Model: "gpt-5", SessionKey: "session"}
}

func TestSubPilotEmbeddedDispatchLifecycle(t *testing.T) {
	ctx := t.Context()
	f := newEmbeddedPilotFixture(t, true)
	cfg := &config.Config{Gateway: config.GatewayConfig{SubPilot: f.cfg}}
	gateway := &GatewayService{cfg: cfg}
	openai := &OpenAIGatewayService{cfg: cfg}
	legacy := gateway.subPilotClient()
	require.Same(t, subPilotSharedHTTPClient, legacy.client)

	client, uninstall := f.install(t)
	require.Same(t, client, gateway.subPilotClient())
	require.Same(t, client, openai.subPilotClient())
	require.True(t, client.takeoverActive(ctx))
	require.Equal(t, 750, client.runtimeConfig(ctx).DispatchSelectTimeoutMS)
	other := f.cfg
	other.SharedSecret = "test-other"
	require.Same(t, subPilotSharedHTTPClient, newSubPilotClient(other).client)
	_, err := InstallPilotDispatch(ctx, f.cfg, f.local, embeddedProbeKey)
	require.Error(t, err)
	require.Same(t, client, gateway.subPilotClient())

	selectOne := func(id string) *subPilotSelectResult {
		t.Helper()
		rec, owned, err := client.recommendAccountWithOwnership(ctx, embeddedPilotRequest(id))
		require.NoError(t, err)
		require.True(t, owned)
		require.NotNil(t, rec)
		require.Equal(t, "selected", rec.Decision)
		require.Equal(t, int64(11), rec.AccountID)
		require.True(t, runtime.IsEmbeddedLease(rec.LeaseID))
		require.Equal(t, 1, f.store.Inflight("11"))
		return rec
	}
	nextEvent := func(rec *subPilotSelectResult, kind httpapi.EventType) httpapi.DispatchEvent {
		t.Helper()
		select {
		case event := <-f.events:
			require.Equal(t, kind, event.Type)
			require.Equal(t, rec.RequestID, event.RequestID)
			require.Equal(t, rec.LeaseID, event.LeaseID)
			require.Equal(t, "11", event.AccountID)
			require.Equal(t, "23", event.APIKeyID)
			require.Equal(t, "7", event.GroupID)
			require.Zero(t, f.store.Inflight("11"))
			return event
		case <-time.After(3 * time.Second):
			t.Fatal("missing dispatch outcome")
			return httpapi.DispatchEvent{}
		}
	}

	first := selectOne("ok")
	busy, owned, err := client.recommendAccountWithOwnership(ctx, embeddedPilotRequest("busy"))
	require.NoError(t, err)
	require.True(t, owned)
	require.NotNil(t, busy)
	require.Equal(t, "no_channel", busy.Decision)
	require.Empty(t, busy.LeaseID)
	require.Equal(t, 1, f.store.Inflight("11"))
	groupID := int64(7)
	apiKey := &APIKey{ID: 23, GroupID: &groupID}
	cost := &CostBreakdown{TotalCost: 0.5}
	openai.reportSubPilotSuccess(ctx, &UsageLog{RequestID: first.RequestID, APIKeyID: 23, AccountID: 11, RequestedModel: "gpt-5"},
		&OpenAIRecordUsageInput{APIKey: apiKey, SubPilotLeaseID: first.LeaseID, SubPilotSessionKey: "session", QuotaPlatform: PlatformOpenAI}, cost, 2)
	event := nextEvent(first, httpapi.EventSuccess)
	require.Equal(t, "session", event.SessionKey)
	require.Equal(t, 0.25, event.OfficialUSDUsed)
	require.Equal(t, 0.5, cost.TotalCost)

	// The original client still owns this lease even after routing is restored.
	second := selectOne("release")
	uninstall()
	require.Same(t, legacy, gateway.subPilotClient())
	releaseSubPilotRecommendation(client, second)
	require.Eventually(t, func() bool { return f.store.Inflight("11") == 0 }, 3*time.Second, time.Millisecond)
	require.Empty(t, f.events)
	client, _ = f.install(t)
	uninstall()
	require.Same(t, client, openai.subPilotClient())

	last := selectOne("failed")
	directive := gateway.ReportSubPilotFailure(ctx, SubPilotFailureInput{
		RequestID: last.RequestID, LeaseID: last.LeaseID, Account: &Account{ID: 11}, APIKey: apiKey,
		Platform: PlatformOpenAI, Model: "gpt-5", StatusCode: http.StatusBadGateway,
	})
	require.True(t, directive.RequiresNextAccount())
	require.Equal(t, http.StatusBadGateway, nextEvent(last, httpapi.EventFailure).StatusCode)
}

func TestSubPilotEmbeddedLateReportsStayOffExternalClient(t *testing.T) {
	ctx := t.Context()
	f := newEmbeddedPilotFixture(t, true)
	local, detach := f.install(t)
	selected, err := local.recommendAccount(ctx, embeddedPilotRequest("late"))
	require.NoError(t, err)
	require.NotNil(t, selected)
	require.True(t, runtime.IsEmbeddedLease(selected.LeaseID))
	detach()

	// Copy the reinstated client so this test never modifies a cached transport.
	external := *newSubPilotClient(f.cfg)
	require.False(t, external.embedded)
	outbound := make(chan string, 8)
	external.client = &http.Client{Transport: transport.Local{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			LeaseID string `json:"lease_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			outbound <- "invalid body"
		} else {
			outbound <- r.URL.Path + " " + body.LeaseID
		}
		w.WriteHeader(http.StatusNoContent)
	})}}
	report := func(id string) SubPilotRetryDirective {
		external.reportSuccess(ctx, subPilotReportSuccessRequest{LeaseID: id})
		external.releaseLease(ctx, subPilotReleaseLeaseRequest{LeaseID: id})
		return external.reportFailure(ctx, subPilotReportFailureRequest{LeaseID: id})
	}
	require.Equal(t, SubPilotRetryDirective{}, report(selected.LeaseID))
	require.Equal(t, 1, f.store.Inflight("11"))
	const old = "lease_abc_11_1000_1"
	report(old)
	got := make([]string, 0, 3)
	for len(got) < 3 {
		select {
		case item := <-outbound:
			got = append(got, item)
		case <-time.After(3 * time.Second):
			t.Fatal("legacy reports did not reach transport")
		}
	}
	require.ElementsMatch(t, []string{subPilotReleaseLeasePath + " " + old, subPilotReportSuccessPath + " " + old, subPilotReportFailurePath + " " + old}, got)
	releaseSubPilotRecommendation(local, selected)
	require.Eventually(t, func() bool { return f.store.Inflight("11") == 0 }, 3*time.Second, time.Millisecond)
	require.Empty(t, outbound)
}

func TestSubPilotEmbeddedDispatchActivation(t *testing.T) {
	ctx := t.Context()
	f := newEmbeddedPilotFixture(t, true)
	legacy := newSubPilotClient(f.cfg)
	disabled := f.cfg
	disabled.Enabled = false
	_, err := InstallPilotDispatch(ctx, disabled, f.local, embeddedProbeKey)
	require.Error(t, err)
	require.Nil(t, newSubPilotClient(disabled))
	_, err = InstallPilotDispatch(ctx, f.cfg, f.local, "wrong-runtime-key")
	require.Error(t, err)
	require.Same(t, legacy, newSubPilotClient(f.cfg))

	f.enabled.Store(false)
	client, _ := f.install(t)
	require.False(t, client.takeoverActive(ctx))
	rec, owned, err := client.recommendAccountWithOwnership(ctx, embeddedPilotRequest("off"))
	require.NoError(t, err)
	require.Nil(t, rec)
	require.False(t, owned)
	require.Zero(t, f.store.Inflight("11"))
	f.enabled.Store(true)
	client.refreshRuntimeConfig()
	require.True(t, client.takeoverActive(ctx))
}

func TestSubPilotEmbeddedDispatchInvalidSignature(t *testing.T) {
	for _, tc := range []struct {
		name     string
		failOpen bool
	}{
		{"fallback", true},
		{"fail_closed", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newEmbeddedPilotFixture(t, tc.failOpen)
			// Runtime GET remains authenticated, but the real POST must reject
			// a signature from a different dispatch key before leasing.
			f.local.DispatchSecret = "wrong-dispatch-key"
			client, _ := f.install(t)
			for i := 0; i < 2; i++ {
				rec, owned, err := client.recommendAccountWithOwnership(t.Context(), embeddedPilotRequest("invalid"))
				require.Nil(t, rec)
				require.Equal(t, !tc.failOpen, owned)
				if tc.failOpen {
					require.NoError(t, err)
				} else {
					require.Error(t, err)
				}
				require.True(t, client.isBypassed())
				require.Equal(t, !tc.failOpen, client.takeoverActive(t.Context()))
				require.Zero(t, f.store.Inflight("11"))
			}
		})
	}
}
