//go:build unit

package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

type pilotDispatchEvent struct {
	Path            string
	RequestID       string   `json:"request_id"`
	LeaseID         string   `json:"lease_id"`
	AccountID       string   `json:"account_id"`
	ForcedAccountID string   `json:"forced_account_id"`
	ForcedFallback  string   `json:"forced_fallback"`
	StatusCode      int      `json:"status_code"`
	RequestType     string   `json:"request_type"`
	Model           string   `json:"model"`
	SessionKey      string   `json:"session_key"`
	Excluded        []string `json:"excluded_account_ids"`
}

type gatewayPilotObserver struct {
	released []service.SubPilotFailureInput
	failed   []service.SubPilotFailureInput
}

func (g *gatewayPilotObserver) ReleaseSubPilotLease(_ context.Context, in service.SubPilotFailureInput) {
	g.released = append(g.released, in)
}

func (g *gatewayPilotObserver) ReportSubPilotFailure(_ context.Context, in service.SubPilotFailureInput) service.SubPilotRetryDirective {
	g.failed = append(g.failed, in)
	return service.SubPilotRetryDirective{}
}

func TestGatewayPilotLeaseSettlesOnceAcrossEarlyExitAndDroppedUsage(t *testing.T) {
	ctx := t.Context()
	gateway := &gatewayPilotObserver{}
	p := openAIPilotAttempt{gateway: gateway}
	account := &service.Account{ID: 11}
	selected := func(id string) *service.AccountSelectionResult {
		return &service.AccountSelectionResult{Account: account, SubPilotRequestID: "req-" + id, SubPilotLeaseID: id}
	}
	p.begin(ctx, selected("warmup"))
	p.begin(ctx, selected("profit-veto"))
	p.release(ctx)
	p.release(ctx)
	require.Len(t, gateway.released, 2)
	require.Equal(t, "req-warmup", gateway.released[0].RequestID)
	require.Equal(t, "profit-veto", gateway.released[1].LeaseID)
	c, _ := newOpenAIResponsesFailoverTestContext(t, ctx)
	key := &service.APIKey{ID: 1}
	p.begin(ctx, selected("partial-stream"))
	p.fail(c, key, "model", "session", true, &service.UpstreamFailoverError{StatusCode: 502})
	require.Len(t, gateway.failed, 1)
	require.Equal(t, "req-partial-stream", gateway.failed[0].RequestID)
	require.Empty(t, p.takeSuccess().leaseID)
	p.begin(ctx, selected("canceled"))
	p.fail(c, key, "model", "session", false, context.Canceled)
	require.Len(t, gateway.failed, 1)
	require.Len(t, gateway.released, 3)
	require.Equal(t, "req-canceled", gateway.released[2].RequestID)
	p.begin(ctx, selected("dropped"))
	out := p.takeSuccess()
	p.release(ctx)
	require.Len(t, gateway.released, 3)
	_, abandon := wrapUsageRecordTaskContext(out.usageContext(ctx, gateway, account), func(context.Context) { t.Fatal("abandoned usage ran") })
	abandon()
	require.Len(t, gateway.released, 4)
	require.Equal(t, "req-dropped", gateway.released[3].RequestID)
}

type pilotDispatchFixture struct {
	selected chan pilotDispatchEvent
	failures chan pilotDispatchEvent
	released chan pilotDispatchEvent
	account  atomic.Int64
	retry    bool
	handler  *OpenAIGatewayHandler
	upstream *openAIResponsesFailoverCancelUpstream
}

