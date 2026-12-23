package httpapi

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/pilot/core"
	"github.com/Wei-Shaw/sub2api/internal/pilot/runtime"
)

// leaseTTLReportSlackMS 是租约超出单次尝试信封的那段尾巴。调用方在尝试超时后
// 还要把成功/失败上报回来，这期间账号仍然真实占用着一个并发位，所以租约必须
// 比它拿到的 attempt timeout 再长一点才谈得上"租约覆盖这次尝试"。
const leaseTTLReportSlackMS int64 = 10_000

type selectRequest struct {
	RequestID  string `json:"request_id"`
	APIKeyID   string `json:"api_key_id,omitempty"`
	Platform   string `json:"platform"`
	GroupID    string `json:"group_id,omitempty"`
	Model      string `json:"model"`
	SessionKey string `json:"session_key,omitempty"`
	// ClientType 由调用方声明本次请求来自哪类客户端（当前只用于区分
	// "Claude Code 客户端"与其它）。省略 / 空串表示调用方未提供该信息，
	// 调度器不做客户端类型过滤，行为与引入该字段之前一致。
	ClientType          string   `json:"client_type,omitempty"`
	MaxAcceptableTTFTMS int      `json:"max_acceptable_ttft_ms,omitempty"`
	ForcedAccountID     string   `json:"forced_account_id,omitempty"`
	ForcedFallback      string   `json:"forced_fallback,omitempty"`
	LeaseTTLMS          int64    `json:"lease_ttl_ms,omitempty"`
	StickyTTLMS         int64    `json:"sticky_ttl_ms,omitempty"`
	ExcludedAccountIDs  []string `json:"excluded_account_ids,omitempty"`
	MaxAttempts         int      `json:"max_attempts,omitempty"`
	RetryBudgetMS       int64    `json:"retry_budget_ms,omitempty"`
}

type selectResponse struct {
	Decision        core.Decision         `json:"decision"`
	Reason          core.Reason           `json:"reason"`
	GroupID         string                `json:"group_id,omitempty"`
	Account         accountResponse       `json:"account,omitempty"`
	Lease           leaseResponse         `json:"lease,omitempty"`
	Scores          []core.ScoreBreakdown `json:"scores,omitempty"`
	SkippedByReason map[string]int        `json:"skipped_by_reason"`
	// ExcludedAccounts 是逐账号的"为什么没参与评分"，比上面只有计数的
	// skipped_by_reason 更便于定位问题（例如最便宜的账号正被调用方排除）。
	ExcludedAccounts map[string]string `json:"excluded_accounts,omitempty"`
	// ConcurrencyFull / RetryBudgetExhausted 是 skipped_by_reason 里最常被用来
	// 解释"为什么不切号/为什么没得选"的两个原因，提升成一级字段后看板和上游
	// 不必再解析 map。
	ConcurrencyFull      int                 `json:"concurrency_full"`
	RetryBudgetExhausted int                 `json:"retry_budget_exhausted"`
	RetryPolicy          dispatchRetryPolicy `json:"retry_policy"`
	// RetryAfterMS 只在 decision=no_channel 时给出：告诉调用方"隔多久再试一次
	// /select 才有意义"。0（字段省略）表示重试也没用（重试预算耗尽、调度关闭）。
	RetryAfterMS int64 `json:"retry_after_ms,omitempty"`
}

func newSelectResponse(result core.SelectResult, groupID string, skipped map[string]int, policy dispatchRetryPolicy) selectResponse {
	if skipped == nil {
		skipped = map[string]int{}
	}
	response := selectResponse{
		Decision:             result.Decision,
		Reason:               result.Reason,
		GroupID:              groupID,
		Scores:               result.Details.Scores,
		SkippedByReason:      skipped,
		ExcludedAccounts:     result.Details.ExcludedAccounts,
		ConcurrencyFull:      skipped["concurrency_full"],
		RetryBudgetExhausted: skipped["retry_budget_exhausted"],
		RetryPolicy:          policy,
	}
	if result.Decision != core.DecisionSelected {
		response.RetryAfterMS = suggestedRetryAfterMS(skipped)
	}
	return response
}

