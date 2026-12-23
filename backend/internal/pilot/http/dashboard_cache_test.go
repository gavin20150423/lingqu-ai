package httpapi

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type blockingDashboardStore struct {
	AdminStore
	calls   atomic.Int32
	release chan struct{}
}

func (s *blockingDashboardStore) DashboardData(ctx context.Context) (DashboardDataDTO, error) {
	s.calls.Add(1)
	select {
	case <-s.release:
		return DashboardDataDTO{Providers: []string{"openai"}}, nil
	case <-ctx.Done():
		return DashboardDataDTO{}, ctx.Err()
	}
}

func TestDashboardCacheCoalescesColdConcurrentLoads(t *testing.T) {
	cache := newDashboardCache(time.Minute)
	store := &blockingDashboardStore{release: make(chan struct{})}
	const callers = 5

	var wg sync.WaitGroup
	wg.Add(callers)
	errs := make(chan error, callers)
	for i := 0; i < callers; i++ {
		go func() {
			defer wg.Done()
			data, err := cache.get(context.Background(), store)
			if err == nil && len(data.Providers) != 1 {
				t.Errorf("providers = %v", data.Providers)
			}
			errs <- err
		}()
	}

	deadline := time.Now().Add(time.Second)
	for store.calls.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	close(store.release)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if calls := store.calls.Load(); calls != 1 {
		t.Fatalf("DashboardData calls = %d, want 1", calls)
	}
}

type staleDashboardStore struct {
	AdminStore
	failed atomic.Bool
}

func (s *staleDashboardStore) DashboardData(context.Context) (DashboardDataDTO, error) {
	if s.failed.Load() {
		return DashboardDataDTO{}, errors.New("refresh failed")
	}
	return DashboardDataDTO{Channels: []DashboardChannelDTO{{Enabled: true, Schedulable: true, DispatchHealthGrade: "healthy", DispatchHealthText: "健康正常", Status: "healthy"}}}, nil
}

func TestDashboardCacheMarksHealthUnknownAfterRefreshFailure(t *testing.T) {
	cache := newDashboardCache(time.Minute)
	store := &staleDashboardStore{}

	if _, err := cache.get(context.Background(), store); err != nil {
		t.Fatal(err)
	}
	store.failed.Store(true)
	cache.refresh(store)
	data, err := cache.get(context.Background(), store)
	if err != nil {
		t.Fatal(err)
	}
	if !data.HealthDataStale {
		t.Fatal("expected stale health marker after failed refresh")
	}
	if got := data.Channels[0].DispatchHealthGrade; got != "unknown" {
		t.Fatalf("health grade = %q, want unknown", got)
	}
}