func newPilotDispatchFixture(t *testing.T, retry bool) *pilotDispatchFixture {
	t.Helper()
	f := &pilotDispatchFixture{
		selected: make(chan pilotDispatchEvent, 12), failures: make(chan pilotDispatchEvent, 12),
		released: make(chan pilotDispatchEvent, 12), retry: retry,
		upstream: &openAIResponsesFailoverCancelUpstream{},
	}
	f.account.Store(1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v1/dispatch/runtime-config" {
			_, _ = fmt.Fprint(w, `{"dispatchEnabled":true,"dispatchSelectTimeoutMs":1000}`)
			return
		}
		var event pilotDispatchEvent
		if err := json.NewDecoder(r.Body).Decode(&event); err != nil {
			t.Errorf("invalid dispatch input: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		event.Path = r.URL.Path
		switch event.Path {
		case "/v1/dispatch/select":
			f.selected <- event
			account := f.account.Load()
			_, _ = fmt.Fprintf(w, `{"decision":"selected","reason":"last_resort","account":{"id":"%d"},"lease":{"id":"lease-%d"},"retry_policy":{"attempt_timeout_ms":4000,"remaining_budget_ms":8000}}`, account, account)
			return
		case "/v1/dispatch/report-failure":
			f.failures <- event
			if f.retry && f.account.CompareAndSwap(1, 2) {
				w.Header().Set("X-SubPilot-Retry-Action", "retry_next")
				w.Header().Set("X-SubPilot-Remaining-Attempts", "1")
				w.Header().Set("X-SubPilot-Remaining-Budget-Ms", "5000")
			} else {
				w.Header().Set("X-SubPilot-Retry-Action", "stop")
			}
		case "/v1/dispatch/release-lease":
			f.released <- event
		default:
			t.Errorf("unexpected Pilot path %s", event.Path)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(srv.Close)
	f.handler = newOpenAIResponsesFailoverTestHandler(t, f.upstream)
	f.handler.cfg.Gateway.SubPilot = config.SubPilotConfig{Enabled: true, BaseURL: srv.URL, TimeoutMS: 1000}
	return f
}

func nextPilotEvent(t *testing.T, events <-chan pilotDispatchEvent) pilotDispatchEvent {
	t.Helper()
	select {
	case event := <-events:
		return event
	case <-time.After(2 * time.Second):
		t.Fatal("missing Pilot event")
		return pilotDispatchEvent{}
	}
}

func TestOpenAIPilotHTTPFailureStopsBeforeNativeSwitch(t *testing.T) {
	for _, path := range []string{"/v1/responses", "/v1/messages", "/v1/alpha/search"} {
		t.Run(path, func(t *testing.T) {
			f := newPilotDispatchFixture(t, false)
			c, rec := newOpenAIResponsesFailoverTestContext(t, context.Background())
			apiKey, ok := middleware.GetAPIKeyFromContext(c)
			require.True(t, ok)
			apiKey.Group.AllowMessagesDispatch = true
			switch path {
			case "/v1/messages":
				c.Request = httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"model":"gpt-5.1","messages":[{"role":"user","content":"hello"}],"max_tokens":32}`))
				c.Request.Header.Set("Content-Type", "application/json")
				f.handler.Messages(c)
			case "/v1/alpha/search":
				c.Request = httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"model":"gpt-5.1","commands":{"search_query":[{"q":"example"}]}}`))
				f.handler.AlphaSearch(c)
			default:
				f.handler.Responses(c)
			}
			require.Equal(t, []int64{1}, f.upstream.calls(), "status %d, response %s", rec.Code, rec.Body.String())
			selected := nextPilotEvent(t, f.selected)
			failed := nextPilotEvent(t, f.failures)
			require.Equal(t, selected.RequestID, failed.RequestID)
			require.Equal(t, "lease-1", failed.LeaseID)
			require.Equal(t, "1", failed.AccountID)
			require.Equal(t, "sync", failed.RequestType)
			require.Equal(t, 520, failed.StatusCode)
			require.Empty(t, f.failures)
			require.Empty(t, f.selected)
			require.Equal(t, 4*time.Second, service.SubPilotAttemptTimeoutFromContext(c.Request.Context()))
		})
	}
}