// suggestedRetryAfterMS 把 no_channel 的原因翻译成一个**有界**的建议退避。
// 调用方在没有可调度账号时只有两种选择：立刻重试，或把 503 直接抛给客户端。
// 前者会在"所有候选并发已满"这种瞬时状态里形成紧循环，把压力放大到上游；
// 后者把本可自愈的抖动暴露成失败。两类原因需要完全不同的等待：
//   - 容量类（并发已满 / lease 被抢）：在途请求一结束就会释放，短抖动即可；
//   - 证据类（探测中 / 等探测恢复）：要等探测周期回填证据，给长一点的等待；
//   - 无意义类（重试预算耗尽 / 调度关闭）：重试也没用，明确给 0。
//
// 上限刻意压在 2 秒内：等太久反而会错过刚刚释放出来的容量。
func suggestedRetryAfterMS(skipped map[string]int) int64 {
	if skipped["retry_budget_exhausted"] > 0 || skipped["dispatch_disabled"] > 0 || skipped["group_disabled"] > 0 {
		return 0
	}
	if skipped["probing"] > 0 || skipped["awaiting_probe_recovery"] > 0 {
		return 1500
	}
	if skipped["concurrency_full"] > 0 || skipped["lease_unavailable"] > 0 {
		return 200
	}
	return 300
}

type accountResponse struct {
	ID           string            `json:"id"`
	Name         string            `json:"name,omitempty"`
	Platform     string            `json:"platform,omitempty"`
	HealthStatus core.HealthStatus `json:"health_status,omitempty"`
}

type leaseResponse struct {
	ID        string `json:"id,omitempty"`
	TTLMS     int64  `json:"ttl_ms,omitempty"`
	AccountID string `json:"account_id,omitempty"`
}

type releaseLeaseRequest struct {
	RequestID string `json:"request_id"`
	LeaseID   string `json:"lease_id"`
	AccountID string `json:"account_id"`
}

