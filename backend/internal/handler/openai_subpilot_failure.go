package handler

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	coderws "github.com/coder/websocket"
	"github.com/gin-gonic/gin"
)

func (h *OpenAIGatewayHandler) reportSubPilotForwardFailure(c *gin.Context, apiKey *service.APIKey, account *service.Account, selection *service.AccountSelectionResult, model string, sessionKey string, stream bool, failoverErr *service.UpstreamFailoverError, err error) {
	h.reportSubPilotForwardFailureWithCode(c, apiKey, account, selection, model, sessionKey, stream, failoverErr, err, "")
}

func (h *OpenAIGatewayHandler) reportSubPilotForwardFailureWithCode(c *gin.Context, apiKey *service.APIKey, account *service.Account, selection *service.AccountSelectionResult, model string, sessionKey string, stream bool, failoverErr *service.UpstreamFailoverError, err error, errorCode string) {
	if h == nil || h.gatewayService == nil || selection == nil || selection.SubPilotLeaseID == "" || account == nil || c == nil || c.Request == nil {
		storeSubPilotRetryDirective(c, service.SubPilotRetryDirective{})
		return
	}
	input := openAIPilotFailure(c.Request.Context(), apiKey, account, selection, model, sessionKey, stream, failoverErr, err)
	input.ErrorCode = errorCode
	storeSubPilotRetryDirective(c, h.gatewayService.ReportSubPilotFailure(c.Request.Context(), input))
}

func openAIPilotFailure(ctx context.Context, apiKey *service.APIKey, account *service.Account, selection *service.AccountSelectionResult, model, sessionKey string, stream bool, failoverErr *service.UpstreamFailoverError, err error) service.SubPilotFailureInput {
	statusCode := 0
	errorMessage := ""
	if failoverErr != nil {
		statusCode = failoverErr.StatusCode
		errorMessage = service.ExtractUpstreamErrorMessage(failoverErr.ResponseBody)
	}
	if strings.TrimSpace(errorMessage) == "" && err != nil {
		errorMessage = err.Error()
	}
	return service.SubPilotFailureInput{
		LeaseID: selection.SubPilotLeaseID, APIKey: apiKey, Account: account,
		RequestID: selection.SubPilotRequestID, Model: model, SessionKey: sessionKey,
		StatusCode: statusCode, ErrorMessage: service.SanitizeUpstreamErrorMessage(errorMessage), Stream: stream,
		QuotaPlatform: service.QuotaPlatform(ctx, apiKey),
	}
}

// A selection owns exactly one outcome, independently of billing. A failed
// stream can still have billable tokens. Only an upstream success transfers
// lease ownership to the asynchronous usage worker.
type pilotGateway interface {
	ReleaseSubPilotLease(context.Context, service.SubPilotFailureInput)
	ReportSubPilotFailure(context.Context, service.SubPilotFailureInput) service.SubPilotRetryDirective
}

type openAIPilotAttempt struct {
	gateway pilotGateway
	active  atomic.Pointer[service.AccountSelectionResult]
}

func (p *openAIPilotAttempt) begin(ctx context.Context, selection *service.AccountSelectionResult) {
	p.release(ctx)
	if subPilotLeaseID(selection) != "" {
		p.active.Store(selection)
	}
}

func (p *openAIPilotAttempt) release(ctx context.Context) {
	if selected := p.active.Swap(nil); selected != nil {
		p.gateway.ReleaseSubPilotLease(ctx, service.SubPilotFailureInput{
			RequestID: selected.SubPilotRequestID, Account: selected.Account, LeaseID: selected.SubPilotLeaseID,
		})
	}
}

// Generic forwards can return billable partial output on failure. Transfer
// ownership only for successful forwards, leaving failed usage unassociated.
func (p *openAIPilotAttempt) takeSuccess() openAIPilotOutcome {
	if selected := p.active.Swap(nil); selected != nil {
		return openAIPilotOutcome{leaseID: selected.SubPilotLeaseID, requestID: selected.SubPilotRequestID}
	}
	return openAIPilotOutcome{}
}

func (p *openAIPilotAttempt) fail(c *gin.Context, key *service.APIKey, model, session string, stream bool, err error) {
	p.failWithCode(c, key, model, session, stream, err, "")
}