func TestOpenAIPilotAlphaToolRejectionDoesNotDisableAccount(t *testing.T) {
	for _, status := range []int{401, 403, 404, 405} {
		require.True(t, openAIAlphaSearchToolRejection(&service.UpstreamFailoverError{StatusCode: status}))
	}
	require.True(t, openAIAlphaSearchToolRejection(&service.UpstreamFailoverError{StatusCode: 400, Reason: service.OpenAIAlphaSearchRejectedReason}))
	require.False(t, openAIAlphaSearchToolRejection(&service.UpstreamFailoverError{StatusCode: 403, Reason: service.OpenAIUpstreamAccessStateReason}))
	require.False(t, openAIAlphaSearchToolRejection(&service.UpstreamFailoverError{StatusCode: 503}))
}

func TestOpenAIPilotHTTPRetryExcludesFirstAccount(t *testing.T) {
	f := newPilotDispatchFixture(t, true)
	c, _ := newOpenAIResponsesFailoverTestContext(t, service.WithSubPilotDispatchID(context.Background(), "request-1"))
	f.handler.Responses(c)
	require.Equal(t, []int64{1, 2}, f.upstream.calls())
	nextPilotEvent(t, f.selected)
	second := nextPilotEvent(t, f.selected)
	require.Equal(t, []string{"1"}, second.Excluded)
	require.Equal(t, "lease-1", nextPilotEvent(t, f.failures).LeaseID)
	require.Equal(t, "lease-2", nextPilotEvent(t, f.failures).LeaseID)
	require.True(t, subPilotRetryShouldStop(c))
	require.Empty(t, f.failures)
}

func TestOpenAIPilotCancellationOnlyReleasesLease(t *testing.T) {
	f := newPilotDispatchFixture(t, false)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f.upstream.onFirstDo = cancel
	c, _ := newOpenAIResponsesFailoverTestContext(t, ctx)
	f.handler.Responses(c)
	require.Equal(t, []int64{1}, f.upstream.calls())
	require.Equal(t, statusClientClosedRequest, c.Writer.Status())
	require.Equal(t, "lease-1", nextPilotEvent(t, f.released).LeaseID)
	require.Empty(t, f.failures)
}

func TestOpenAIPilotWSLeasePerTurnAndSingleFailure(t *testing.T) {
	f := newPilotDispatchFixture(t, false)
	gateway := f.handler.gatewayService
	c, _ := newOpenAIResponsesFailoverTestContext(t, context.Background())
	key, ok := middleware.GetAPIKeyFromContext(c)
	require.True(t, ok)
	ctx := c.Request.Context()
	p := openAIPilotWS{openAIPilotAttempt: openAIPilotAttempt{gateway: gateway}}
	initial := &service.AccountSelectionResult{Account: &service.Account{ID: 1, Platform: service.PlatformOpenAI}}
	require.Nil(t, gateway.AcquireSubPilotWSTurnLease(ctx, initial, key.GroupID, "gpt-test", "session"))
	require.Empty(t, f.selected)
	initial.SubPilotLeaseID, initial.SubPilotRequestID = "first-lease", "first-request"
	p.startTurn(ctx, 1, "gpt-test", initial)
	success := p.finishTurn(c, key, "session", &service.OpenAIForwardResult{OpenAIWSMode: true, UpstreamTerminalEvent: "response.completed"}, nil)
	require.Equal(t, "first-lease", success.leaseID)
	require.Equal(t, "first-request", success.requestID)
	next := gateway.AcquireSubPilotWSTurnLease(ctx, initial, key.GroupID, "next-model", "session")
	require.NotNil(t, next)
	selected := nextPilotEvent(t, f.selected)
	require.Equal(t, "1", selected.ForcedAccountID)
	require.Equal(t, "reject", selected.ForcedFallback)
	require.NotEqual(t, initial.SubPilotRequestID, next.SubPilotRequestID)
	require.NotEqual(t, initial.SubPilotLeaseID, next.SubPilotLeaseID)
	p.startTurn(service.WithSubPilotAttemptTimeout(ctx, next), 2, "next-model", next)
	err := &service.UpstreamFailoverError{StatusCode: http.StatusTooManyRequests}
	out := p.finishTurn(c, key, "session", nil, err)
	require.True(t, out.directive.ShouldStop())
	require.Empty(t, out.leaseID)
	p.finishTurn(c, key, "session", nil, err) // same error returned by Proxy after the relay hook
	p.release(ctx)
	report := nextPilotEvent(t, f.failures)
	require.Equal(t, "ws_v2", report.RequestType)
	require.Equal(t, selected.RequestID, report.RequestID)
	require.Equal(t, "next-model", report.Model)
	require.Equal(t, "session", report.SessionKey)
	require.Equal(t, "lease-1", report.LeaseID)
	require.Equal(t, http.StatusTooManyRequests, report.StatusCode)
	require.Empty(t, f.failures)
	f.account.Store(2)
	require.Nil(t, gateway.AcquireSubPilotWSTurnLease(ctx, initial, key.GroupID, "gpt-test", "session"))
	require.Equal(t, "lease-2", nextPilotEvent(t, f.released).LeaseID)
}

