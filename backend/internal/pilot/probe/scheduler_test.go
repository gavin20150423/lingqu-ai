package probe

import (
	"context"
	"sync"
	"testing"
	"time"
)

func TestSchedulerDisabledDoesNotRunProviderOrRunner(t *testing.T) {
	provider := &schedulerProvider{groups: []GroupConfig{{ID: "group-a"}}}
	runner := &schedulerRunner{}

	scheduler := NewScheduler(SchedulerConfig{Enabled: false}, provider, runner)
	err := scheduler.RunOnce(context.Background(), false)

	if err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if provider.calls != 0 || len(runner.calls) != 0 {
		t.Fatalf("disabled scheduler provider calls = %d runner calls = %d, want 0", provider.calls, len(runner.calls))
	}
}

func TestSchedulerDisabledByRuntimeCallbackDoesNotRunProviderOrRunner(t *testing.T) {
	provider := &schedulerProvider{groups: []GroupConfig{{ID: "group-a"}}}
	runner := &schedulerRunner{}
	scheduler := NewScheduler(SchedulerConfig{
		EnabledFunc: func(context.Context) bool { return false },
	}, provider, runner)

	if err := scheduler.RunOnce(context.Background(), false); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if provider.calls != 0 || len(runner.calls) != 0 {
		t.Fatalf("runtime disabled scheduler provider calls = %d runner calls = %d, want 0", provider.calls, len(runner.calls))
	}
}

func TestSchedulerRunOnceRunsEveryEnabledGroupAsScheduled(t *testing.T) {
	provider := &schedulerProvider{groups: []GroupConfig{
		{ID: "group-a", ProbeInterval: 5 * time.Minute},
		{ID: "group-b", ProbeInterval: 10 * time.Minute},
	}}
	runner := &schedulerRunner{}

	scheduler := NewScheduler(SchedulerConfig{Enabled: true}, provider, runner)
	err := scheduler.RunOnce(context.Background(), false)

	if err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if provider.calls != 1 {
		t.Fatalf("provider calls = %d, want 1", provider.calls)
	}
	if len(runner.calls) != 2 {
		t.Fatalf("runner calls = %d, want 2", len(runner.calls))
	}
	callsByGroup := runner.callsByGroup()
	if callsByGroup["group-a"].manual || callsByGroup["group-b"].manual || len(callsByGroup) != 2 {
		t.Fatalf("calls = %+v, want group-a and group-b scheduled", runner.calls)
	}
}

func TestSchedulerRunOnceCanTriggerManualProbe(t *testing.T) {
	provider := &schedulerProvider{groups: []GroupConfig{{ID: "group-a"}}}
	runner := &schedulerRunner{}

	scheduler := NewScheduler(SchedulerConfig{Enabled: true}, provider, runner)
	err := scheduler.RunOnce(context.Background(), true)

	if err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if len(runner.calls) != 1 || !runner.calls[0].manual {
		t.Fatalf("runner calls = %+v, want one manual call", runner.calls)
	}
}

func TestSchedulerRunOnceUsesRuntimeCallbackWhenEnabled(t *testing.T) {
	provider := &schedulerProvider{groups: []GroupConfig{{ID: "group-a"}}}
	runner := &schedulerRunner{}
	scheduler := NewScheduler(SchedulerConfig{
		EnabledFunc: func(context.Context) bool { return true },
	}, provider, runner)

	if err := scheduler.RunOnce(context.Background(), false); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if provider.calls != 1 || len(runner.calls) != 1 {
		t.Fatalf("provider calls=%d runner calls=%d, want 1/1", provider.calls, len(runner.calls))
	}
}

