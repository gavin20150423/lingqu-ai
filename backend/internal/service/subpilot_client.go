package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	pilotruntime "github.com/Wei-Shaw/sub2api/internal/pilot/runtime"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
)

const (
	subPilotSelectPath          = "/v1/dispatch/select"
	subPilotReleaseLeasePath    = "/v1/dispatch/release-lease"
	subPilotReportSuccessPath   = "/v1/dispatch/report-success"
	subPilotReportFailurePath   = "/v1/dispatch/report-failure"
	subPilotRuntimeConfigPath   = "/v1/dispatch/runtime-config"
	subPilotDefaultTimeout      = 80 * time.Millisecond
	subPilotReportTimeout       = 500 * time.Millisecond
	subPilotFailureReportMin    = 50 * time.Millisecond
	subPilotFailureReportMax    = 200 * time.Millisecond
	subPilotConfigCacheTTL      = 5 * time.Second
	subPilotReportQueueSize     = 16384
	subPilotReportWorkers       = 8
	subPilotMaxIdleConns        = 256
	subPilotMaxResponseBodySize = 64 << 10
)

var subPilotClientCache sync.Map
var subPilotSharedHTTPClient = newSubPilotSharedHTTPClient()
var subPilotReportQueue = make(chan subPilotReportJob, subPilotReportQueueSize)
var subPilotReportWorkersOnce sync.Once
var subPilotDroppedReports atomic.Uint64
var outstandingSubPilotReports atomic.Int64

// PendingSubPilotReports includes any in-flight lease release after failed delivery.
func PendingSubPilotReports() int64 { return outstandingSubPilotReports.Load() }

// Install only after a successful snapshot and configuration check. Existing
// lease reports retain their owning client. Never replay a request on a second
// scheduler when a timeout may have already acquired a lease.
type installedPilot struct {
	config       config.SubPilotConfig
	client       *subPilotClient
	clientAccess func(groupID, accountID, clientType string) bool
}

var embeddedPilot atomic.Pointer[installedPilot]

func InstallPilotDispatch(ctx context.Context, cfg config.SubPilotConfig, local http.RoundTripper, secret string, clientAccess ...func(groupID, accountID, clientType string) bool) (func(), error) {
	if !cfg.Enabled || cfg.BaseURL == "" || local == nil || secret == "" {
		return nil, errors.New("embedded dispatch requires an enabled gateway and authenticated runtime")
	}
	timeout := time.Duration(cfg.TimeoutMS) * time.Millisecond
	if timeout <= 0 {
		timeout = subPilotDefaultTimeout
	}
	client := &subPilotClient{embedded: true, baseURL: "http://pilot.internal", timeout: timeout, sharedSecret: secret, client: &http.Client{Transport: local}, state: &subPilotCircuitState{}}
	var current subPilotRuntimeConfig
	if client.getJSONWithTimeout(ctx, subPilotRuntimeConfigPath, &current, 5*time.Second) != nil {
		return nil, errors.New("embedded dispatch runtime unavailable")
	}
	client.state.runtime = current
	client.state.lastRefresh = time.Now()
	slot := &installedPilot{config: cfg, client: client}
	if len(clientAccess) != 0 {
		slot.clientAccess = clientAccess[0]
	}
	if !embeddedPilot.CompareAndSwap(nil, slot) {
		return nil, errors.New("embedded dispatch already registered")
	}
	return func() { embeddedPilot.CompareAndSwap(slot, nil) }, nil
}

// Some native paths deliberately bypass /select. Consult explicit client tags
// from the installed engine without a network call or a second lease.
func pilotAccountClientAllowed(ctx context.Context, cfg *config.Config, groupID *int64, account *Account) bool {
	slot := embeddedPilot.Load()
	if slot == nil || slot.clientAccess == nil || slot.config != subPilotConfigFrom(cfg) ||
		groupID == nil || account == nil || SubPilotDisabledFromContext(ctx) {
		return true
	}
	return slot.clientAccess(strconv.FormatInt(*groupID, 10), strconv.FormatInt(account.ID, 10), subPilotClientType(ctx))
}