func TestOpenAIPilotPartialAndTerminalFailureCannotReportSuccess(t *testing.T) {
	f := newPilotDispatchFixture(t, false)
	c, _ := newOpenAIResponsesFailoverTestContext(t, context.Background())
	key, _ := middleware.GetAPIKeyFromContext(c)
	ctx := c.Request.Context()
	p := openAIPilotAttempt{gateway: f.handler.gatewayService}
	selection := &service.AccountSelectionResult{Account: &service.Account{ID: 1}, SubPilotLeaseID: "sample", SubPilotRequestID: "request"}
	p.begin(ctx, selection)
	res := &service.OpenAIForwardResult{Usage: service.OpenAIUsage{InputTokens: 9, OutputTokens: 3}, Stream: true}
	out := p.finishHTTP(c, key, "gpt", "session", true, res, errors.New("upstream connection reset"))
	require.Empty(t, out.leaseID)
	require.Equal(t, 3, res.Usage.OutputTokens)
	require.Equal(t, "stream", nextPilotEvent(t, f.failures).RequestType)
	p.begin(ctx, selection)
	res.OpenAIWSMode = true
	res.UpstreamTerminalEvent = "response.failed"
	require.Empty(t, p.finish(ctx, c, key, "gpt", "session", true, 2, res, nil).leaseID)
	require.Equal(t, http.StatusBadGateway, nextPilotEvent(t, f.failures).StatusCode)
	p.begin(ctx, selection)
	res.UpstreamTerminalEvent = "response.cancelled"
	require.Empty(t, p.finish(ctx, c, key, "gpt", "session", true, 3, res, nil).leaseID)
	require.Equal(t, "sample", nextPilotEvent(t, f.released).LeaseID)
	p.begin(ctx, selection)
	require.Empty(t, p.finish(ctx, c, key, "gpt", "session", true, 4, &service.OpenAIForwardResult{OpenAIWSMode: true}, nil).leaseID)
	require.Equal(t, "sample", nextPilotEvent(t, f.released).LeaseID)
	require.Empty(t, f.failures)
}

func TestOpenAIPilotExpiredBudgetReleasesSlotAndPreventsBackoff(t *testing.T) {
	f := newPilotDispatchFixture(t, false)
	c, _ := newOpenAIResponsesFailoverTestContext(t, context.Background())
	p := openAIPilotAttempt{gateway: f.handler.gatewayService}
	remaining := time.Duration(0)
	var released int
	selection := &service.AccountSelectionResult{Account: &service.Account{ID: 1}, SubPilotLeaseID: "expired", SubPilotRequestID: "request", SubPilotRemainingBudget: &remaining, ReleaseFunc: func() { released++ }}
	require.False(t, p.startHTTP(c, selection))
	p.release(c.Request.Context())
	require.Equal(t, 1, released)
	require.False(t, waitOpenAIPilotRetry(c.Request.Context(), time.Minute))
	require.Equal(t, "expired", nextPilotEvent(t, f.released).LeaseID)
	require.Empty(t, f.upstream.calls())
	require.Empty(t, f.failures)
}
