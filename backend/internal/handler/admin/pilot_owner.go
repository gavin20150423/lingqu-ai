package admin

import (
	"net/http"
	"sync/atomic"

	"github.com/Wei-Shaw/sub2api/internal/config"
)

type pilotRequirements struct{ dispatch, background bool }

var expectedPilot atomic.Pointer[pilotRequirements]

// NewPilotStarter retains the startup settings for reacquisition after a
// rollback. Only the supervisor may acquire the advisory lock or retry it.
func NewPilotStarter(host *config.Config, router http.Handler) func() func() {
	cfg, token, ok := readPilotSettings()
	expectedPilot.Store(&pilotRequirements{cfg.Embedded && cfg.GatewayDispatch, cfg.Embedded && cfg.Background})
	return func() func() { return startLocalPilot(host, router, cfg, token, ok) }
}

// PilotReleaseMode distinguishes dispatch from background ownership without
// exposing tokens or connection details to the release controller.
func PilotReleaseMode() string {
	required := expectedPilot.Load()
	switch {
	case required == nil:
		return "none"
	case required.dispatch && required.background:
		return "dispatch+background"
	case required.dispatch:
		return "dispatch"
	case required.background:
		return "background"
	default:
		return "none"
	}
}

// PilotOwnershipStatus checks the supervisor's published instance. Publication
// occurs after acquiring the advisory lock and installing dispatch, and is
// withdrawn before either is released. A preview has no ownership requirement.
func PilotOwnershipStatus() (required, ready bool) {
	expected := expectedPilot.Load()
	if expected == nil || (!expected.dispatch && !expected.background) {
		return false, true
	}
	p := activePilot.Load()
	if p == nil || p.local == nil {
		return true, false
	}
	l := p.local
	return true, l.owner != nil && l.instance != nil && l.dispatch == expected.dispatch && l.background == expected.background && (!l.dispatch || l.detach != nil)
}
