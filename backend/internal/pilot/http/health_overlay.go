package httpapi

import (
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pilot/core"
)

const (
	staleFailureOverlayTTL = 5 * time.Minute
)

// quotaResetZone 是配额重置时间使用的时区。供应商的"企业池配额"按北京时间零点
// 重置，这里固定 +08:00，不依赖容器 TZ 环境。
var quotaResetZone = time.FixedZone("Asia/Shanghai", 8*60*60)

// quotaExhaustedMarkers 是配额耗尽的可识别特征。error_code 优先，其次 message。
var quotaExhaustedMarkers = []string{
	"pool_quota_exhausted",
	"quota is exhausted",
	"enterprise pool quota",
	"quota exhausted",
	"配额已用尽",
	"额度已用尽",
	// 2026-12-01：中文 new-api 系上游的余额不足措辞（value 已 tolower）。
	// 只加明确指向「账号侧余额」的中文文案；英文的 insufficient_balance 这类
	// 下划线 code 语义有歧义（也可能指客户侧欠费），交给 core.ClassifyError 的
	// 主判据处理，不在这里兜底，避免误挂起。
	"额度不足",
	"余额不足",
	"余额已用尽",
	"请充值",
}

// isQuotaExhaustedFailure 判断这次失败是否是"供应商配额耗尽"。
//
// 典型形态（2026-10-08 实测，账号 ccmax-tg/921）：
//
//	{"kind":"retry_exhausted","detail":"{\"error\":{\"code\":\"pool_quota_exhausted\",
//	 \"message\":\"Enterprise pool quota is exhausted. Please add quota before retrying.\",
//	 \"type\":\"billing_error\"}}","upstream_status_code":402}
//
// 只有 402/429 才考虑，避免把普通业务错误误判成额度问题。
func isQuotaExhaustedFailure(statusCode int, errorCode, message string) bool {
	// 2026-12-01：新增 403。国内 new-api 系上游对"余额不足"普遍返回 403（而非 402/429），
	// 原先这里只认 402/429，导致欠费账号全部漏判、配额挂起永不触发。
	// 403 下仍需 markers 命中才算配额（凭证错误 / 分组删除等不在此列，保持 auth_error）。
	if statusCode != http.StatusPaymentRequired &&
		statusCode != http.StatusTooManyRequests &&
		statusCode != http.StatusForbidden {
		return false
	}
	value := strings.ToLower(strings.TrimSpace(errorCode + " " + message))
	for _, marker := range quotaExhaustedMarkers {
		if strings.Contains(value, marker) {
			return true
		}
	}
	return false
}

// nextQuotaResetAt 返回 now 之后的下一个本地零点（Asia/Shanghai）。
// 固定时区没有夏令时，直接加 24 小时是安全的。
func nextQuotaResetAt(now time.Time) time.Time {
	local := now.In(quotaResetZone)
	midnight := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, quotaResetZone)
	return midnight.Add(24 * time.Hour)
}

type dispatchHealthOverlay struct {
	writes  sync.WaitGroup
	mu      sync.Mutex
	entries map[string]dispatchHealthOverlayEntry
	// expiredDispatch keeps a short-lived marker after the stale overlay has
	// expired. A probe result can arrive after apply removed the live entry;
	// retaining the provenance lets that result reopen one real-request trial.
	expiredDispatch map[string]dispatchHealthOverlayEntry
	// onQuotaSuspension 把"配额耗尽挂起"持久化到 DB（untilMS=0 表示不需要写）。
	// 进程内状态负责即时生效，DB 负责跨重启与面板可见；两者都以时间戳为准，
	// 到点后无需清理——消费者一律用"suspended_until_ms > now()"判定。
	onQuotaSuspension func(accountID string, untilMS int64)
}

// SetQuotaSuspensionHook 注册配额挂起的持久化回调。必须在开始接收调度失败上报前设置。
func (o *dispatchHealthOverlay) SetQuotaSuspensionHook(fn func(accountID string, untilMS int64)) {
	if o == nil {
		return
	}
	o.mu.Lock()
	o.onQuotaSuspension = fn
	o.mu.Unlock()
}

// notifyQuotaSuspension 在锁外调用持久化钩子，避免把 DB 往返算进 overlay 锁持有时间。
func (o *dispatchHealthOverlay) notifyQuotaSuspension(accountID string, untilMS int64) {
	if o == nil {
		return
	}
	o.mu.Lock()
	fn := o.onQuotaSuspension
	o.mu.Unlock()
	if fn != nil && untilMS > 0 {
		fn(accountID, untilMS)
	}
}