type subPilotClient struct {
	embedded     bool
	baseURL      string
	timeout      time.Duration
	sharedSecret string
	client       *http.Client
	state        *subPilotCircuitState
}

type subPilotRuntimeConfig struct {
	DispatchEnabled            bool `json:"dispatchEnabled"`
	DispatchFailOpen           bool `json:"dispatchFailOpen"`
	DispatchSelectTimeoutMS    int  `json:"dispatchSelectTimeoutMs"`
	DispatchAutoBypassFailures int  `json:"dispatchAutoBypassFailures"`
	DispatchAutoRecover        bool `json:"dispatchAutoRecover"`
}

type subPilotCircuitState struct {
	mu          sync.RWMutex
	runtime     subPilotRuntimeConfig
	lastRefresh time.Time
	refreshing  bool
	failures    atomic.Int64
	bypassed    atomic.Bool
}

type subPilotReportJob struct {
	client  *subPilotClient
	path    string
	payload any
}

type SubPilotRetryDirective struct {
	Available         bool
	Action            string
	ErrorType         string
	Attempt           int
	RemainingAttempts int
	RemainingBudgetMS int64
	CooldownMS        int64
}

func (d SubPilotRetryDirective) ShouldStop() bool {
	if !d.Available {
		return false
	}
	if d.Action != "retry_next" {
		return true
	}
	return d.RemainingAttempts <= 0 || d.RemainingBudgetMS <= 0
}

func (d SubPilotRetryDirective) RequiresNextAccount() bool {
	return d.Available && !d.ShouldStop() && d.Action == "retry_next"
}

type subPilotSelectRequest struct {
	RequestID  string `json:"request_id"`
	APIKeyID   string `json:"api_key_id,omitempty"`
	Platform   string `json:"platform"`
	GroupID    string `json:"group_id,omitempty"`
	Model      string `json:"model"`
	SessionKey string `json:"session_key,omitempty"`
	// ClientType 告诉调度器本次请求来自哪类客户端，用于把"仅限 Claude Code 客户端"
	// 的上游账号与普通账号分流（`claude_code` / `normal`）。
	//
	// 取空值时表示调用方还不知道客户端类型。调度器必须把"字段缺失"当作
	// "不做客户端类型过滤"，而不是当作"非 Claude Code"——否则滚动升级期间
	// （旧网关 + 新调度器）会把 CC 请求误判成普通请求，把账号排除掉。
	ClientType         string   `json:"client_type,omitempty"`
	ForcedAccountID    string   `json:"forced_account_id,omitempty"`
	ForcedFallback     string   `json:"forced_fallback,omitempty"`
	ExcludedAccountIDs []string `json:"excluded_account_ids,omitempty"`
}

const (
	subPilotClientTypeClaudeCode = "claude_code"
	subPilotClientTypeNormal     = "normal"
)

type subPilotSelectResponse struct {
	ExcludedAccounts     map[string]string `json:"excluded_accounts"`
	SkippedByReason      map[string]int    `json:"skipped_by_reason"`
	RetryBudgetExhausted int               `json:"retry_budget_exhausted"`
	Decision             string            `json:"decision"`
	Reason               string            `json:"reason"`
	GroupID              string            `json:"group_id,omitempty"`
	Account              struct {
		ID string `json:"id"`
	} `json:"account"`
	Lease struct {
		ID string `json:"id"`
	} `json:"lease"`
	RetryPolicy struct {
		Exhausted         bool   `json:"exhausted"`
		AttemptTimeoutMS  int64  `json:"attempt_timeout_ms"`
		RemainingBudgetMS *int64 `json:"remaining_budget_ms"`
	} `json:"retry_policy"`
}

type subPilotSelectResult struct {
	ClientDeniedIDs map[int64]struct{}
	StopFallback    bool
	AccountID       int64
	LeaseID         string
	RequestID       string
	LastResort      bool
	AttemptTimeout  time.Duration
	RemainingBudget *time.Duration
	Decision        string
	Reason          string
}

type subPilotReleaseLeaseRequest struct {
	RequestID string `json:"request_id"`
	LeaseID   string `json:"lease_id"`
	AccountID string `json:"account_id"`
}