func (p *openAIPilotAttempt) failWithCode(c *gin.Context, key *service.APIKey, model, session string, stream bool, err error, code string) {
	var failover *service.UpstreamFailoverError
	errors.As(err, &failover)
	selection := p.active.Swap(nil)
	if selection == nil {
		storeSubPilotRetryDirective(c, service.SubPilotRetryDirective{})
		return
	}
	ctx := c.Request.Context()
	input := openAIPilotFailure(ctx, key, selection.Account, selection, model, session, stream, failover, err)
	input.ErrorCode = code
	if ctx.Err() != nil || errors.Is(err, context.Canceled) || service.GetOpsCyberPolicy(c) != nil ||
		service.IsOpsRequestScopedError(c) || service.HasOpsClientBusinessLimited(c) ||
		(failover != nil && (!failover.ShouldReportAccountScheduleFailure() || failover.RequestScopedTransient ||
			failover.ConnectionResetBeforeOutput || failover.Scope == service.GatewayFailureScopeRequest)) {
		p.gateway.ReleaseSubPilotLease(ctx, input)
		storeSubPilotRetryDirective(c, service.SubPilotRetryDirective{})
		return
	}
	if input.StatusCode == 0 && errors.Is(err, context.DeadlineExceeded) {
		input.StatusCode = http.StatusGatewayTimeout
	}
	storeSubPilotRetryDirective(c, p.gateway.ReportSubPilotFailure(context.WithoutCancel(ctx), input))
}

// A dropped usage task must return its lease even when billing is configured
// to discard overflow. The callback is not copied into the worker context.
type pilotAbandonKey struct{}

func (o openAIPilotOutcome) usageContext(ctx context.Context, gateway pilotGateway, account *service.Account) context.Context {
	if o.leaseID == "" {
		return ctx
	}
	return context.WithValue(ctx, pilotAbandonKey{}, func() {
		gateway.ReleaseSubPilotLease(context.Background(), service.SubPilotFailureInput{
			Account: account, LeaseID: o.leaseID, RequestID: o.requestID,
		})
	})
}

func (p *openAIPilotAttempt) startHTTP(c *gin.Context, selection *service.AccountSelectionResult) bool {
	ctx := service.WithSubPilotAttemptTimeout(c.Request.Context(), selection)
	p.begin(ctx, selection)
	c.Request = c.Request.WithContext(ctx)
	if service.SubPilotRetryBudgetExhausted(ctx) || failoverClientGone(c) {
		releaseCompositePoolSelection(selection)
		return false
	}
	return true
}

type openAIPilotOutcome struct {
	leaseID   string
	requestID string
	directive service.SubPilotRetryDirective
}

// The two WS relay directions can run on different goroutines. Publish a
// complete, immutable per-turn snapshot rather than changing Gin's request
// context from a relay hook. The outer loop consumes the retry decision only
// after the relay has stopped.
type openAIPilotWSTurn struct {
	ctx       context.Context
	number    int
	model     string
	requestID string
	outcome   openAIPilotOutcome
}

type openAIPilotWS struct {
	openAIPilotAttempt
	current atomic.Pointer[openAIPilotWSTurn]
}

func (p *openAIPilotWS) startTurn(ctx context.Context, turn int, model string, selection *service.AccountSelectionResult) {
	p.begin(ctx, selection)
	snapshot := &openAIPilotWSTurn{ctx: ctx, number: turn, model: model}
	if selection != nil {
		snapshot.requestID = selection.SubPilotRequestID
	}
	p.current.Store(snapshot)
}

func (p *openAIPilotWS) turnContext() context.Context {
	return p.current.Load().ctx
}

func (p *openAIPilotWS) finishTurn(c *gin.Context, apiKey *service.APIKey, sessionKey string, result *service.OpenAIForwardResult, err error) openAIPilotOutcome {
	snapshot := *p.current.Load()
	if p.active.Load() != nil {
		snapshot.outcome = p.finish(snapshot.ctx, c, apiKey, snapshot.model, sessionKey, true, snapshot.number, result, err)
		if err != nil {
			snapshot.ctx = service.WithSubPilotRetryDirective(snapshot.ctx, snapshot.outcome.directive)
		}
		p.current.Store(&snapshot)
		return snapshot.outcome
	}
	return openAIPilotOutcome{}
}

func (p *openAIPilotAttempt) finishHTTP(c *gin.Context, apiKey *service.APIKey, model, sessionKey string, stream bool, result *service.OpenAIForwardResult, err error) openAIPilotOutcome {
	outcome := p.finish(c.Request.Context(), c, apiKey, model, sessionKey, stream, 0, result, err)
	if err != nil {
		storeSubPilotRetryDirective(c, outcome.directive)
	}
	return outcome
}

