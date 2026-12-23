package httpapi

import (
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pilot/core"
)

const (
	defaultDispatchMaxAttempts      = 3
	maxDispatchMaxAttempts          = 10
	defaultDispatchRetryBudget      = 12 * time.Second
	defaultImageDispatchRetryBudget = 2 * time.Minute
	maxDispatchRetryBudget          = 5 * time.Minute
	dispatchAttemptRetention        = 5 * time.Minute
	// request_id 来自调用方；即使 /select 与 report 只应在内网使用，也不能让
	// 任意伪造 request_id 把进程内重试账本无限撑大。上限按正常高并发部署留出
	// 余量，超过后淘汰最久未更新的状态，单个异常调用方最多占用这块固定空间。
	maxDispatchAttemptEntries = 10_000
	maxActiveSelections       = 4_096
)

type dispatchRetryPolicy struct {
	Attempt           int   `json:"attempt"`
	MaxAttempts       int   `json:"max_attempts"`
	RemainingAttempts int   `json:"remaining_attempts"`
	RetryBudgetMS     int64 `json:"retry_budget_ms"`
	RemainingBudgetMS int64 `json:"remaining_budget_ms"`
	AttemptTimeoutMS  int64 `json:"attempt_timeout_ms,omitempty"`
	Exhausted         bool  `json:"exhausted"`
}

type dispatchAttemptGuard struct {
	mu               sync.Mutex
	entries          map[string]*dispatchAttemptState
	activeSelections map[string]struct{}
}

type dispatchAttemptState struct {
	startedAt time.Time
	deadline  time.Time
	updatedAt time.Time
	// attempts 只统计**真正派发出去**的尝试：拿到 lease 并准备返回 selected
	// 的那一次。reserve 本身不计数，见 reserve 的注释。
	attempts        int
	maxAttempts     int
	retryBudget     time.Duration
	selectedAccount map[string]struct{}
	// failureReported makes report-failure idempotent for a request/account
	// pair.  Gateways may retry the report after a lost response; counting that
	// same outcome again would artificially raise the health overlay streak and
	// quarantine an otherwise merely flaky account.
	failureReported map[string]struct{}
}

type dispatchAttemptReservation struct {
	Policy             dispatchRetryPolicy
	ExcludedAccountIDs []string
}

func newDispatchAttemptGuard() *dispatchAttemptGuard {
	return &dispatchAttemptGuard{entries: make(map[string]*dispatchAttemptState), activeSelections: make(map[string]struct{})}
}