type subPilotReportSuccessRequest struct {
	RequestID       string  `json:"request_id"`
	LeaseID         string  `json:"lease_id"`
	APIKeyID        string  `json:"api_key_id,omitempty"`
	AccountID       string  `json:"account_id"`
	Platform        string  `json:"platform"`
	GroupID         string  `json:"group_id"`
	Model           string  `json:"model"`
	SessionKey      string  `json:"session_key,omitempty"`
	LatencyMS       int     `json:"latency_ms,omitempty"`
	FirstTokenMS    int     `json:"first_token_ms,omitempty"`
	RequestType     string  `json:"request_type,omitempty"`
	Stream          *bool   `json:"stream,omitempty"`
	OfficialUSDUsed float64 `json:"official_usd_used,omitempty"`
	StickyTTLMS     int64   `json:"sticky_ttl_ms,omitempty"`
}

type subPilotReportFailureRequest struct {
	RequestID    string `json:"request_id"`
	LeaseID      string `json:"lease_id"`
	APIKeyID     string `json:"api_key_id,omitempty"`
	AccountID    string `json:"account_id"`
	Platform     string `json:"platform"`
	GroupID      string `json:"group_id"`
	Model        string `json:"model"`
	SessionKey   string `json:"session_key,omitempty"`
	StatusCode   int    `json:"status_code,omitempty"`
	ErrorCode    string `json:"error_code,omitempty"`
	ErrorMessage string `json:"error_message,omitempty"`
	RequestType  string `json:"request_type,omitempty"`
	Stream       *bool  `json:"stream,omitempty"`
}

func newSubPilotClient(cfg config.SubPilotConfig) *subPilotClient {
	if !cfg.Enabled || strings.TrimSpace(cfg.BaseURL) == "" {
		return nil
	}
	if slot := embeddedPilot.Load(); slot != nil && slot.config == cfg {
		return slot.client
	}
	timeout := time.Duration(cfg.TimeoutMS) * time.Millisecond
	if timeout <= 0 {
		timeout = subPilotDefaultTimeout
	}
	baseURL := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	sharedSecret := strings.TrimSpace(cfg.SharedSecret)
	key := strings.Join([]string{
		baseURL,
		timeout.String(),
		strconv.FormatBool(cfg.FailOpen),
		sharedSecret,
	}, "\x00")
	if cached, ok := subPilotClientCache.Load(key); ok {
		if client, ok := cached.(*subPilotClient); ok {
			return client
		}
	}
	client := &subPilotClient{
		baseURL:      baseURL,
		timeout:      timeout,
		sharedSecret: sharedSecret,
		client:       subPilotSharedHTTPClient,
		state: &subPilotCircuitState{runtime: subPilotRuntimeConfig{
			DispatchEnabled:            true,
			DispatchFailOpen:           cfg.FailOpen,
			DispatchSelectTimeoutMS:    int(timeout / time.Millisecond),
			DispatchAutoBypassFailures: 3,
			DispatchAutoRecover:        true,
		}},
	}
	actual, _ := subPilotClientCache.LoadOrStore(key, client)
	if cached, ok := actual.(*subPilotClient); ok {
		return cached
	}
	return client
}

func newSubPilotSharedHTTPClient() *http.Client {
	transport := http.DefaultTransport
	if defaultTransport, ok := http.DefaultTransport.(*http.Transport); ok {
		clonedTransport := defaultTransport.Clone()
		clonedTransport.MaxIdleConns = subPilotMaxIdleConns
		clonedTransport.MaxIdleConnsPerHost = subPilotMaxIdleConns
		transport = clonedTransport
	}
	return &http.Client{Transport: transport}
}

func subPilotConfigFrom(cfg *config.Config) config.SubPilotConfig {
	if cfg == nil {
		return config.SubPilotConfig{}
	}
	return cfg.Gateway.SubPilot
}

func (c *subPilotClient) recommendAccount(ctx context.Context, req subPilotSelectRequest) (*subPilotSelectResult, error) {
	recommendation, _, err := c.recommendAccountWithOwnership(ctx, req)
	return recommendation, err
}

