package probe

import (
	"fmt"
	"testing"
	"time"
)

func TestSelectProbeModelChoosesCheapestAvailableCandidate(t *testing.T) {
	account := Account{
		ID:              "acct-openai",
		Platform:        PlatformOpenAI,
		AvailableModels: []string{"gpt-4.1-mini", "gpt-4.1-nano", "gpt-4o-mini"},
	}
	cfg := Config{
		ModelCosts: map[string]float64{
			"gpt-4.1-mini": 0.40,
			"gpt-4.1-nano": 0.10,
			"gpt-4o-mini":  0.15,
		},
	}

	model, ok := SelectProbeModel(account, cfg)

	if !ok {
		t.Fatal("expected a model")
	}
	if model != "gpt-4.1-nano" {
		t.Fatalf("model = %q, want gpt-4.1-nano", model)
	}
}

func TestSelectProbeModelDefaultsOpenAIToGPT54Mini(t *testing.T) {
	account := Account{
		ID:       "acct-openai",
		Platform: PlatformOpenAI,
	}

	model, ok := SelectProbeModel(account, Config{})

	if !ok {
		t.Fatal("expected a model")
	}
	if model != "gpt-5.4-mini" {
		t.Fatalf("model = %q, want gpt-5.4-mini", model)
	}
}

func TestSelectProbeModelUsesCheapestAvailableClaudeHaiku(t *testing.T) {
	account := Account{
		ID:              "acct-claude",
		Platform:        PlatformAnthropic,
		AvailableModels: []string{"claude-3-sonnet-20240229", "claude-3-haiku-20240307"},
	}
	cfg := Config{
		ModelCosts: map[string]float64{
			"claude-3-sonnet-20240229": 3.0,
			"claude-3-haiku-20240307":  0.25,
		},
	}

	model, ok := SelectProbeModel(account, cfg)

	if !ok {
		t.Fatal("expected a model")
	}
	if model != "claude-3-haiku-20240307" {
		t.Fatalf("model = %q, want claude-3-haiku-20240307", model)
	}
}

func TestSelectProbeModelHonorsOverrideWhenAvailable(t *testing.T) {
	account := Account{
		ID:                 "acct-override",
		Platform:           PlatformOpenAI,
		AvailableModels:    []string{"gpt-4.1-nano", "custom-probe"},
		ProbeModelOverride: "custom-probe",
	}

	model, ok := SelectProbeModel(account, Config{})

	if !ok {
		t.Fatal("expected a model")
	}
	if model != "custom-probe" {
		t.Fatalf("model = %q, want custom-probe", model)
	}
}

func TestNormalizeProbeModelConvertsClaudeDisplayNames(t *testing.T) {
	cases := map[string]string{
		"Claude Sonnet 4.6": "claude-sonnet-4-6",
		"Claude-Sonnet-4.6": "claude-sonnet-4-6",
		"claude_sonnet_4_6": "claude-sonnet-4-6",
		"claude-sonnet-4-6": "claude-sonnet-4-6",
		"gpt-5.4-mini":      "gpt-5.4-mini",
	}
	for input, want := range cases {
		platform := PlatformAnthropic
		if input == "gpt-5.4-mini" {
			platform = PlatformOpenAI
		}
		if got := NormalizeProbeModel(platform, input); got != want {
			t.Fatalf("NormalizeProbeModel(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestShouldProbeUsesAccountIntervalAndManualBypassesInterval(t *testing.T) {
	now := time.Date(2026, 6, 13, 10, 0, 0, 0, time.UTC)
	account := Account{
		ID:            "acct",
		ProbeInterval: 10 * time.Minute,
		LastProbedAt:  now.Add(-5 * time.Minute),
	}

	if ShouldProbe(now, account, GroupConfig{ProbeInterval: time.Hour}, false) {
		t.Fatal("expected scheduled probe to wait for account interval")
	}
	if !ShouldProbe(now, account, GroupConfig{ProbeInterval: time.Hour}, true) {
		t.Fatal("expected manual probe to bypass interval")
	}
}

func TestShouldProbeAllowsSmallSchedulerDriftAtIntervalBoundary(t *testing.T) {
	now := time.Date(2026, 6, 17, 13, 53, 14, 0, time.UTC)
	account := Account{
		ID:           "acct",
		LastProbedAt: now.Add(-60*time.Second + 3*time.Second),
	}

	if !ShouldProbe(now, account, GroupConfig{ProbeInterval: time.Minute}, false) {
		t.Fatal("expected scheduled probe to tolerate small drift at interval boundary")
	}

	account.LastProbedAt = now.Add(-54 * time.Second)
	if ShouldProbe(now, account, GroupConfig{ProbeInterval: time.Minute}, false) {
		t.Fatal("expected scheduled probe to wait when still meaningfully before interval")
	}
}

func TestShouldProbeWithJitterStaggersByAccount(t *testing.T) {
	now := time.Date(2026, 6, 17, 13, 53, 14, 0, time.UTC)
	accountID := ""
	jitter := time.Duration(0)
	for i := 0; i < 100; i++ {
		id := fmt.Sprintf("acct-stable-jitter-%d", i)
		candidate := stableProbeJitter(id, 30*time.Second)
		if candidate > 5*time.Second {
			accountID = id
			jitter = candidate
			break
		}
	}
	if accountID == "" {
		t.Fatal("test account should have a stable jitter above scheduler tolerance")
	}
	account := Account{ID: accountID, LastProbedAt: now.Add(-time.Minute)}

	if ShouldProbeWithJitter(now, account, GroupConfig{ProbeInterval: time.Minute}, 30*time.Second, false) {
		t.Fatal("expected jitter to delay probe beyond the base interval")
	}

	if !ShouldProbeWithJitter(now.Add(jitter), account, GroupConfig{ProbeInterval: time.Minute}, 30*time.Second, false) {
		t.Fatal("expected probe after stable jitter has elapsed")
	}
}