type reportSuccessRequest struct {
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

type reportFailureRequest struct {
	RequestID    string `json:"request_id"`
	LeaseID      string `json:"lease_id"`
	APIKeyID     string `json:"api_key_id,omitempty"`
	AccountID    string `json:"account_id"`
	Platform     string `json:"platform"`
	GroupID      string `json:"group_id"`
	Model        string `json:"model"`
	SessionKey   string `json:"session_key,omitempty"`
	LatencyMS    int    `json:"latency_ms,omitempty"`
	StatusCode   int    `json:"status_code,omitempty"`
	ErrorCode    string `json:"error_code,omitempty"`
	ErrorMessage string `json:"error_message,omitempty"`
	// ErrorKind 是可选的分类提示，取值 network / timeout / client_canceled 等。
	// 网关在上报失败时只有字符串，只有它能判断出"这是连接层断了"的时候才需要
	// 带上它；不带时分类行为完全不变。详见 core.ErrorKindCause。
	ErrorKind   string `json:"error_kind,omitempty"`
	RequestType string `json:"request_type,omitempty"`
	Stream      *bool  `json:"stream,omitempty"`
}

func (s *Server) handleSelect(w http.ResponseWriter, r *http.Request) {
	if !s.authorizeDispatchRequest(w, r) {
		return
	}
	selectStartedAt := time.Now()
	if s.runtime == nil || s.snapshotProvider == nil {
		writeError(w, http.StatusServiceUnavailable, "dispatch runtime is not configured")
		return
	}
	var req selectRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := validateSelectRequest(req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !s.dispatchAttempts.beginSelection(req.RequestID) {
		// A duplicate in-flight selection must not acquire a second lease for the
		// same request. The caller can retry after the first selection returns.
		writeJSON(w, http.StatusOK, newSelectResponse(
			core.SelectResult{Decision: core.DecisionNoChannel, Reason: core.ReasonNoDispatchableChannel},
			req.GroupID,
			map[string]int{"selection_in_flight": 1},
			dispatchRetryPolicy{},
		))
		return
	}
	defer s.dispatchAttempts.endSelection(req.RequestID)
	// A snapshot that has loaded at least once stays authoritative even after it
	// exceeds its refresh budget. A slightly old routing table still serves
	// traffic correctly (health grades come from the events the snapshot already
	// contains), whereas refusing to route turns a slow refresh into a full
	// outage. Staleness is surfaced through headers and /healthz instead.
	if provider, ok := s.snapshotProvider.(SnapshotStatusProvider); ok {
		status := provider.SnapshotStatus()
		if !status.Ready {
			writeError(w, http.StatusServiceUnavailable, "scheduler snapshot has never loaded")
			return
		}
		if status.Stale {
			w.Header().Set("X-SubPilot-Snapshot-Stale", "1")
		}
		w.Header().Set("X-SubPilot-Snapshot-Age-Seconds", strconv.FormatInt(status.AgeSeconds, 10))
	}

	snapshot, err := s.snapshotProvider.Snapshot(r.Context(), SnapshotQuery{
		APIKeyID: req.APIKeyID,
		Platform: req.Platform,
		GroupID:  req.GroupID,
		Model:    req.Model,
	})
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "snapshot unavailable")
		return
	}
	resolvedGroupID := snapshot.GroupID
	if resolvedGroupID == "" {
		resolvedGroupID = req.GroupID
	}
	resolvedGroupName := displayGroupName(snapshot.GroupName, resolvedGroupID)
	groupConfig := snapshot.GroupConfig
	hasGroupConfig := groupConfig.GroupID != ""
	if groupConfig.GroupID == "" {
		groupConfig.GroupID = resolvedGroupID
	}
	if groupConfig.ForcedFallback == "" {
		groupConfig.ForcedFallback = "smart"
	}
	if snapshot.DispatchDisabled {
		writeJSON(w, http.StatusOK, selectResponse{
			Decision: core.DecisionNoChannel,
			Reason:   core.ReasonNoDispatchableChannel,
			GroupID:  resolvedGroupID,
			SkippedByReason: map[string]int{
				"dispatch_disabled": 1,
			},
		})
		return
	}
	if hasGroupConfig && !groupConfig.Enabled {
		writeJSON(w, http.StatusOK, newSelectResponse(
			core.SelectResult{Decision: core.DecisionNoChannel, Reason: core.ReasonNoDispatchableChannel},
			resolvedGroupID,
			map[string]int{"group_disabled": 1},
			dispatchRetryPolicy{},
		))
		return
	}
	req = applyDispatchPolicy(req, groupConfig, snapshot.Candidates)
	reservation := s.dispatchAttempts.reserve(req, time.Now())
	if reservation.Policy.Exhausted {
		writeJSON(w, http.StatusOK, newSelectResponse(
			core.SelectResult{Decision: core.DecisionNoChannel, Reason: core.ReasonNoDispatchableChannel},
			resolvedGroupID,
			map[string]int{"retry_budget_exhausted": 1},
			reservation.Policy,
		))
		return
	}
	candidates := append([]core.ChannelCandidate(nil), snapshot.Candidates...)
	for i := range candidates {
		candidates[i].Inflight += s.runtime.Inflight(candidates[i].AccountID)
	}
	// Failure reports update this overlay synchronously, so a new request does
	// not wait for the next database snapshot refresh before avoiding a bad
	// account.
	s.healthOverlay.apply(candidates)
	// 选择账本提供数据库里没有的"最近一次被选中"信号，让探索轮转能把试调度机会
	// 交给等待最久的无证据账号，而不是一直停在排序第一的那个账号上。
	s.selectionLedger.apply(resolvedGroupID, candidates, time.Now())
	// A successful probe only supplies recovery evidence. Mark the account for
	// one real-request trial so it can rejoin traffic immediately, while keeping
	// the marker pending if this request loses the lease race.
	recoveryTrialAccountIDs := s.selectionLedger.observeRecovery(resolvedGroupID, candidates, time.Now())
	skipped := map[string]int{}
	excludedAccountIDs := accountIDSet(req.ExcludedAccountIDs)
	if excludedAccountIDs == nil {
		excludedAccountIDs = make(map[string]struct{}, len(reservation.ExcludedAccountIDs))
	}
	for _, accountID := range reservation.ExcludedAccountIDs {
		excludedAccountIDs[accountID] = struct{}{}
	}
	maxAcceptableTTFTMS := req.MaxAcceptableTTFTMS
	if maxAcceptableTTFTMS <= 0 {
		maxAcceptableTTFTMS = groupConfig.MaxAcceptableTTFTMS
	}
	if maxAcceptableTTFTMS <= 0 {
		maxAcceptableTTFTMS = defaultMaxAcceptableTTFTMS
	}
	sticky := s.getSticky(req, resolvedGroupID)
	leaseTTL := req.LeaseTTLMS
	if leaseTTL <= 0 {
		leaseTTL = s.leaseTTLMS
	}
	stickyTTL := req.StickyTTLMS
	if stickyTTL <= 0 {
		stickyTTL = groupConfig.StickyTTLMS
	}
	if stickyTTL <= 0 {
		stickyTTL = s.stickyTTLMS
	}
	forcedAccountID := req.ForcedAccountID
	if forcedAccountID == "" {
		forcedAccountID = groupConfig.ForcedAccountID
	}
	forcedFallback := req.ForcedFallback
	if forcedFallback == "" {
		forcedFallback = groupConfig.ForcedFallback
	}

	// 抢 lease 失败的账号只在本请求内排除，不再靠"把 Inflight 改成满"这种副作用
	// 来排除：那样既会污染返回给看板的候选快照，也会让跳过原因显示成并发已满，
	// 而不是"这个请求已经试过它"。
	leaseExcluded := make(map[string]struct{}, len(candidates))
	for attempts := 0; attempts < len(candidates); attempts++ {
		result := core.SelectChannel(core.SelectRequest{
			RequestID:               req.RequestID,
			Platform:                req.Platform,
			GroupID:                 resolvedGroupID,
			Model:                   req.Model,
			SessionKey:              req.SessionKey,
			ClientType:              req.ClientType,
			MaxAcceptableTTFTMS:     maxAcceptableTTFTMS,
			PurchaseLookup:          core.PurchaseLookupFromContext(r.Context()),
			Candidates:              candidates,
			ExcludedAccountIDs:      excludedAccountIDs,
			LeaseExcludedAccountIDs: leaseExcluded,
			RecoveryTrialAccountIDs: recoveryTrialAccountIDs,
			Sticky:                  sticky,
			Policy: core.SelectPolicy{
				ForcedAccountID:    forcedAccountID,
				PreferredAccountID: groupConfig.PreferredAccountID,
				ForcedFallback:     fallbackOrSmart(forcedFallback),
				StickyTTLMS:        stickyTTL,
				DispatchStrategy:   core.DispatchStrategy(groupConfig.DispatchStrategy),
				OAuthPreference:    snapshot.OAuthPreference,
				Tuning:             dispatchTuningFromDTO(groupConfig.DispatchTuning),
			},
		})
		mergeSkipped(skipped, result.Details.SkippedByReason)
		if result.Decision != core.DecisionSelected {
			s.decisions.record(req, resolvedGroupID, resolvedGroupName, result, candidates, skipped, reservation.Policy, time.Since(selectStartedAt).Milliseconds())
			writeJSON(w, http.StatusOK, newSelectResponse(result, resolvedGroupID, skipped, reservation.Policy))
			return
		}

		selected, ok := findCandidate(candidates, result.AccountID)
		if !ok {
			writeError(w, http.StatusInternalServerError, "selected account missing from snapshot")
			return
		}
		// MaxConcurrency <= 0 在上游表示"不限并发"，不能直接当成本地上限，
		// 否则这类账号永远拿不到 lease。统一换算成 SubPilot 的有效上限。
		//
		// 组配置/默认租约必须覆盖我们交给调用方的 attempt timeout：LeaseTTLMS
		// 默认 60 秒，而自适应单次信封可以长于它（分组把 adaptive_timeout_max_ms
		// 配大时最典型）。覆盖不到时，请求还在跑、租约却已经过期，账号在
		// in-flight 统计里被看成有空闲，下一个请求会被调度到同一个账号上，直接
		// 突破它的并发上限。
		//
		// 请求体里显式给出的 lease_ttl_ms 是调用方自己的决定（例如主动要求"短
		// 租约、早释放"），保持权威，不在这里改写；只有租约来自分组配置或服务端
		// 默认值时，才把下限抬到"单次信封 + 上报余量"。
		// 用请求的**总**预算收口单次信封，而不是"剩余预算"：剩余预算会随着
		// 请求在无解状态下的等待而缩水，用它收口会让真正拿到账号的那次尝试带上
		// 一个注定超时的信封，超时还会被记成该账号的失败。
		attemptTimeoutMS := selectedAttemptTimeoutMS(groupConfig, req.Model, selected, req.RetryBudgetMS)
		effectiveLeaseTTLMS := leaseTTL
		if req.LeaseTTLMS <= 0 && attemptTimeoutMS > 0 && attemptTimeoutMS+leaseTTLReportSlackMS > effectiveLeaseTTLMS {
			effectiveLeaseTTLMS = attemptTimeoutMS + leaseTTLReportSlackMS
		}
		lease := s.runtime.AcquireLease(selected.AccountID, req.RequestID, core.EffectiveConcurrency(selected.MaxConcurrency), effectiveLeaseTTLMS, runtime.LeaseMetadata{
			SelectionReason: string(result.Reason),
		})
		if lease.Acquired {
			// Recovery trials are one-shot even when the account allows multiple
			// concurrent leases. Two /select calls may have observed the same
			// pending marker before either one acquired a lease; only the first
			// successful consumer may keep its lease. The loser releases the
			// lease immediately and retries selection with this account excluded.
			if _, pendingTrial := recoveryTrialAccountIDs[selected.AccountID]; pendingTrial &&
				!s.selectionLedger.consumeRecoveryTrial(resolvedGroupID, selected.AccountID, time.Now()) {
				s.runtime.ReleaseLease(lease.LeaseID)
				leaseExcluded[selected.AccountID] = struct{}{}
				continue
			}
			selectedRetryPolicy := reservation.Policy
			selectedRetryPolicy.AttemptTimeoutMS = attemptTimeoutMS
			// 到这一步才算真正把账号派出去，落账一次尝试。no_channel 路径不会
			// 走到这里，所以容量抖动不会消耗调用方的尝试预算。
			s.dispatchAttempts.commitSelection(req.RequestID, selected.AccountID, time.Now())
			s.selectionLedger.record(resolvedGroupID, selected.AccountID, time.Now())
			s.decisions.record(req, resolvedGroupID, resolvedGroupName, result, candidates, skipped, reservation.Policy, time.Since(selectStartedAt).Milliseconds())

			response := newSelectResponse(result, resolvedGroupID, skipped, selectedRetryPolicy)
			response.Account = accountResponse{
				ID:           selected.AccountID,
				Name:         selected.Name,
				Platform:     selected.Platform,
				HealthStatus: selected.HealthStatus,
			}
			response.Lease = leaseResponse{
				ID:        lease.LeaseID,
				TTLMS:     effectiveLeaseTTLMS,
				AccountID: selected.AccountID,
			}
			writeJSON(w, http.StatusOK, response)
			return
		}
		// 下一轮 SelectChannel 会把 leaseExcluded 记成 lease_unavailable，
		// 由 mergeSkipped 汇总，这里不再手工加计数（否则会重复统计）。
		leaseExcluded[selected.AccountID] = struct{}{}
	}

	s.decisions.record(req, resolvedGroupID, resolvedGroupName, core.SelectResult{
		Decision: core.DecisionNoChannel,
		Reason:   core.ReasonNoDispatchableChannel,
		Details:  core.SelectDetails{SkippedByReason: skipped},
	}, candidates, skipped, reservation.Policy, time.Since(selectStartedAt).Milliseconds())
	writeJSON(w, http.StatusOK, newSelectResponse(
		core.SelectResult{Decision: core.DecisionNoChannel, Reason: core.ReasonNoDispatchableChannel},
		resolvedGroupID,
		skipped,
		reservation.Policy,
	))
}