func (c *subPilotClient) recommendAccountWithOwnership(ctx context.Context, req subPilotSelectRequest) (*subPilotSelectResult, bool, error) {
	if c == nil {
		return nil, false, nil
	}
	runtime := c.runtimeConfig(ctx)
	if !runtime.DispatchEnabled {
		return nil, false, nil
	}
	if c.isBypassed() {
		if runtime.DispatchFailOpen {
			return nil, false, nil
		}
		return nil, true, errors.New("subpilot dispatch is temporarily bypassed after repeated failures")
	}
	var resp subPilotSelectResponse
	timeout := time.Duration(runtime.DispatchSelectTimeoutMS) * time.Millisecond
	if timeout <= 0 {
		timeout = c.timeout
	}
	if err := c.postJSONWithTimeout(ctx, subPilotSelectPath, req, &resp, timeout); err != nil {
		c.recordFailure(runtime)
		handledErr := c.handleRuntimeError("subpilot select failed", err, runtime.DispatchFailOpen)
		return nil, handledErr != nil, handledErr
	}
	c.recordSuccess()
	denied := make(map[int64]struct{})
	for id, reason := range resp.ExcludedAccounts {
		if reason == "client_type_mismatch" {
			if accountID, err := strconv.ParseInt(id, 10, 64); err == nil && accountID > 0 {
				denied[accountID] = struct{}{}
			}
		}
	}
	// Older dispatchers return aggregate counts only. In that case there is
	// no safe way for native fallback to identify the incompatible accounts.
	stopFallback := resp.RetryPolicy.Exhausted || resp.RetryBudgetExhausted > 0 ||
		resp.SkippedByReason["retry_budget_exhausted"] > 0 ||
		(resp.SkippedByReason["client_type_mismatch"] > 0 && len(denied) == 0)
	if resp.Decision != "selected" {
		return &subPilotSelectResult{
			ClientDeniedIDs: denied,
			StopFallback:    stopFallback,
			RequestID:       req.RequestID,
			Decision:        strings.TrimSpace(resp.Decision),
			Reason:          strings.TrimSpace(resp.Reason),
		}, true, nil
	}
	accountID, err := strconv.ParseInt(strings.TrimSpace(resp.Account.ID), 10, 64)
	if err != nil || accountID <= 0 || strings.TrimSpace(resp.Lease.ID) == "" {
		if err == nil {
			err = errors.New("missing account or lease")
		}
		c.recordFailure(runtime)
		handledErr := c.handleRuntimeError("subpilot select returned invalid account", err, runtime.DispatchFailOpen)
		return nil, handledErr != nil, handledErr
	}
	return &subPilotSelectResult{
		ClientDeniedIDs: denied,
		StopFallback:    stopFallback,
		AccountID:       accountID,
		LeaseID:         strings.TrimSpace(resp.Lease.ID),
		RequestID:       req.RequestID,
		LastResort:      subPilotReasonIsLastResort(resp.Reason),
		AttemptTimeout:  boundedSubPilotAttemptTimeout(resp.RetryPolicy.AttemptTimeoutMS),
		RemainingBudget: boundedSubPilotRemainingBudget(resp.RetryPolicy.RemainingBudgetMS),
		Decision:        strings.TrimSpace(resp.Decision),
		Reason:          strings.TrimSpace(resp.Reason),
	}, true, nil
}

func subPilotReasonIsLastResort(reason string) bool {
	switch strings.ToLower(strings.TrimSpace(reason)) {
	case "last_resort", "fallback_degraded", "fallback_unhealthy":
		return true
	default:
		return false
	}
}

func boundedSubPilotAttemptTimeout(value int64) time.Duration {
	if value <= 0 {
		return 0
	}
	if value > int64((5*time.Minute)/time.Millisecond) {
		value = int64((5 * time.Minute) / time.Millisecond)
	}
	return time.Duration(value) * time.Millisecond
}

func boundedSubPilotRemainingBudget(value *int64) *time.Duration {
	if value == nil {
		return nil
	}
	bounded := *value
	if bounded < 0 {
		bounded = 0
	}
	if bounded > int64((5*time.Minute)/time.Millisecond) {
		bounded = int64((5 * time.Minute) / time.Millisecond)
	}
	duration := time.Duration(bounded) * time.Millisecond
	return &duration
}

