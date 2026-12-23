package httpapi

import (
	"net/http"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pilot/core"
)

func TestDispatchHealthOverlayIgnoresContentPolicy403(t *testing.T) {
	overlay := newDispatchHealthOverlay()
	if tracked := overlay.markFailure("acct-policy", http.StatusForbidden, core.ErrClientError, "content_policy_error", "Request blocked by upstream content policy"); tracked {
		t.Fatal("content policy refusal must not be tracked as account health failure")
	}
	candidate := baseOverlayCandidate("acct-policy")
	overlay.apply([]core.ChannelCandidate{candidate})
	if candidate.HealthStatus == core.HealthSuspect {
		t.Fatal("content policy refusal changed account health")
	}
}

func TestDispatchHealthOverlayMarksFailureBeforeSnapshotRefresh(t *testing.T) {
	overlay := newDispatchHealthOverlay()
	if !overlay.markFailure("acct-rate", http.StatusTooManyRequests, core.ErrRateLimited, "", "rate limited") {
		t.Fatal("rate-limit failure should be tracked")
	}
	candidates := []core.ChannelCandidate{baseOverlayCandidate("acct-rate")}
	overlay.apply(candidates)
	if candidates[0].HealthStatus != core.HealthSuspect {
		t.Fatalf("health status=%q, want suspect", candidates[0].HealthStatus)
	}
	if candidates[0].CooldownUntilMS != nil {
		t.Fatalf("failure overlay must not create a dispatch cooldown: %v", candidates[0].CooldownUntilMS)
	}
	overlay.markSuccess("acct-rate")
	candidates = []core.ChannelCandidate{baseOverlayCandidate("acct-rate")}
	overlay.apply(candidates)
	if candidates[0].HealthStatus != core.HealthSuspect {
		t.Fatalf("one late success must not clear a newer failure: %+v", candidates[0])
	}
	overlay.markSuccess("acct-rate")
	candidates = []core.ChannelCandidate{baseOverlayCandidate("acct-rate")}
	overlay.apply(candidates)
	if candidates[0].HealthStatus == core.HealthSuspect || candidates[0].CooldownUntilMS != nil {
		t.Fatalf("two consecutive successes did not clear overlay: %+v", candidates[0])
	}
}

func TestDispatchHealthOverlayNewerFailureOverridesStaleProbeRecovery(t *testing.T) {
	overlay := newDispatchHealthOverlay()
	if !overlay.markFailure("acct-stale-probe", http.StatusGatewayTimeout, core.ErrTimeout, "", "upstream timeout") {
		t.Fatal("timeout should be tracked")
	}
	candidate := baseOverlayCandidate("acct-stale-probe")
	candidate.ProbeRecoveryReady = true // snapshot predates the dispatch failure
	candidates := []core.ChannelCandidate{candidate}
	overlay.apply(candidates)
	if candidates[0].ProbeRecoveryReady {
		t.Fatal("stale probe recovery overrode a newer dispatch failure")
	}
	if candidates[0].DispatchFailureStreak != 1 || candidates[0].HealthStatus != core.HealthSuspect {
		t.Fatalf("newer failure overlay was not applied: %+v", candidates[0])
	}
}

func TestDispatchHealthOverlaySuccessfulProbeClearsFailure(t *testing.T) {
	overlay := newDispatchHealthOverlay()
	overlay.markFailure("acct-probe-recovery", http.StatusBadGateway, core.ErrOverloaded, "", "overloaded")
	overlay.markProbeSuccess("acct-probe-recovery")
	candidates := []core.ChannelCandidate{baseOverlayCandidate("acct-probe-recovery")}
	overlay.apply(candidates)
	if candidates[0].DispatchFailureStreak != 0 || candidates[0].HealthStatus == core.HealthSuspect {
		t.Fatalf("successful probe did not clear failure overlay: %+v", candidates[0])
	}
}

func TestDispatchHealthOverlayProbeSuccessDoesNotClearDispatchFailure(t *testing.T) {
	overlay := newDispatchHealthOverlay()
	if !overlay.markDispatchFailure("acct-real-failure", http.StatusBadGateway, core.ErrServerError, "", "upstream unavailable") {
		t.Fatal("dispatch failure should be tracked")
	}
	overlay.markProbeSuccess("acct-real-failure")
	candidates := []core.ChannelCandidate{baseOverlayCandidate("acct-real-failure")}
	overlay.apply(candidates)
	if candidates[0].HealthStatus != core.HealthSuspect || candidates[0].DispatchFailureStreak != 1 {
		t.Fatalf("probe success incorrectly cleared dispatch failure: %+v", candidates[0])
	}
	overlay.markSuccess("acct-real-failure")
	overlay.apply(candidates)
	if candidates[0].HealthStatus != core.HealthSuspect {
		t.Fatal("one real success should not clear the failure overlay")
	}
	overlay.markSuccess("acct-real-failure")
	candidates = []core.ChannelCandidate{baseOverlayCandidate("acct-real-failure")}
	overlay.apply(candidates)
	if candidates[0].HealthStatus == core.HealthSuspect {
		t.Fatalf("two real successes did not clear dispatch failure: %+v", candidates[0])
	}
}

