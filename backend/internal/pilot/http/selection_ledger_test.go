package httpapi

import (
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pilot/core"
)

func ledgerCandidate(id string) core.ChannelCandidate {
	return core.ChannelCandidate{AccountID: id, Name: id, Enabled: true, HealthStatus: core.HealthHealthy}
}

func TestSelectionLedgerAppliesOnlyToSelectedAccounts(t *testing.T) {
	ledger := newDispatchSelectionLedger()
	now := time.Now()
	ledger.record("group-a", "selected", now.Add(-2*time.Minute))
	ledger.record("group-a", "", now)

	candidates := []core.ChannelCandidate{ledgerCandidate("selected"), ledgerCandidate("never-selected")}
	ledger.apply("group-a", candidates, now)

	if candidates[0].LastSelectedAgeMS == nil {
		t.Fatal("selected account should carry its wait age")
	}
	if age := *candidates[0].LastSelectedAgeMS; age != 120_000 {
		t.Fatalf("age = %d, want 120000", age)
	}
	if candidates[1].LastSelectedAgeMS != nil {
		t.Fatalf("unselected account must stay nil (never selected), got %d", *candidates[1].LastSelectedAgeMS)
	}
}

// TestSelectionLedgerRetentionCoversExplorationStarvation 守住一条曾经真实存在的
// 口径冲突：保留期短于调度侧的探索饥饿阈值（core 里当前是 10 分钟）时，记录会先
// 被剪掉、LastSelectedAgeMS 退化成 nil，调度侧把 nil 当作"饥饿"直接走加速档，
// 于是饥饿阈值在运行中永远观察不到，自适应退化成"永远走快档"。
func TestSelectionLedgerRetentionCoversExplorationStarvation(t *testing.T) {
	const coreStarvationWait = 10 * time.Minute
	if selectionLedgerRetention < coreStarvationWait {
		t.Fatalf("retention = %s, must cover the core starvation threshold %s", selectionLedgerRetention, coreStarvationWait)
	}

	now := time.Now()
	ledger := newDispatchSelectionLedger()
	// 刚过饥饿阈值、但仍在保留期内的账号，年龄必须是真实值而不是 nil。
	ledger.record("group-a", "starved", now.Add(-(coreStarvationWait + time.Minute)))
	ledger.record("group-a", "expired", now.Add(-(selectionLedgerRetention + time.Minute)))

	candidates := []core.ChannelCandidate{ledgerCandidate("starved"), ledgerCandidate("expired")}
	ledger.apply("group-a", candidates, now)

	if candidates[0].LastSelectedAgeMS == nil {
		t.Fatal("account waiting past the starvation threshold must still report a real age")
	}
	if age := *candidates[0].LastSelectedAgeMS; age < coreStarvationWait.Milliseconds() {
		t.Fatalf("age = %d, want >= %d", age, coreStarvationWait.Milliseconds())
	}
	// 超出保留期的记录退化为 nil：调度侧按"等待无限久"处理，这是有意的。
	if candidates[1].LastSelectedAgeMS != nil {
		t.Fatalf("expired record must degrade to nil, got %d", *candidates[1].LastSelectedAgeMS)
	}
}

func TestSelectionLedgerIsolatedByGroup(t *testing.T) {
	ledger := newDispatchSelectionLedger()
	now := time.Now()
	ledger.record("group-a", "shared", now.Add(-time.Minute))
	candidates := []core.ChannelCandidate{ledgerCandidate("shared")}
	ledger.apply("group-b", candidates, now)
	if candidates[0].LastSelectedAgeMS != nil {
		t.Fatalf("selection from another group leaked into ledger: %v", *candidates[0].LastSelectedAgeMS)
	}
}

func TestSelectionLedgerRecoveryTrialOnFalseToTrue(t *testing.T) {
	ledger := newDispatchSelectionLedger()
	now := time.Now()
	account := ledgerCandidate("recovering")

	if trials := ledger.observeRecovery("group-a", []core.ChannelCandidate{account}, now); len(trials) != 0 {
		t.Fatalf("initial observation must not create a recovery trial: %v", trials)
	}
	account.ProbeRecoveryReady = true
	trials := ledger.observeRecovery("group-a", []core.ChannelCandidate{account}, now.Add(time.Second))
	if _, ok := trials[account.AccountID]; !ok {
		t.Fatalf("false -> true transition must create a recovery trial: %v", trials)
	}
	// Pending remains visible until the caller confirms a successful lease.
	trials = ledger.observeRecovery("group-a", []core.ChannelCandidate{account}, now.Add(2*time.Second))
	if _, ok := trials[account.AccountID]; !ok {
		t.Fatal("pending recovery trial must remain available before lease acknowledgement")
	}
	if !ledger.consumeRecoveryTrial("group-a", account.AccountID, now.Add(3*time.Second)) {
		t.Fatal("expected pending recovery trial to be consumed")
	}
	if trials = ledger.observeRecovery("group-a", []core.ChannelCandidate{account}, now.Add(4*time.Second)); len(trials) != 0 {
		t.Fatalf("consumed recovery trial must not repeat: %v", trials)
	}
}

func TestSelectionLedgerRestoresRecoveryTrialAfterRestart(t *testing.T) {
	ledger := newDispatchSelectionLedger()
	now := time.Now()
	account := ledgerCandidate("recovering-after-restart")
	account.ProbeRecoveryReady = true
	account.Metrics5m = core.WindowMetrics{Requests: 3, Failures: 3}

	trials := ledger.observeRecovery("group-a", []core.ChannelCandidate{account}, now)
	if _, ok := trials[account.AccountID]; !ok {
		t.Fatalf("probation account seen after restart must receive a recovery trial: %v", trials)
	}
	if !ledger.consumeRecoveryTrial("group-a", account.AccountID, now.Add(time.Second)) {
		t.Fatal("restored recovery trial should be consumable after a successful lease")
	}
	if trials = ledger.observeRecovery("group-a", []core.ChannelCandidate{account}, now.Add(2*time.Second)); len(trials) != 0 {
		t.Fatalf("restored recovery trial must be one-shot, got %v", trials)
	}
}

func TestSelectionLedgerRecoveryTrialLeaseFailureKeepsPending(t *testing.T) {
	ledger := newDispatchSelectionLedger()
	now := time.Now()
	account := ledgerCandidate("recovering")
	ledger.observeRecovery("group-a", []core.ChannelCandidate{account}, now)
	account.ProbeRecoveryReady = true
	ledger.observeRecovery("group-a", []core.ChannelCandidate{account}, now.Add(time.Second))

	if ledger.consumeRecoveryTrial("group-a", "other-account", now.Add(2*time.Second)) {
		t.Fatal("an unrelated account must not consume the pending trial")
	}
	trials := ledger.observeRecovery("group-a", []core.ChannelCandidate{account}, now.Add(2*time.Second))
	if _, ok := trials[account.AccountID]; !ok {
		t.Fatal("pending trial must survive a lease failure")
	}
}

func TestSelectionLedgerRecoveryTrialIsolatedByGroup(t *testing.T) {
	ledger := newDispatchSelectionLedger()
	now := time.Now()
	account := ledgerCandidate("recovering")
	ledger.observeRecovery("group-a", []core.ChannelCandidate{account}, now)
	account.ProbeRecoveryReady = true
	ledger.observeRecovery("group-a", []core.ChannelCandidate{account}, now.Add(time.Second))

	trials := ledger.observeRecovery("group-b", []core.ChannelCandidate{account}, now.Add(2*time.Second))
	if len(trials) != 0 {
		t.Fatalf("recovery state leaked across groups: %v", trials)
	}
}