func (c *subPilotClient) takeoverActive(ctx context.Context) bool {
	if c == nil {
		return false
	}
	runtime := c.runtimeConfig(ctx)
	if !runtime.DispatchEnabled {
		return false
	}
	return !c.isBypassed() || !runtime.DispatchFailOpen
}

// Usage callbacks may obtain a fresh client after the embedded scheduler has
// detached. Never send a local lease to the external scheduler. A retained
// embedded client can still finish its own in-flight request.
func (c *subPilotClient) acceptsLease(leaseID string) bool {
	return c != nil && (c.embedded || !pilotruntime.IsEmbeddedLease(leaseID))
}

func (c *subPilotClient) reportSuccess(ctx context.Context, req subPilotReportSuccessRequest) {
	if !c.acceptsLease(req.LeaseID) {
		return
	}
	c.enqueueReport(subPilotReportSuccessPath, req)
}

func (c *subPilotClient) reportFailure(ctx context.Context, req subPilotReportFailureRequest) SubPilotRetryDirective {
	if !c.acceptsLease(req.LeaseID) {
		return SubPilotRetryDirective{}
	}
	headers, err := c.postJSONWithTimeoutHeaders(ctx, subPilotReportFailurePath, req, nil, c.failureReportTimeout())
	if err != nil {
		slog.Debug("subpilot synchronous failure report failed", "error", err)
		c.releaseUnreportedLease(req)
		return SubPilotRetryDirective{}
	}
	return parseSubPilotRetryDirective(headers)
}

func (c *subPilotClient) releaseLease(ctx context.Context, req subPilotReleaseLeaseRequest) {
	if !c.acceptsLease(req.LeaseID) {
		return
	}
	c.enqueueReport(subPilotReleaseLeasePath, req)
}

func (c *subPilotClient) enqueueReport(path string, payload any) {
	subPilotReportWorkersOnce.Do(startSubPilotReportWorkers)
	c.enqueueReportTo(subPilotReportQueue, path, payload)
}

func (c *subPilotClient) enqueueReportTo(queue chan<- subPilotReportJob, path string, payload any) {
	outstandingSubPilotReports.Add(1)
	select {
	case queue <- subPilotReportJob{client: c, path: path, payload: payload}:
	default:
		dropped := subPilotDroppedReports.Add(1)
		if dropped == 1 || dropped%1000 == 0 {
			slog.Warn("subpilot report queue full", "dropped", dropped)
		}
		c.releaseUnreportedLease(payload)
		outstandingSubPilotReports.Add(-1)
	}
}

// On a lost acknowledgement, release only the exact lease on its owning
// in-process runtime. The release endpoint is idempotent and does not record
// outcomes. Never replay /select, requeue into a full queue or call a sidecar.
func (c *subPilotClient) releaseUnreportedLease(payload any) {
	if c == nil || !c.embedded {
		return
	}
	var release subPilotReleaseLeaseRequest
	switch req := payload.(type) {
	case subPilotReportFailureRequest:
		release = subPilotReleaseLeaseRequest{RequestID: req.RequestID, AccountID: req.AccountID, LeaseID: req.LeaseID}
	case subPilotReportSuccessRequest:
		release = subPilotReleaseLeaseRequest{RequestID: req.RequestID, AccountID: req.AccountID, LeaseID: req.LeaseID}
	case subPilotReleaseLeaseRequest:
		release = req
	default:
		return
	}
	if !pilotruntime.IsEmbeddedLease(release.LeaseID) {
		return
	}
	if err := c.postJSONWithTimeout(context.Background(), subPilotReleaseLeasePath, release, nil, c.failureReportTimeout()); err != nil {
		slog.Warn("subpilot local lease release failed after lost report", "error", err)
	}
}