// beginSelection prevents two concurrent /select calls for the same request_id
// from both acquiring a lease before either one commits the selected account.
// Retries after the first response are still allowed because the guard is held
// only for the duration of one selection transaction.
func (g *dispatchAttemptGuard) beginSelection(requestID string) bool {
	if g == nil || strings.TrimSpace(requestID) == "" {
		return true
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.activeSelections == nil {
		g.activeSelections = make(map[string]struct{})
	}
	if _, exists := g.activeSelections[requestID]; exists {
		return false
	}
	if len(g.activeSelections) >= maxActiveSelections {
		return false
	}
	g.activeSelections[requestID] = struct{}{}
	return true
}

func (g *dispatchAttemptGuard) endSelection(requestID string) {
	if g == nil || strings.TrimSpace(requestID) == "" {
		return
	}
	g.mu.Lock()
	delete(g.activeSelections, requestID)
	g.mu.Unlock()
}

// reserve 只做两件事：判断这个 request_id 还允不允许再开始一次尝试，以及返回
// "本请求已经派给过哪些账号"（供换号排除）。
//
// 它**不**递增尝试计数。只有真正把账号派出去（拿到 lease 并返回 selected）才
// 算一次尝试，由 commitSelection 落账。原因：调用方在容量抖动时会连续拿到多个
// no_channel，而那几次根本没派出任何账号；如果也计数，忙时段的短抖动会在几百
// 毫秒内把 max_attempts 烧完，之后即使容量空出来也会被 retry_budget_exhausted
// 硬拒，把可自愈的排队放大成失败。
//
// no_channel 的兜底是 retry budget 的 deadline（默认 12 秒、图像 2 分钟、上限
// 5 分钟），它保证调用方不会在无解状态下无限重试。
func (g *dispatchAttemptGuard) reserve(req selectRequest, now time.Time) dispatchAttemptReservation {
	if g == nil {
		return dispatchAttemptReservation{}
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.pruneLocked(now)
	state := g.entries[req.RequestID]
	if state == nil {
		maxAttempts := req.MaxAttempts
		if maxAttempts <= 0 {
			maxAttempts = defaultDispatchMaxAttempts
		}
		if maxAttempts > maxDispatchMaxAttempts {
			maxAttempts = maxDispatchMaxAttempts
		}
		budget := time.Duration(req.RetryBudgetMS) * time.Millisecond
		if budget <= 0 {
			budget = defaultDispatchRetryBudget
			if isImageDispatchModel(req.Model) {
				budget = defaultImageDispatchRetryBudget
			}
		}
		if budget > maxDispatchRetryBudget {
			budget = maxDispatchRetryBudget
		}
		state = &dispatchAttemptState{
			startedAt:       now,
			deadline:        now.Add(budget),
			updatedAt:       now,
			maxAttempts:     maxAttempts,
			retryBudget:     budget,
			selectedAccount: make(map[string]struct{}),
			failureReported: make(map[string]struct{}),
		}
		g.entries[req.RequestID] = state
		g.enforceLimitLocked()
	}
	excluded := make([]string, 0, len(state.selectedAccount))
	for accountID := range state.selectedAccount {
		excluded = append(excluded, accountID)
	}
	if state.attempts >= state.maxAttempts || !state.deadline.After(now) {
		return dispatchAttemptReservation{Policy: state.policy(now), ExcludedAccountIDs: excluded}
	}
	state.updatedAt = now
	// 展示口径按"本次即将派发的那次尝试"计算，让调用方看到的 attempt 编号与
	// 以往一致；但账要到 commitSelection 才落下。
	policy := state.upcomingPolicy(now)
	// This reservation itself is allowed. Exhausted describes whether another
	// selection may be started, so the current attempt must remain selectable
	// even when it consumes the final retry slot.
	policy.Exhausted = false
	return dispatchAttemptReservation{Policy: policy, ExcludedAccountIDs: excluded}
}

// markFailureReported records the first failure outcome for a request/account
// pair and returns false for duplicate reports. It deliberately does not alter
// attempt counters; failurePolicy owns retry accounting and already de-duplicates
// selected accounts.
func (g *dispatchAttemptGuard) markFailureReported(requestID, accountID string, now time.Time) bool {
	if g == nil || strings.TrimSpace(requestID) == "" || strings.TrimSpace(accountID) == "" {
		return true
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.pruneLocked(now)
	state := g.entries[requestID]
	if state == nil {
		state = &dispatchAttemptState{
			startedAt:       now,
			deadline:        now.Add(defaultDispatchRetryBudget),
			updatedAt:       now,
			maxAttempts:     defaultDispatchMaxAttempts,
			retryBudget:     defaultDispatchRetryBudget,
			selectedAccount: make(map[string]struct{}),
			failureReported: make(map[string]struct{}),
		}
		g.entries[requestID] = state
		g.enforceLimitLocked()
	}
	if state.failureReported == nil {
		state.failureReported = make(map[string]struct{})
	}
	key := accountID
	if _, exists := state.failureReported[key]; exists {
		return false
	}
	state.failureReported[key] = struct{}{}
	state.updatedAt = now
	return true
}

// commitSelection 在真正把账号派出去之后落账：这次尝试才算数，并且这个账号在
// 本请求的后续尝试里被排除。调用方（Sub2API）每次重试都复用同一个 request_id，
// SubPilot 是唯一记着"刚才试过谁"的一方，所以这一步同时是换号防护的关键。
func (g *dispatchAttemptGuard) commitSelection(requestID, accountID string, now time.Time) {
	if g == nil || strings.TrimSpace(requestID) == "" || strings.TrimSpace(accountID) == "" {
		return
	}
	g.mu.Lock()
	if state := g.entries[requestID]; state != nil {
		state.attempts++
		state.selectedAccount[accountID] = struct{}{}
		state.updatedAt = now
	}
	g.mu.Unlock()
}

func (g *dispatchAttemptGuard) failurePolicy(req reportFailureRequest, now time.Time) dispatchRetryPolicy {
	if g == nil {
		return dispatchRetryPolicy{}
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.pruneLocked(now)
	state := g.entries[req.RequestID]
	if state == nil {
		budget := defaultDispatchRetryBudget
		if isImageDispatchModel(req.Model) {
			budget = defaultImageDispatchRetryBudget
		}
		state = &dispatchAttemptState{
			startedAt:       now,
			deadline:        now.Add(budget),
			updatedAt:       now,
			attempts:        1,
			maxAttempts:     defaultDispatchMaxAttempts,
			retryBudget:     budget,
			selectedAccount: make(map[string]struct{}),
			failureReported: make(map[string]struct{}),
		}
		g.entries[req.RequestID] = state
		g.enforceLimitLocked()
	} else if _, seen := state.selectedAccount[req.AccountID]; !seen {
		// 走到这里说明这次失败对应一次我们没记过账的派发（调用方没走 /select，
		// 或者换了账号却没经过我们）。补记一次，避免绕过尝试预算。
		// 已经记过的账号不重复计数，否则同一租约的重复上报会把次数算成多次。
		state.attempts++
	}
	state.selectedAccount[req.AccountID] = struct{}{}
	if state.failureReported == nil {
		state.failureReported = make(map[string]struct{})
	}
	state.updatedAt = now
	return state.policy(now)
}

func (g *dispatchAttemptGuard) complete(requestID string) {
	if g == nil || strings.TrimSpace(requestID) == "" {
		return
	}
	g.mu.Lock()
	delete(g.entries, requestID)
	g.mu.Unlock()
}

func (g *dispatchAttemptGuard) pruneLocked(now time.Time) {
	for requestID, state := range g.entries {
		if now.Sub(state.updatedAt) > dispatchAttemptRetention || now.After(state.deadline.Add(dispatchAttemptRetention)) {
			delete(g.entries, requestID)
		}
	}
	g.enforceLimitLocked()
}

func (g *dispatchAttemptGuard) enforceLimitLocked() {
	for len(g.entries) > maxDispatchAttemptEntries {
		oldestID := ""
		var oldest time.Time
		for requestID, state := range g.entries {
			if oldestID == "" || state.updatedAt.Before(oldest) {
				oldestID = requestID
				oldest = state.updatedAt
			}
		}
		if oldestID == "" {
			return
		}
		delete(g.entries, oldestID)
	}
}

func (s *dispatchAttemptState) policy(now time.Time) dispatchRetryPolicy {
	return s.policyForAttempt(now, s.attempts)
}

// upcomingPolicy 把"下一次即将派发的尝试"算进展示口径，用于 reserve 通过时
// 返回给调用方的策略。真正落账仍然要等 commitSelection。
func (s *dispatchAttemptState) upcomingPolicy(now time.Time) dispatchRetryPolicy {
	attempt := s.attempts + 1
	if attempt > s.maxAttempts {
		attempt = s.maxAttempts
	}
	return s.policyForAttempt(now, attempt)
}

func (s *dispatchAttemptState) policyForAttempt(now time.Time, attempt int) dispatchRetryPolicy {
	remainingAttempts := s.maxAttempts - attempt
	if remainingAttempts < 0 {
		remainingAttempts = 0
	}
	remainingBudget := s.deadline.Sub(now)
	if remainingBudget < 0 {
		remainingBudget = 0
	}
	exhausted := remainingAttempts == 0 || remainingBudget == 0
	return dispatchRetryPolicy{
		Attempt:           attempt,
		MaxAttempts:       s.maxAttempts,
		RemainingAttempts: remainingAttempts,
		RetryBudgetMS:     s.retryBudget.Milliseconds(),
		RemainingBudgetMS: remainingBudget.Milliseconds(),
		Exhausted:         exhausted,
	}
}

// isImageDispatchModel 与探测侧共用同一个按词元切分的判定，避免出现
// "调度按图像给 2 分钟预算、探测却按对话文本打请求" 这种两侧口径不一致。
func isImageDispatchModel(model string) bool {
	return core.IsImageGenerationModel(model)
}