func accountIDSet(accountIDs []string) map[string]struct{} {
	if len(accountIDs) == 0 {
		return nil
	}
	excluded := make(map[string]struct{}, len(accountIDs))
	for _, accountID := range accountIDs {
		if accountID = strings.TrimSpace(accountID); accountID != "" {
			excluded[accountID] = struct{}{}
		}
	}
	return excluded
}

// hardAccountFailure 判断错误是否说明该账号短期内不再可用，需要丢弃会话的
// 提示缓存绑定。只有账号级死路（鉴权失效、配额耗尽、模型不可用、明确的上游
// 拒绝）才值得拆掉粘性；限流、超时、网络抖动、过载这类瞬时错误保留绑定，
// 让会话在账号恢复后回到同一个上游，避免反复重建提示缓存。
func hardAccountFailure(errorType core.ErrorType) bool {
	switch errorType {
	case core.ErrAuthError, core.ErrQuotaExhausted, core.ErrModelError, core.ErrClientError:
		return true
	default:
		return false
	}
}

func (s *Server) handleReleaseLease(w http.ResponseWriter, r *http.Request) {
	if !s.authorizeDispatchRequest(w, r) {
		return
	}
	if s.runtime == nil {
		writeError(w, http.StatusServiceUnavailable, "dispatch runtime is not configured")
		return
	}
	var req releaseLeaseRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := validateReport(req.RequestID, req.LeaseID, req.AccountID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.runtime.ReleaseLease(req.LeaseID)

	w.WriteHeader(http.StatusNoContent)
}

func displayGroupName(groupName, groupID string) string {
	if groupName != "" {
		return groupName
	}
	return groupID
}

func (s *Server) handleReportSuccess(w http.ResponseWriter, r *http.Request) {
	if !s.authorizeDispatchRequest(w, r) {
		return
	}
	if s.runtime == nil {
		writeError(w, http.StatusServiceUnavailable, "dispatch runtime is not configured")
		return
	}
	var req reportSuccessRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := validateReport(req.RequestID, req.LeaseID, req.AccountID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	release := s.runtime.ReleaseLease(req.LeaseID)
	// A live lease is the single acknowledgement that this outcome belongs to
	// the current dispatch. A response retry or a stale success after a failure
	// must neither overwrite the decision outcome nor add another success sample
	// to the health metrics.
	if !release.Found || !release.Active {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	// Only a live lease proves that this success belongs to the current
	// dispatch. Late/duplicate reports must not clear a fresh failure overlay
	// and immediately make the same account eligible again.
	s.healthOverlay.markSuccess(req.AccountID)
	s.dispatchAttempts.complete(req.RequestID)
	s.decisions.recordOutcome(req.RequestID, req.AccountID, "success", req.LatencyMS)
	if req.SessionKey != "" {
		// A last-resort success proves only that the emergency attempt happened to
		// work. Persisting it as a normal sticky would prevent recovered healthy
		// accounts from taking traffic again. Runtime tombstones retain the reason
		// after the concurrency lease itself expires. Unknown/already-consumed
		// leases are also ignored so a duplicate report cannot recreate stickiness.
		if release.Metadata.SelectionReason != string(core.ReasonLastResort) {
			ttl := req.StickyTTLMS
			if ttl <= 0 {
				ttl = s.stickyTTLMS
			}
			s.runtime.SetSticky(stickyKey(req.Platform, req.GroupID, req.APIKeyID, req.Model, req.SessionKey), req.AccountID, ttl)
		}
	}
	_ = s.publishEvent(r.Context(), DispatchEvent{
		Type:            EventSuccess,
		RequestID:       req.RequestID,
		APIKeyID:        req.APIKeyID,
		AccountID:       req.AccountID,
		Platform:        req.Platform,
		GroupID:         req.GroupID,
		Model:           req.Model,
		SessionKey:      req.SessionKey,
		LeaseID:         req.LeaseID,
		LatencyMS:       req.LatencyMS,
		FirstTokenMS:    req.FirstTokenMS,
		RequestType:     normalizeReportRequestType(req.RequestType, req.Stream),
		Stream:          req.Stream,
		OfficialUSDUsed: req.OfficialUSDUsed,
		OccurredAt:      time.Now(),
	})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleReportFailure(w http.ResponseWriter, r *http.Request) {
	if !s.authorizeDispatchRequest(w, r) {
		return
	}
	if s.runtime == nil {
		writeError(w, http.StatusServiceUnavailable, "dispatch runtime is not configured")
		return
	}
	var req reportFailureRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := validateReport(req.RequestID, req.LeaseID, req.AccountID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	release := s.runtime.ReleaseLease(req.LeaseID)
	errorType := core.ClassifyError(core.ErrorInput{
		StatusCode: req.StatusCode,
		Message:    req.ErrorMessage,
		Code:       req.ErrorCode,
		Cause:      core.ErrorKindCause(req.ErrorKind),
	})
	retryPolicy := s.dispatchAttempts.failurePolicy(req, time.Now())
	// A gateway may retry the same failure report after losing our response. The
	// retry guard de-duplicates the attempt count; mirror that idempotency for
	// the in-memory health overlay so one upstream failure cannot become a
	// synthetic streak of two or three failures and quarantine the account.
	// A failure with no live lease is a late/duplicate report (or an attempt that
	// never passed through /select). It may still be audited and counted against
	// the request retry guard, but must not mutate account health: an expired
	// lease's stale failure arriving after a later success would otherwise
	// resurrect a bad overlay and trigger an unnecessary account switch.
	// A client abort is worth auditing (it explains "why did this request stop")
	// but is neither account evidence nor a retry opportunity.
	clientAborted := errorType == core.ErrClientCanceled
	requestPolicyIgnored := errorType == core.ErrClientError || isNonRetryableRequestFailure(req.StatusCode, req.ErrorCode, req.ErrorMessage)
	// Retry/health accounting is idempotent per request/account. The retry guard is
	// still updated for a report whose lease has already expired, because the caller
	// may have lost the response and must not use that ambiguity to obtain unlimited
	// attempts. Only a live lease is allowed to mutate the health overlay.
	failureReported := !clientAborted && !requestPolicyIgnored &&
		s.dispatchAttempts.markFailureReported(req.RequestID, req.AccountID, time.Now())
	tracked := failureReported && release.Active &&
		s.healthOverlay.markDispatchFailure(req.AccountID, req.StatusCode, errorType, req.ErrorCode, req.ErrorMessage)
	auditable := failureReported || clientAborted
	switch {
	case failureReported && release.Active:
		s.decisions.recordOutcome(req.RequestID, req.AccountID, "failure", req.LatencyMS)
	case clientAborted && release.Active:
		s.decisions.recordOutcome(req.RequestID, req.AccountID, "canceled", req.LatencyMS)
	default:
		s.decisions.recordOutcome(req.RequestID, req.AccountID, "ignored", req.LatencyMS)
	}
	if req.SessionKey != "" && tracked {
		if hardAccountFailure(errorType) {
			// Only an account-level dead end is worth throwing away the prompt
			// cache binding. Transient failures keep the binding so the session
			// returns to the same account once it recovers; stickyBonus already
			// withholds the affinity bonus until the account grades healthy
			// again, so a retained binding can never pin traffic to a bad
			// account.
			deleteSticky(s.runtime, stickyKey(req.Platform, req.GroupID, req.APIKeyID, req.Model, req.SessionKey))
		}
	}
	if !auditable {
		writeFailurePolicyHeaders(w, "fail_fast", errorType, 0, retryPolicy)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if release.Active {
		_ = s.publishEvent(r.Context(), DispatchEvent{
			Type:        EventFailure,
			RequestID:   req.RequestID,
			APIKeyID:    req.APIKeyID,
			AccountID:   req.AccountID,
			Platform:    req.Platform,
			GroupID:     req.GroupID,
			Model:       req.Model,
			SessionKey:  req.SessionKey,
			LeaseID:     req.LeaseID,
			StatusCode:  req.StatusCode,
			ErrorCode:   req.ErrorCode,
			ErrorText:   req.ErrorMessage,
			ErrorType:   errorType,
			RequestType: normalizeReportRequestType(req.RequestType, req.Stream),
			Stream:      req.Stream,
			OccurredAt:  time.Now(),
		})
	}
	action := "retry_next"
	if retryPolicy.Exhausted || clientAborted {
		// Retrying for a caller that is already gone only burns account capacity
		// and pollutes the next attempt's latency numbers.
		action = "stop"
	}
	writeFailurePolicyHeaders(w, action, errorType, s.healthOverlay.cooldownRemaining(req.AccountID, time.Now()), retryPolicy)
	w.WriteHeader(http.StatusNoContent)
}

func writeFailurePolicyHeaders(w http.ResponseWriter, action string, errorType core.ErrorType, cooldown time.Duration, policy dispatchRetryPolicy) {
	w.Header().Set("X-SubPilot-Retry-Action", action)
	w.Header().Set("X-SubPilot-Error-Type", string(errorType))
	w.Header().Set("X-SubPilot-Attempt", strconv.Itoa(policy.Attempt))
	w.Header().Set("X-SubPilot-Remaining-Attempts", strconv.Itoa(policy.RemainingAttempts))
	w.Header().Set("X-SubPilot-Remaining-Budget-Ms", strconv.FormatInt(policy.RemainingBudgetMS, 10))
	w.Header().Set("X-SubPilot-Cooldown-Ms", strconv.FormatInt(cooldown.Milliseconds(), 10))
}

func (s *Server) getSticky(req selectRequest, resolvedGroupID string) *core.StickyState {
	if req.SessionKey == "" {
		return nil
	}
	sticky, ok := s.runtime.GetSticky(stickyKey(req.Platform, resolvedGroupID, req.APIKeyID, req.Model, req.SessionKey))
	if !ok {
		return nil
	}
	return &core.StickyState{AccountID: sticky.AccountID, UpdatedAtMS: sticky.UpdatedAtMS}
}

type stickyDeleter interface {
	DeleteSticky(key string)
}

func deleteSticky(store any, key string) {
	if deleter, ok := store.(stickyDeleter); ok {
		deleter.DeleteSticky(key)
		return
	}
	// Runtime implementations predating DeleteSticky still get a harmless
	// short-lived empty binding rather than retaining the failed account.
	if runtimeStore, ok := store.(interface{ SetSticky(string, string, int64) }); ok {
		runtimeStore.SetSticky(key, "", 1)
	}
}

func validateSelectRequest(req selectRequest) error {
	if err := validateDispatchField(req.RequestID, "request_id", 256); err != nil {
		return err
	}
	if err := validateDispatchField(req.Platform, "platform", 64); err != nil {
		return err
	}
	if err := validateDispatchField(req.Model, "model", 256); err != nil {
		return err
	}
	if err := validateDispatchField(req.GroupID, "group_id", 256); err != nil {
		return err
	}
	if err := validateDispatchField(req.APIKeyID, "api_key_id", 256); err != nil {
		return err
	}
	if err := validateDispatchField(req.SessionKey, "session_key", 512); err != nil {
		return err
	}
	if err := required(req.RequestID, "request_id"); err != nil {
		return err
	}
	if err := required(req.Platform, "platform"); err != nil {
		return err
	}
	if req.GroupID == "" && req.APIKeyID == "" {
		return required("", "group_id or api_key_id")
	}
	return required(req.Model, "model")
}

func validateReport(requestID, leaseID, accountID string) error {
	if err := validateDispatchField(requestID, "request_id", 256); err != nil {
		return err
	}
	if err := validateDispatchField(leaseID, "lease_id", 512); err != nil {
		return err
	}
	if err := validateDispatchField(accountID, "account_id", 256); err != nil {
		return err
	}
	if err := required(requestID, "request_id"); err != nil {
		return err
	}
	if err := required(leaseID, "lease_id"); err != nil {
		return err
	}
	return required(accountID, "account_id")
}

func validateDispatchField(value, name string, maxRunes int) error {
	if utf8.RuneCountInString(value) > maxRunes {
		return fmt.Errorf("%s is too long", name)
	}
	return nil
}

func normalizeReportRequestType(value string, stream *bool) string {
	switch value {
	case "sync", "stream", "ws_v2", "unknown":
		return value
	}
	if stream == nil {
		return ""
	}
	if *stream {
		return "stream"
	}
	return "sync"
}

func stickyKey(platform, groupID, apiKeyID, model, sessionKey string) string {
	if strings.ContainsAny(platform+groupID+apiKeyID+model+sessionKey, ":") {
		// Preserve the historical key format for ordinary identifiers, but use a
		// length-prefixed encoding whenever a component contains the delimiter.
		// This prevents two different tuples from colliding while keeping existing
		// sticky entries readable during the transition.
		return fmt.Sprintf("v2:%d:%s:%d:%s:%d:%s:%d:%s:%d:%s",
			len(platform), platform, len(groupID), groupID, len(apiKeyID), apiKeyID,
			len(model), model, len(sessionKey), sessionKey)
	}
	return platform + ":" + groupID + ":" + apiKeyID + ":" + model + ":" + sessionKey
}

func fallbackOrSmart(value string) string {
	switch value {
	case "reject", "strict":
		return "reject"
	case "":
		return "smart"
	default:
		return value
	}
}

// mergeSkipped 用"取最大值"合并每轮的跳过原因统计，而不是求和。
//
// 每一轮 SelectChannel 都是拿同一份完整候选集重新做一次全量分类，所以同一个
// 原因在多轮里出现的数字是"同一批账号"的复述，而不是新增账号数量。用求和会
// 把计数按重试轮数放大：第 1 轮排除 1 个账号，第 2 轮把同一个账号再记一次，
// 3 个候选各失败一次时 lease_unavailable 会报成 1+2=3，看板据此解释"为什么
// 没得选"就会失真。
//
// 各原因在轮次之间要么保持不变（concurrency_full / probing / caller_excluded），
// 要么单调递增（lease_unavailable 随本轮已试账号累积），所以取最大值等价于
// 采用分类最完整的那一轮：既不会漏掉原因，也不会把数量算多。
func mergeSkipped(dst, src map[string]int) {
	for reason, count := range src {
		if count > dst[reason] {
			dst[reason] = count
		}
	}
}

func findCandidate(candidates []core.ChannelCandidate, accountID string) (core.ChannelCandidate, bool) {
	for _, candidate := range candidates {
		if candidate.AccountID == accountID {
			return candidate, true
		}
	}
	return core.ChannelCandidate{}, false
}

var _ runtime.Store = (*runtime.MemoryStore)(nil)
