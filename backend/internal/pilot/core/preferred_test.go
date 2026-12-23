package core

import "testing"

// 优先账号（软锁）语义：
//   - 候选通过全部硬性门槛且 DispatchFailureStreak==0 → 直选（Reason=preferred_account）
//   - 刚真实失败过（DispatchFailureStreak>0）→ 让位给正常调度（不直选）
//   - 被调用方排除 / 不健康 → 不在 filtered，同样让位
//   - forced（死锁）与 preferred 并存时 forced 优先
func candidatesForPreferred() []ChannelCandidate {
	return []ChannelCandidate{
		{AccountID: "regular-a", Platform: "anthropic", GroupIDs: []string{"g"}, Enabled: true, ManualPriority: 100},
		{AccountID: "preferred", Platform: "anthropic", GroupIDs: []string{"g"}, Enabled: true, ManualPriority: 1},
		{AccountID: "regular-b", Platform: "anthropic", GroupIDs: []string{"g"}, Enabled: true, ManualPriority: 50},
	}
}

func runSelectPreferred(t *testing.T, req SelectRequest) SelectResult {
	t.Helper()
	details := &SelectDetails{SkippedByReason: map[string]int{}}
	req.Candidates = candidatesForPreferred()
	req.Platform = "anthropic"
	req.GroupID = "g"
	result := SelectChannel(req)
	t.Cleanup(func() {})
	_ = details
	return result
}

func TestPreferredAccountDirectSelect(t *testing.T) {
	result := runSelectPreferred(t, SelectRequest{Policy: SelectPolicy{PreferredAccountID: "preferred"}})
	if result.Decision != DecisionSelected || result.AccountID != "preferred" {
		t.Fatalf("期望直选 preferred，实际 = %+v", result)
	}
	if result.Reason != ReasonPreferredAccount {
		t.Fatalf("Reason = %q, want %q", result.Reason, ReasonPreferredAccount)
	}
	// 手动优先级只有 1（最低），直选必须无视打分
}

func TestPreferredAccountYieldsAfterFailure(t *testing.T) {
	// 让位场景：preferred 带 DispatchFailureStreak>0
	details := &SelectDetails{SkippedByReason: map[string]int{}}
	candidates := candidatesForPreferred()
	for i := range candidates {
		if candidates[i].AccountID == "preferred" {
			candidates[i].DispatchFailureStreak = 1
		}
	}
	req := SelectRequest{Platform: "anthropic", GroupID: "g", Policy: SelectPolicy{PreferredAccountID: "preferred"}, Candidates: candidates}
	result := SelectChannel(req)
	_ = details
	if result.AccountID == "preferred" {
		t.Fatalf("刚失败的 preferred 不应被直选，实际 = %+v", result)
	}
	if result.Decision != DecisionSelected {
		t.Fatalf("让位后应正常选出别的账号，实际 = %+v", result)
	}
}

func TestPreferredAccountYieldsWhenExcluded(t *testing.T) {
	excluded := map[string]struct{}{"preferred": {}}
	req := SelectRequest{
		Policy:             SelectPolicy{PreferredAccountID: "preferred"},
		ExcludedAccountIDs: excluded,
	}
	result := runSelectPreferred(t, req)
	if result.AccountID == "preferred" {
		t.Fatalf("被调用方排除的 preferred 不应被直选")
	}
	if result.Decision != DecisionSelected {
		t.Fatalf("排除后应正常选出别的账号，实际 = %+v", result)
	}
}

func TestForcedWinsOverPreferred(t *testing.T) {
	req := SelectRequest{Policy: SelectPolicy{ForcedAccountID: "regular-b", PreferredAccountID: "preferred"}}
	result := runSelectPreferred(t, req)
	if result.AccountID != "regular-b" || result.Reason != ReasonForcedAccount {
		t.Fatalf("forced 应优先于 preferred，实际 = %+v", result)
	}
}

func TestNoPreferredMeansNormalScheduling(t *testing.T) {
	result := runSelectPreferred(t, SelectRequest{})
	if result.Decision != DecisionSelected || result.Reason == ReasonPreferredAccount {
		t.Fatalf("未设置 preferred 时不应出现 preferred_account 决策，实际 = %+v", result)
	}
}