func (p *openAIPilotAttempt) finish(ctx context.Context, c *gin.Context, apiKey *service.APIKey, model, sessionKey string, stream bool, wsTurn int, result *service.OpenAIForwardResult, err error) openAIPilotOutcome {
	selection := p.active.Swap(nil)
	if selection == nil {
		return openAIPilotOutcome{}
	}
	var failover *service.UpstreamFailoverError
	errors.As(err, &failover)
	input := openAIPilotFailure(ctx, apiKey, selection.Account, selection, model, sessionKey, stream, failover, err)
	input.OpenAIWSMode = wsTurn > 0
	// Native request/credential policy decides which errors belong to the
	// caller, a provider-wide limit or the local gateway. Never penalize a
	// selected account for them. Include disconnected drains with partial usage.
	ignore := ctx.Err() != nil || errors.Is(err, context.Canceled) ||
		service.GetOpsCyberPolicy(c) != nil || service.IsOpsRequestScopedError(c) || service.HasOpsClientBusinessLimited(c) ||
		(result != nil && (result.ClientDisconnect || result.UpstreamTerminalEvent == "response.cancelled" ||
			result.UpstreamTerminalEvent == "response.canceled" || result.UpstreamTerminalEvent == "response.incomplete")) ||
		(failover != nil && (!failover.ShouldReportAccountScheduleFailure() || failover.RequestScopedTransient ||
			failover.ConnectionResetBeforeOutput || failover.Scope == service.GatewayFailureScopeRequest))
	if input.OpenAIWSMode && err != nil && failover == nil {
		var closeErr *service.OpenAIWSClientCloseError
		ignore = ignore || openAIWSIngressEndedByClient(err) || !shouldReportOpenAIWSProxyAccountFailure(err) ||
			(errors.As(err, &closeErr) && closeErr.StatusCode() == coderws.StatusPolicyViolation)
	}
	if failover == nil && !ignore {
		// A 2xx response or nil Go error can carry a failed terminal frame.
		if event, ok := service.GetOpsStreamError(c); ok && event.Turn == wsTurn && (event.AccountID == 0 || event.AccountID == selection.Account.ID) {
			ignore = event.RequestScoped
			input.StatusCode, input.ErrorCode, input.ErrorMessage = event.IntendedStatus, event.Code, event.Message
			if event.UpstreamStatus >= 400 {
				input.StatusCode = event.UpstreamStatus
			}
			if input.StatusCode < 400 {
				input.StatusCode = http.StatusBadGateway
			}
			if event.UpstreamMessage != "" {
				input.ErrorMessage = service.SanitizeUpstreamErrorMessage(event.UpstreamMessage)
			}
		} else if result != nil && (!result.SucceededForScheduling() || result.UpstreamTerminalEvent == "response.failed") {
			input.StatusCode, input.ErrorMessage = http.StatusBadGateway, result.UpstreamTerminalEvent
		} else if input.OpenAIWSMode && err == nil && result != nil && result.UpstreamTerminalEvent == "" && result.RequestID == "" &&
			result.Usage.InputTokens == 0 && result.Usage.OutputTokens == 0 && result.ImageCount == 0 {
			ignore = true // passthrough can close normally before the first turn
		} else if !input.OpenAIWSMode && c.Writer != nil && c.Writer.Status() >= 400 {
			input.StatusCode = c.Writer.Status()
			if input.StatusCode == http.StatusForbidden && c.GetInt(service.OpsUpstreamStatusCodeKey) == 0 {
				ignore = true // locally denied policy
			}
		} else if errors.Is(err, context.DeadlineExceeded) {
			input.StatusCode = http.StatusGatewayTimeout
		}
	}
	if ignore || (err == nil && result == nil && input.StatusCode == 0) {
		p.gateway.ReleaseSubPilotLease(ctx, input)
		return openAIPilotOutcome{}
	}
	if err == nil && input.StatusCode < 400 {
		return openAIPilotOutcome{leaseID: selection.SubPilotLeaseID, requestID: selection.SubPilotRequestID}
	}
	return openAIPilotOutcome{directive: p.gateway.ReportSubPilotFailure(context.WithoutCancel(ctx), input)}
}

// Never sleep past a dispatch deadline or start a replay after cancellation.
func waitOpenAIPilotRetry(ctx context.Context, delay time.Duration) bool {
	if ctx.Err() != nil || service.SubPilotRetryBudgetExhausted(ctx) || service.CapSubPilotRetryTimeout(ctx, delay) < delay {
		return false
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return ctx.Err() == nil && !service.SubPilotRetryBudgetExhausted(ctx)
	}
}

func subPilotLeaseID(selection *service.AccountSelectionResult) string {
	if selection == nil {
		return ""
	}
	return selection.SubPilotLeaseID
}