func TestSchedulerRunOnceRunsGroupsConcurrentlyWithinLimit(t *testing.T) {
	provider := &schedulerProvider{groups: []GroupConfig{
		{ID: "group-a"},
		{ID: "group-b"},
		{ID: "group-c"},
	}}
	runner := &blockingSchedulerRunner{
		started: make(chan string, 3),
		release: make(chan struct{}),
	}
	scheduler := NewScheduler(SchedulerConfig{
		Enabled:             true,
		MaxConcurrentGroups: 2,
	}, provider, runner)

	done := make(chan error, 1)
	go func() {
		done <- scheduler.RunOnce(context.Background(), false)
	}()

	first := waitForStartedGroup(t, runner.started)
	second := waitForStartedGroup(t, runner.started)
	if first == second {
		t.Fatalf("same group started twice: %s", first)
	}
	if got := len(runner.started); got != 0 {
		t.Fatalf("third group started before concurrency slot released, buffered starts=%d", got)
	}
	close(runner.release)
	if err := <-done; err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if runner.callsCount() != 3 {
		t.Fatalf("runner calls = %d, want 3", runner.callsCount())
	}
}

func TestNewSchedulerDefaultsToBoundedGroupConcurrency(t *testing.T) {
	scheduler := NewScheduler(SchedulerConfig{Enabled: true}, &schedulerProvider{}, &schedulerRunner{})

	if scheduler.cfg.MaxConcurrentGroups != 8 {
		t.Fatalf("MaxConcurrentGroups = %d, want default 8", scheduler.cfg.MaxConcurrentGroups)
	}
}

func TestSchedulerLoopRunsOnTicksAndStopsOnContextCancel(t *testing.T) {
	ticks := make(chan time.Time)
	provider := &schedulerProvider{groups: []GroupConfig{{ID: "group-a"}}}
	runner := &schedulerRunner{}
	scheduler := NewScheduler(SchedulerConfig{
		Enabled:      true,
		TickInterval: time.Minute,
		NewTicker: func(time.Duration) Ticker {
			return channelTicker{ticks: ticks}
		},
	}, provider, runner)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- scheduler.Run(ctx)
	}()

	ticks <- time.Now()
	waitForCalls(t, runner, 1)
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Run: %v", err)
	}
}

type schedulerProvider struct {
	calls  int
	groups []GroupConfig
}

func (p *schedulerProvider) ProbeGroups(context.Context) ([]GroupConfig, error) {
	p.calls++
	return p.groups, nil
}

type schedulerRunner struct {
	mu    sync.Mutex
	calls []schedulerRunCall
}

type schedulerRunCall struct {
	group  GroupConfig
	manual bool
}

func (r *schedulerRunner) RunProbeGroup(_ context.Context, group GroupConfig, manual bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, schedulerRunCall{group: group, manual: manual})
	return nil
}

func (r *schedulerRunner) callsByGroup() map[string]schedulerRunCall {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(map[string]schedulerRunCall, len(r.calls))
	for _, call := range r.calls {
		out[call.group.ID] = call
	}
	return out
}

type blockingSchedulerRunner struct {
	mu      sync.Mutex
	calls   int
	started chan string
	release chan struct{}
}

func (r *blockingSchedulerRunner) RunProbeGroup(_ context.Context, group GroupConfig, _ bool) error {
	r.mu.Lock()
	r.calls++
	r.mu.Unlock()
	r.started <- group.ID
	<-r.release
	return nil
}

func (r *blockingSchedulerRunner) callsCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.calls
}

type channelTicker struct {
	ticks <-chan time.Time
}

func (t channelTicker) C() <-chan time.Time { return t.ticks }
func (t channelTicker) Stop()               {}

func waitForCalls(t *testing.T, runner *schedulerRunner, want int) {
	t.Helper()
	deadline := time.After(time.Second)
	for {
		runner.mu.Lock()
		got := len(runner.calls)
		runner.mu.Unlock()
		if got >= want {
			return
		}
		select {
		case <-deadline:
			t.Fatalf("runner calls = %d, want %d", len(runner.calls), want)
		default:
			time.Sleep(time.Millisecond)
		}
	}
}

func waitForStartedGroup(t *testing.T, started <-chan string) string {
	t.Helper()
	select {
	case groupID := <-started:
		return groupID
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for concurrent group start")
		return ""
	}
}