type dispatchHealthOverlayEntry struct {
	until             time.Time
	errorType         core.ErrorType
	streak            int
	recoverySuccesses int
	// probeRecovered records an explicit successful probe without erasing the
	// stronger real-request failure evidence. It lets the scheduler open one
	// controlled trial immediately while the account remains suspect.
	probeRecovered bool
	// fromDispatch distinguishes real-request evidence from a manual probe
	// failure. A successful probe may clear the latter, but must never erase a
	// newer real-request failure.
	fromDispatch bool
	// suspendedUntil 是"配额耗尽"硬禁用的截止时间（供应商本地次日 00:00）。
	// 与 until（5 分钟可见性窗口）性质不同：它到期前账号完全不参与调度，
	// 到点自动恢复，因此不需要额外的定时任务。零值表示未挂起。
	//
	// 为什么单独一个字段而不是复用 enabled/健康档位：配额耗尽是供应商侧的
	// 额度约束（402 billing_error / pool_quota_exhausted），不是账号质量问���，
	// 健康探测恢复不了它——继续调度只会持续 402 并拖垮同组其它请求。
	suspendedUntil time.Time
}

func newDispatchHealthOverlay() *dispatchHealthOverlay {
	return &dispatchHealthOverlay{
		entries:         make(map[string]dispatchHealthOverlayEntry),
		expiredDispatch: make(map[string]dispatchHealthOverlayEntry),
	}
}

// markFailure updates the in-memory dispatch view before the persistence event
// is queued. It returns false for request-scoped policy refusals, which must not
// affect account health at all.
func (o *dispatchHealthOverlay) markFailure(accountID string, statusCode int, errorType core.ErrorType, errorCode, message string) bool {
	return o.markFailureSource(accountID, statusCode, errorType, errorCode, message, false)
}

func (o *dispatchHealthOverlay) markDispatchFailure(accountID string, statusCode int, errorType core.ErrorType, errorCode, message string) bool {
	return o.markFailureSource(accountID, statusCode, errorType, errorCode, message, true)
}

func (o *dispatchHealthOverlay) markProbeFailure(accountID string, statusCode int, errorType core.ErrorType, errorCode, message string) bool {
	return o.markFailureSource(accountID, statusCode, errorType, errorCode, message, false)
}

