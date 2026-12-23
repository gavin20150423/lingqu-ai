package core

import "testing"

// TestClientTypeMatches 锁住客户端类型分流的语义矩阵：
// 请求未声明 → 全通过；账号未打标签 → 全通过；其余要求完全相等。
func TestClientTypeMatches(t *testing.T) {
	cases := []struct {
		name        string
		requestType string
		accountType string
		want        bool
	}{
		{"请求未声明_账号不限", ClientTypeAny, ClientTypeAny, true},
		{"请求未声明_仅CC", ClientTypeAny, ClientTypeClaudeCode, true},
		{"请求未声明_仅普通", ClientTypeAny, ClientTypeNormal, true},
		{"CC请求_账号不限", ClientTypeClaudeCode, ClientTypeAny, true},
		{"CC请求_仅CC", ClientTypeClaudeCode, ClientTypeClaudeCode, true},
		{"CC请求_仅普通", ClientTypeClaudeCode, ClientTypeNormal, false},
		{"普通请求_账号不限", ClientTypeNormal, ClientTypeAny, true},
		{"普通请求_仅CC", ClientTypeNormal, ClientTypeClaudeCode, false},
		{"普通请求_仅普通", ClientTypeNormal, ClientTypeNormal, true},
		{"未知取值_不匹配", "weird", ClientTypeClaudeCode, false},
		{"未知取值_账号不限仍通过", "weird", ClientTypeAny, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ClientTypeMatches(tc.requestType, tc.accountType); got != tc.want {
				t.Fatalf("ClientTypeMatches(%q, %q) = %v, want %v", tc.requestType, tc.accountType, got, tc.want)
			}
		})
	}
}

// TestFilterHardEligibleCandidatesClientType 验证过滤入口真的按标签剔除了
// 不匹配的候选，且跳过原因会被记录为 client_type_mismatch（便于看板排查）。
func TestFilterHardEligibleCandidatesClientType(t *testing.T) {
	candidates := []ChannelCandidate{
		{AccountID: "untagged", Platform: "anthropic", GroupIDs: []string{"g"}, Enabled: true},
		{AccountID: "cc-only", Platform: "anthropic", GroupIDs: []string{"g"}, Enabled: true, ClientType: ClientTypeClaudeCode},
		{AccountID: "normal-only", Platform: "anthropic", GroupIDs: []string{"g"}, Enabled: true, ClientType: ClientTypeNormal},
	}
	run := func(req SelectRequest) ([]ChannelCandidate, map[string]int) {
		details := &SelectDetails{SkippedByReason: map[string]int{}}
		req.Candidates = candidates
		return filterHardEligibleCandidates(req, details), details.SkippedByReason
	}

	got, skipped := run(SelectRequest{Platform: "anthropic", GroupID: "g", ClientType: ClientTypeClaudeCode})
	if len(got) != 2 || got[0].AccountID != "untagged" || got[1].AccountID != "cc-only" {
		t.Fatalf("CC 请求候选 = %v", accountIDs(got))
	}
	if skipped["client_type_mismatch"] != 1 {
		t.Fatalf("应恰好剔除 1 个 client_type_mismatch，实际 = %v", skipped)
	}

	got, _ = run(SelectRequest{Platform: "anthropic", GroupID: "g", ClientType: ClientTypeNormal})
	if len(got) != 2 || got[0].AccountID != "untagged" || got[1].AccountID != "normal-only" {
		t.Fatalf("普通请求候选 = %v", accountIDs(got))
	}

	got, _ = run(SelectRequest{Platform: "anthropic", GroupID: "g"})
	if len(got) != 3 {
		t.Fatalf("未声明类型应全通过，实际 = %v", accountIDs(got))
	}
}

func accountIDs(candidates []ChannelCandidate) []string {
	ids := make([]string, 0, len(candidates))
	for _, c := range candidates {
		ids = append(ids, c.AccountID)
	}
	return ids
}