func startSubPilotReportWorkers() {
	for index := 0; index < subPilotReportWorkers; index++ {
		go func() {
			for job := range subPilotReportQueue {
				timeout := job.client.reportTimeout()
				ctx, cancel := context.WithTimeout(context.Background(), timeout)
				err := job.client.postJSONWithTimeout(ctx, job.path, job.payload, nil, timeout)
				cancel()
				if err != nil {
					slog.Debug("subpilot async report failed", "path", job.path, "error", err)
					job.client.releaseUnreportedLease(job.payload)
				}
				outstandingSubPilotReports.Add(-1)
			}
		}()
	}
}

func (c *subPilotClient) runtimeConfig(_ context.Context) subPilotRuntimeConfig {
	if c == nil || c.state == nil {
		return subPilotRuntimeConfig{DispatchEnabled: true, DispatchFailOpen: true, DispatchSelectTimeoutMS: int(subPilotDefaultTimeout / time.Millisecond)}
	}
	c.state.mu.RLock()
	cached := c.state.runtime
	stale := c.state.lastRefresh.IsZero() || time.Since(c.state.lastRefresh) >= subPilotConfigCacheTTL
	refreshing := c.state.refreshing
	c.state.mu.RUnlock()
	if c.sharedSecret == "" || !stale || refreshing {
		return cached
	}

	c.state.mu.Lock()
	if c.state.refreshing || (!c.state.lastRefresh.IsZero() && time.Since(c.state.lastRefresh) < subPilotConfigCacheTTL) {
		cached = c.state.runtime
		c.state.mu.Unlock()
		return cached
	}
	c.state.refreshing = true
	c.state.mu.Unlock()
	go c.refreshRuntimeConfig()
	return cached
}

func (c *subPilotClient) refreshRuntimeConfig() {
	var next subPilotRuntimeConfig
	err := c.getJSONWithTimeout(context.Background(), subPilotRuntimeConfigPath, &next, c.timeout)
	c.state.mu.Lock()
	c.state.refreshing = false
	c.state.lastRefresh = time.Now()
	if err != nil {
		c.state.mu.Unlock()
		return
	}
	if next.DispatchSelectTimeoutMS <= 0 {
		next.DispatchSelectTimeoutMS = int(subPilotDefaultTimeout / time.Millisecond)
	}
	if next.DispatchAutoBypassFailures <= 0 {
		next.DispatchAutoBypassFailures = 3
	}
	c.state.runtime = next
	if c.state.bypassed.Load() && next.DispatchAutoRecover {
		c.state.bypassed.Store(false)
		c.state.failures.Store(0)
	}
	c.state.mu.Unlock()
}

func (c *subPilotClient) isBypassed() bool {
	return c != nil && c.state != nil && c.state.bypassed.Load()
}

func (c *subPilotClient) recordFailure(runtime subPilotRuntimeConfig) {
	if c == nil || c.state == nil {
		return
	}
	threshold := runtime.DispatchAutoBypassFailures
	if threshold <= 0 {
		threshold = 3
	}
	if c.state.failures.Add(1) >= int64(threshold) {
		c.state.bypassed.Store(true)
	}
}

func (c *subPilotClient) recordSuccess() {
	if c == nil || c.state == nil {
		return
	}
	c.state.failures.Store(0)
	c.state.bypassed.Store(false)
}

func (c *subPilotClient) postJSONWithTimeout(ctx context.Context, path string, in any, out any, timeout time.Duration) error {
	_, err := c.postJSONWithTimeoutHeaders(ctx, path, in, out, timeout)
	return err
}