func (o *dispatchHealthOverlay) markFailureSource(accountID string, statusCode int, errorType core.ErrorType, errorCode, message string, fromDispatch bool) bool {
	if o == nil || strings.TrimSpace(accountID) == "" {
		return false
	}
	// A client abort says nothing about the account. It is still worth showing in
	// the ops log, but it must never raise the failure streak, clear stickiness or
	// push the account toward quarantine.
	if errorType == core.ErrClientCanceled {
		return false
	}
	if errorType == core.ErrClientError || isNonRetryableRequestFailure(statusCode, errorCode, message) {
		return false
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	// 配额挂起要落库（面板可见 + 跨重启），但那是 DB 往返，不能占着 overlay 锁、
	// 也不能拖慢失败上报的响应。用 goroutine 异步写，且天然幂等。
	var suspendAccountID string
	var suspendUntilMS int64
	// A new dispatch failure supersedes any late-probe marker left by an older
	// failure for the same account.
	delete(o.expiredDispatch, accountID)
	entry := o.entries[accountID]
	if errorType == core.ErrQuotaExhausted || isQuotaExhaustedFailure(statusCode, errorCode, message) {
		// 配额耗尽：立刻挂起到次日零点，且后续任何证据（探测成功、晚到的重试）
		// 都不能提前解除——配额不恢复之前继续调度只会持续 402。
		// 主判据是 core.ErrQuotaExhausted（ClassifyError 已覆盖各家措辞），
		// 字符串判据兜底，防止分类器漏掉某个变体。
		resetAt := nextQuotaResetAt(time.Now())
		if entry.suspendedUntil.IsZero() || entry.suspendedUntil.Before(resetAt) {
			entry.suspendedUntil = resetAt
		}
		entry.probeRecovered = false
		entry.recoverySuccesses = 0
		suspendAccountID, suspendUntilMS = accountID, entry.suspendedUntil.UnixMilli()
	}
	// A probe failure cannot downgrade the provenance of an existing dispatch
	// failure. Keep the stronger real-request evidence and its streak intact.
	if entry.fromDispatch && !fromDispatch {
		entry.probeRecovered = false
		o.entries[accountID] = entry
		return true
	}
	entry.streak++
	entry.errorType = errorType
	entry.recoverySuccesses = 0
	entry.probeRecovered = false
	entry.fromDispatch = entry.fromDispatch || fromDispatch
	// This overlay closes the persistence gap immediately after a failure. It is
	// intentionally not a dispatch cooldown: the scheduler uses health grades
	// and successful probes, while this entry only expires when the DB snapshot
	// has had time to catch up.
	entry.until = time.Now().Add(staleFailureOverlayTTL)
	o.entries[accountID] = entry
	if suspendUntilMS > 0 {
		o.writes.Go(func() { o.notifyQuotaSuspension(suspendAccountID, suspendUntilMS) })
	}
	return true
}

// cooldownRemaining is retained for response compatibility. Dispatch no longer
// communicates or enforces a timer-based retry delay.
func (o *dispatchHealthOverlay) cooldownRemaining(accountID string, now time.Time) time.Duration {
	_ = o
	_ = accountID
	_ = now
	return 0
}

func (o *dispatchHealthOverlay) markSuccess(accountID string) {
	if o == nil || strings.TrimSpace(accountID) == "" {
		return
	}
	o.mu.Lock()
	entry, ok := o.entries[accountID]
	if !ok {
		delete(o.expiredDispatch, accountID)
		o.mu.Unlock()
		return
	}
	entry.recoverySuccesses++
	// One late success from an already in-flight batch must not reopen an
	// account immediately after another request proved it unavailable. Require
	// two consecutive real successes; a new failure resets this evidence.
	if entry.recoverySuccesses >= 2 {
		delete(o.entries, accountID)
	} else {
		o.entries[accountID] = entry
	}
	o.mu.Unlock()
}

func (o *dispatchHealthOverlay) markProbeSuccess(accountID string) {
	if o == nil || strings.TrimSpace(accountID) == "" {
		return
	}
	o.mu.Lock()
	if entry, ok := o.entries[accountID]; ok && entry.suspendedUntil.After(time.Now()) {
		// 配额耗尽挂起中，探测成功不能提前解除：探测通常是轻量模型，
		// 答得上不代表企业池额度恢复。
		o.mu.Unlock()
		return
	}
	if entry, ok := o.entries[accountID]; ok && entry.fromDispatch {
		// Probe success only proves the endpoint answered once; it does not erase
		// a failure observed under real traffic. Keep the failure streak and the
		// suspect status, but expose the fresh probe as permission for the
		// scheduler's one-shot real-request trial.
		entry.probeRecovered = true
		entry.recoverySuccesses = 0
		// A dispatch overlay may have outlived its original persistence grace
		// period before the asynchronous probe completed. Keep the entry alive
		// long enough for the scheduler to consume this fresh recovery trial.
		entry.until = time.Now().Add(staleFailureOverlayTTL)
		o.entries[accountID] = entry
		o.mu.Unlock()
		return
	}
	if entry, ok := o.expiredDispatch[accountID]; ok && entry.fromDispatch && entry.until.After(time.Now()) {
		// apply() already removed the visible overlay, but the failure provenance
		// is still useful for an asynchronous probe completion. Recreate the
		// suspect entry with a fresh trial window and consume the marker once.
		delete(o.expiredDispatch, accountID)
		entry.probeRecovered = true
		entry.recoverySuccesses = 0
		entry.until = time.Now().Add(staleFailureOverlayTTL)
		o.entries[accountID] = entry
		o.mu.Unlock()
		return
	}
	delete(o.expiredDispatch, accountID)
	delete(o.entries, accountID)
	o.mu.Unlock()
}

func (o *dispatchHealthOverlay) apply(candidates []core.ChannelCandidate) {
	if o == nil || len(candidates) == 0 {
		return
	}
	now := time.Now()
	o.mu.Lock()
	defer o.mu.Unlock()
	for accountID, entry := range o.expiredDispatch {
		if !entry.until.After(now) {
			delete(o.expiredDispatch, accountID)
		}
	}
	for index := range candidates {
		entry, ok := o.entries[candidates[index].AccountID]
		if !ok {
			continue
		}
		if entry.suspendedUntil.After(now) {
			// 配额耗尽挂起中：硬禁用到次日零点，探测恢复不解除。
			candidates[index].HealthStatus = core.HealthDisabled
			candidates[index].LastErrorType = entry.errorType
			candidates[index].DispatchFailureStreak = entry.streak
			candidates[index].ProbeRecoveryReady = false
			if !entry.until.After(now) {
				// 可见性窗口先到期时把 entry 续命到挂起期结束，
				// 否则会被下面的过期清理删掉，导致挂起提前失效。
				entry.until = entry.suspendedUntil
				o.entries[candidates[index].AccountID] = entry
			}
			continue
		}
		if !entry.until.After(now) {
			delete(o.entries, candidates[index].AccountID)
			if entry.fromDispatch {
				// Keep only the provenance needed by a late probe. The visible
				// health overlay remains expired and is no longer applied.
				entry.until = now.Add(staleFailureOverlayTTL)
				o.expiredDispatch[candidates[index].AccountID] = entry
			}
			continue
		}
		candidates[index].HealthStatus = core.HealthSuspect
		candidates[index].LastErrorType = entry.errorType
		candidates[index].DispatchFailureStreak = entry.streak
		// ProbeRecoveryReady may come from a snapshot created before markFailure.
		// The synchronous failure overlay is newer and must win that race unless
		// an explicit successful probe has since reopened a single trial.
		candidates[index].ProbeRecoveryReady = entry.probeRecovered
	}
}

func isNonRetryableRequestFailure(statusCode int, errorCode, message string) bool {
	if statusCode != http.StatusForbidden {
		return false
	}
	value := strings.ToLower(strings.TrimSpace(errorCode + " " + message))
	for _, marker := range []string{
		"content_policy_error",
		"content_policy_violation",
		"content policy",
		"content moderation",
		"usage policy",
		"safety policy",
	} {
		if strings.Contains(value, marker) {
			return true
		}
	}
	return false
}