func TestDispatchHealthOverlayLateProbeRefreshesExpiredTrialWindow(t *testing.T) {
	overlay := newDispatchHealthOverlay()
	if !overlay.markDispatchFailure("acct-late-probe", http.StatusBadGateway, core.ErrServerError, "", "upstream unavailable") {
		t.Fatal("dispatch failure should be tracked")
	}

	// Simulate the asynchronous persistence window expiring before the probe
	// result arrives. A successful probe must still open one immediate trial.
	overlay.mu.Lock()
	entry := overlay.entries["acct-late-probe"]
	entry.until = time.Now().Add(-time.Second)
	overlay.entries["acct-late-probe"] = entry
	overlay.mu.Unlock()

	overlay.markProbeSuccess("acct-late-probe")
	candidates := []core.ChannelCandidate{baseOverlayCandidate("acct-late-probe")}
	overlay.apply(candidates)
	if candidates[0].HealthStatus != core.HealthSuspect || !candidates[0].ProbeRecoveryReady {
		t.Fatalf("late probe did not reopen an immediate trial: %+v", candidates[0])
	}
}

func TestDispatchHealthOverlayLateProbeAfterApplyKeepsRecoveryTrial(t *testing.T) {
	overlay := newDispatchHealthOverlay()
	if !overlay.markDispatchFailure("acct-late-probe-after-apply", http.StatusBadGateway, core.ErrServerError, "", "upstream unavailable") {
		t.Fatal("dispatch failure should be tracked")
	}

	// The normal request path calls apply, which removes an entry after the
	// persistence grace period. The asynchronous probe may complete after that
	// cleanup, so exercise the actual ordering instead of calling the probe hook
	// while the expired entry is still present.
	overlay.mu.Lock()
	entry := overlay.entries["acct-late-probe-after-apply"]
	entry.until = time.Now().Add(-time.Second)
	overlay.entries["acct-late-probe-after-apply"] = entry
	overlay.mu.Unlock()
	overlay.apply([]core.ChannelCandidate{baseOverlayCandidate("acct-late-probe-after-apply")})

	overlay.markProbeSuccess("acct-late-probe-after-apply")
	candidates := []core.ChannelCandidate{baseOverlayCandidate("acct-late-probe-after-apply")}
	overlay.apply(candidates)
	if candidates[0].HealthStatus != core.HealthSuspect || !candidates[0].ProbeRecoveryReady {
		t.Fatalf("late probe after apply did not reopen an immediate trial: %+v", candidates[0])
	}
}

func TestDispatchHealthOverlayTracksRepeatedFailureStreak(t *testing.T) {
	overlay := newDispatchHealthOverlay()
	if !overlay.markFailure("acct-repeat", http.StatusBadGateway, core.ErrServerError, "", "upstream unavailable") {
		t.Fatal("server failure should be tracked")
	}
	candidates := []core.ChannelCandidate{baseOverlayCandidate("acct-repeat")}
	overlay.apply(candidates)
	if candidates[0].DispatchFailureStreak != 1 {
		t.Fatalf("failure streak=%d, want 1", candidates[0].DispatchFailureStreak)
	}
	if grade := core.GradeCandidateHealth(core.SelectRequest{MaxAcceptableTTFTMS: 2500}, candidates[0]); grade == core.CandidateHealthUnhealthy {
		t.Fatalf("grade=%q, want a single overlay failure to only degrade the account", grade)
	}
	if !overlay.markFailure("acct-repeat", http.StatusBadGateway, core.ErrServerError, "", "upstream unavailable") {
		t.Fatal("second server failure should be tracked")
	}
	repeated := []core.ChannelCandidate{baseOverlayCandidate("acct-repeat")}
	overlay.apply(repeated)
	if repeated[0].DispatchFailureStreak != 2 {
		t.Fatalf("failure streak=%d, want 2", repeated[0].DispatchFailureStreak)
	}
	if grade := core.GradeCandidateHealth(core.SelectRequest{MaxAcceptableTTFTMS: 2500}, repeated[0]); grade != core.CandidateHealthUnhealthy {
		t.Fatalf("grade=%q, want unhealthy once the overlay streak reaches the quarantine threshold", grade)
	}
}

func baseOverlayCandidate(id string) core.ChannelCandidate {
	return core.ChannelCandidate{
		AccountID:             id,
		Platform:              "openai",
		GroupIDs:              []string{"speed"},
		Enabled:               true,
		HealthStatus:          core.HealthHealthy,
		MaxConcurrency:        1,
		CostCNYPerOfficialUSD: floatPtr(0.08),
	}
}
