package httpapi

import (
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pilot/core"
)

// selectionLedgerRetention 是账本里单条记录的保留时间。
//
// 它必须覆盖调度侧的"探索饥饿阈值"（core.unobservedExplorationStarvedWaitMS，
// 当前 10 分钟），否则 10 分钟这个门槛在真实运行中永远观察不到：记录先被这里
// 剪掉，LastSelectedAgeMS 变成 nil，core 会把 nil 直接当作"饥饿"处理，于是任何
// 超过保留期没被选中的账号都会立刻被判定为需要加速探索，自适应降级成"永远走
// 快档"。保留期取 30 分钟，既让 10 分钟门槛是真实数据，也给"从未被选中"和
// "很久没被选中"留出足够宽的区分带。
//
// 内存占用与保留期无关：entries 按账号 ID 建索引，条数上限就是账号数。
const selectionLedgerRetention = 30 * time.Minute

// dispatchSelectionLedger 记录每个账号"最近一次被真实调度选中"的时刻。
//
// 为什么需要它：真实请求证据是调度唯一可信的健康来源，但一个账号只有在被选中
// 之后才可能拿到真实请求。探索通道原本只用请求 ID 的哈希决定"这一次要不要探索、
// 探索谁"，在低流量分组里哈希可能长时间不命中，某个账号就会一直没有任何真实样本，
// 永远停留在"无证据"状态——只能靠探测来回摆动。
//
// 账本提供的是数据库里没有的信号：刚刚被选中过（无论成功还是失败）。失败的试调度
// 因此能立刻轮转给下一个候选，而不是让同一个坏账号反复占用探索名额。
type dispatchSelectionLedger struct {
	mu       sync.Mutex
	entries  map[string]time.Time
	recovery map[string]recoveryLedgerEntry
}

// recoveryLedgerEntry tracks the edge from a failed probe state to a ready
// probe state.  ProbeRecoveryReady is only probe evidence, so the transition
// creates one pending real-request trial before the account is treated as
// fully recovered by traffic.
type recoveryLedgerEntry struct {
	ready      bool
	pending    bool
	observedAt time.Time
}

func newDispatchSelectionLedger() *dispatchSelectionLedger {
	return &dispatchSelectionLedger{
		entries:  make(map[string]time.Time),
		recovery: make(map[string]recoveryLedgerEntry),
	}
}

func selectionLedgerKey(groupID, accountID string) string {
	return groupID + "\x00" + accountID
}

func (l *dispatchSelectionLedger) record(groupID, accountID string, now time.Time) {
	if l == nil || strings.TrimSpace(accountID) == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.entries[selectionLedgerKey(groupID, accountID)] = now
}

// observeRecovery records the current probe-recovery state for each candidate
// and returns accounts that just crossed false -> true and still need one real
// request. The returned map is a snapshot; callers may safely pass it to core
// selection without holding the ledger lock.
//
// A missing account is initialized without treating ordinary healthy accounts as
// a transition. After a process restart, the distinctive probation shape
// (fresh probe plus real-request failures) is still restored as a pending trial.
// Once an account has been observed as not ready, its first later ready
// observation also creates a pending trial.
func (l *dispatchSelectionLedger) observeRecovery(groupID string, candidates []core.ChannelCandidate, now time.Time) map[string]struct{} {
	if l == nil || len(candidates) == 0 {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.recovery == nil {
		l.recovery = make(map[string]recoveryLedgerEntry)
	}
	trials := make(map[string]struct{})
	for _, candidate := range candidates {
		accountID := strings.TrimSpace(candidate.AccountID)
		if accountID == "" {
			continue
		}
		key := selectionLedgerKey(groupID, accountID)
		entry, seen := l.recovery[key]
		if !seen && candidate.ProbeRecoveryReady && core.RequiresRealRequestProof(candidate) {
			// After a process restart the false side of the transition is not in
			// memory. Only restore a pending trial for the distinctive probation
			// shape (fresh probe + real-request failures), never for ordinary
			// healthy accounts.
			entry.pending = true
		}
		if seen && !entry.ready && candidate.ProbeRecoveryReady {
			entry.pending = true
		}
		entry.ready = candidate.ProbeRecoveryReady
		entry.observedAt = now
		l.recovery[key] = entry
		if entry.pending {
			trials[accountID] = struct{}{}
		}
	}
	if len(trials) == 0 {
		return nil
	}
	return trials
}

// consumeRecoveryTrial acknowledges that a pending recovery trial acquired a
// real lease. Lease failures must not call this method, leaving the pending
// trial available for a later selection attempt.
func (l *dispatchSelectionLedger) consumeRecoveryTrial(groupID, accountID string, now time.Time) bool {
	if l == nil {
		return false
	}
	accountID = strings.TrimSpace(accountID)
	if accountID == "" {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	key := selectionLedgerKey(groupID, accountID)
	entry, ok := l.recovery[key]
	if !ok || !entry.pending {
		return false
	}
	entry.pending = false
	entry.observedAt = now
	l.recovery[key] = entry
	return true
}

// seed 用外部来源（数据库恢复的决策历史）预热账本。
//
// 账本原本只活在进程里，重启后 entries 是空的，所有账号都退化成"从未被选中"，
// 语义上等价于等待了无限久；探索与金丝雀通道会把重启后的第一波流量过度倾斜给
// 无证据账号，看板上的"最近选中"解释也跟着断档。用决策日志恢复出来的真实选中
// 时刻预热，可以让"等了多久"在重启前后保持连续。
//
// 只接受比现有记录更新的时刻，重复预热不会把时间往回拨。
func (l *dispatchSelectionLedger) seed(selections map[string]time.Time) {
	if l == nil || len(selections) == 0 {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for key, selectedAt := range selections {
		if strings.TrimSpace(key) == "" || selectedAt.IsZero() {
			continue
		}
		if existing, ok := l.entries[key]; ok && existing.After(selectedAt) {
			continue
		}
		l.entries[key] = selectedAt
	}
}

// apply 把账本合并进候选快照。LastSelectedAgeMS 保持 nil 表示"本次进程启动以来
// 从未被选中"（或超过 selectionLedgerRetention 没被选中），语义上等价于等待了
// 无限久，因此探索轮转会给它最高优先级，调度侧也会把它判定为探索饥饿。
func (l *dispatchSelectionLedger) apply(groupID string, candidates []core.ChannelCandidate, now time.Time) {
	if l == nil || len(candidates) == 0 {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.pruneLocked(now)
	for index := range candidates {
		selectedAt, ok := l.entries[selectionLedgerKey(groupID, candidates[index].AccountID)]
		if !ok {
			continue
		}
		ageMS := now.Sub(selectedAt).Milliseconds()
		if ageMS < 0 {
			ageMS = 0
		}
		candidates[index].LastSelectedAgeMS = &ageMS
	}
}

func (l *dispatchSelectionLedger) pruneLocked(now time.Time) {
	for accountID, selectedAt := range l.entries {
		if now.Sub(selectedAt) > selectionLedgerRetention {
			delete(l.entries, accountID)
		}
	}
}
