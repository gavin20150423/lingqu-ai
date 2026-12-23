package httpapi

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pilot/core"
)

type orderedDecisionStore struct {
	first, release, independent chan struct{}
	applied, violation          atomic.Bool
}

func (*orderedDecisionStore) LoadDispatchDecisions(context.Context, time.Time, int) ([]DashboardDecisionDTO, error) {
	return nil, nil
}
func (s *orderedDecisionStore) SaveDispatchDecision(ctx context.Context, d DashboardDecisionDTO) error {
	if d.RequestID == "another" {
		close(s.independent)
		return nil
	}
	close(s.first)
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-s.release:
		s.applied.Store(true)
		return nil
	}
}
func (s *orderedDecisionStore) UpdateDispatchDecisionOutcome(context.Context, string, string, string, int, time.Time) error {
	if !s.applied.Load() {
		s.violation.Store(true)
	}
	return nil
}

func TestEmbeddedDecisionWriteOrder(t *testing.T) {
	store := &orderedDecisionStore{first: make(chan struct{}), release: make(chan struct{}), independent: make(chan struct{})}
	l := newDecisionLog(20, store)
	record := func(id string) {
		l.record(selectRequest{RequestID: id}, "1", "", core.SelectResult{Decision: core.DecisionSelected, AccountID: "4"}, nil, nil, dispatchRetryPolicy{}, 1)
	}
	record("one")
	<-store.first
	l.recordOutcome("one", "4", "success", 1)
	record("another")
	select {
	case <-store.independent:
	case <-time.After(time.Second):
		t.Error("unrelated request blocked by first write")
	}
	close(store.release)
	l.writes.Wait()
	if store.violation.Load() || len(l.pending) != 0 || l.diagnostics().PersistFailures != 0 {
		t.Fatal("outcome overtook select or write was not drained")
	}
}

func TestDashboardCacheIndependentReaders(t *testing.T) {
	c := newDashboardCache(time.Minute)
	store := &staleDashboardStore{}
	r, err := c.get(context.Background(), store)
	if err != nil {
		t.Fatal(err)
	}
	r.Channels[0].IsDispatching = true
	next, err := c.get(context.Background(), store)
	if err != nil || next.Channels[0].IsDispatching {
		t.Fatal("reader mutated cached dispatch state")
	}
	store.failed.Store(true)
	c.refresh(store)
	if next.Channels[0].DispatchHealthGrade != "healthy" {
		t.Fatal("reader mutated by asynchronous refresh")
	}
	c.invalidate()
	c.store(next, 0)
	if c.hasData {
		t.Fatal("outdated refresh resurrected invalid data")
	}
}
