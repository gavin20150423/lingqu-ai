//go:build unit

package admin

import (
	"database/sql"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pilot/engine"
)

func TestReleasePilotOwnershipRequiresPublishedMatchingRuntime(t *testing.T) {
	before, previous := expectedPilot.Load(), activePilot.Load()
	defer func() { expectedPilot.Store(before); activePilot.Store(previous) }()
	check := func(required, ready bool) {
		t.Helper()
		gotRequired, gotReady := PilotOwnershipStatus()
		if required != gotRequired || ready != gotReady {
			t.Fatalf("want %v,%v got %v,%v", required, ready, gotRequired, gotReady)
		}
	}
	activePilot.Store(nil)
	expectedPilot.Store(&pilotRequirements{})
	check(false, true)
	expectedPilot.Store(&pilotRequirements{background: true})
	check(true, false)
	l := &pilotLocal{instance: new(engine.Engine), background: true}
	activePilot.Store(&PilotAdmin{local: l})
	check(true, false)
	l.owner = new(sql.Conn)
	check(true, true)
	if PilotReleaseMode() != "background" {
		t.Fatal("unexpected release mode")
	}
	expectedPilot.Store(&pilotRequirements{dispatch: true, background: true})
	check(true, false)
	if PilotReleaseMode() != "dispatch+background" {
		t.Fatal("mode change not detected")
	}
	l.dispatch = true
	check(true, false)
	l.detach = func() {}
	check(true, true)
	activePilot.Store(nil)
	check(true, false)
}