func (c *subPilotClient) postJSONWithTimeoutHeaders(ctx context.Context, path string, in any, out any, timeout time.Duration) (http.Header, error) {
	if c == nil {
		return nil, nil
	}
	body, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	reqCtx, cancel := context.WithTimeout(contextOrBackground(ctx), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, c.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	c.setSharedSecret(req)
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() {
		if closeErr := resp.Body.Close(); closeErr != nil {
			slog.Debug("subpilot response close failed", "error", closeErr)
		}
	}()
	raw, err := readSubPilotResponse(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp.Header.Clone(), fmt.Errorf("subpilot status %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	if out == nil || resp.StatusCode == http.StatusNoContent || len(raw) == 0 {
		return resp.Header.Clone(), nil
	}
	return resp.Header.Clone(), json.Unmarshal(raw, out)
}

func (c *subPilotClient) getJSONWithTimeout(ctx context.Context, path string, out any, timeout time.Duration) error {
	reqCtx, cancel := context.WithTimeout(contextOrBackground(ctx), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	c.setSharedSecret(req)
	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := readSubPilotResponse(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("subpilot status %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return json.Unmarshal(raw, out)
}

func readSubPilotResponse(body io.Reader) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(body, subPilotMaxResponseBodySize+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > subPilotMaxResponseBodySize {
		return nil, fmt.Errorf("subpilot response exceeds %d bytes", subPilotMaxResponseBodySize)
	}
	return raw, nil
}

func contextOrBackground(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

func (c *subPilotClient) reportTimeout() time.Duration {
	if c != nil && c.timeout > subPilotReportTimeout {
		return c.timeout
	}
	return subPilotReportTimeout
}

func (c *subPilotClient) failureReportTimeout() time.Duration {
	timeout := c.timeout
	if timeout < subPilotFailureReportMin {
		return subPilotFailureReportMin
	}
	if timeout > subPilotFailureReportMax {
		return subPilotFailureReportMax
	}
	return timeout
}

func parseSubPilotRetryDirective(headers http.Header) SubPilotRetryDirective {
	action := strings.TrimSpace(headers.Get("X-SubPilot-Retry-Action"))
	if action == "" {
		return SubPilotRetryDirective{}
	}
	return SubPilotRetryDirective{
		Available:         true,
		Action:            action,
		ErrorType:         strings.TrimSpace(headers.Get("X-SubPilot-Error-Type")),
		Attempt:           nonNegativeHeaderInt(headers, "X-SubPilot-Attempt"),
		RemainingAttempts: nonNegativeHeaderInt(headers, "X-SubPilot-Remaining-Attempts"),
		RemainingBudgetMS: nonNegativeHeaderInt64(headers, "X-SubPilot-Remaining-Budget-Ms"),
		CooldownMS:        nonNegativeHeaderInt64(headers, "X-SubPilot-Cooldown-Ms"),
	}
}

func nonNegativeHeaderInt(headers http.Header, name string) int {
	value, err := strconv.Atoi(strings.TrimSpace(headers.Get(name)))
	if err != nil || value < 0 {
		return 0
	}
	return value
}

func nonNegativeHeaderInt64(headers http.Header, name string) int64 {
	value, err := strconv.ParseInt(strings.TrimSpace(headers.Get(name)), 10, 64)
	if err != nil || value < 0 {
		return 0
	}
	return value
}

func (c *subPilotClient) setSharedSecret(req *http.Request) {
	if c != nil && req != nil && c.sharedSecret != "" {
		req.Header.Set("X-SubPilot-Secret", c.sharedSecret)
	}
}

func (c *subPilotClient) handleRuntimeError(message string, err error, failOpen bool) error {
	if c == nil || failOpen {
		if err != nil {
			slog.Warn(message, "error", err)
		} else {
			slog.Warn(message)
		}
		return nil
	}
	if err == nil {
		return errors.New(message)
	}
	return fmt.Errorf("%s: %w", message, err)
}

type subPilotDispatchIDKey struct{}

// WithSubPilotDispatchID keeps failover on the same per-turn dispatch budget
// without changing the logging or billing identity of a WebSocket connection.
func WithSubPilotDispatchID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, subPilotDispatchIDKey{}, id)
}

func subPilotRequestID(ctx context.Context) string {
	if id := subPilotContextRequestID(ctx); id != "" {
		return id
	}
	return generateRequestID()
}

func subPilotContextRequestID(ctx context.Context) string {
	if ctx != nil {
		if id, _ := ctx.Value(subPilotDispatchIDKey{}).(string); id != "" {
			return id
		}
		if v, _ := ctx.Value(ctxkey.ClientRequestID).(string); strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
		if v, _ := ctx.Value(ctxkey.RequestID).(string); strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func subPilotRequestType(stream bool, openAIWSMode bool) string {
	if openAIWSMode {
		return "ws_v2"
	}
	if stream {
		return "stream"
	}
	return "sync"
}
