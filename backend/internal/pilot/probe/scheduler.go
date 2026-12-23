package probe

import (
	"context"
	"log"
	"sync"
	"time"
)

type GroupProvider interface {
	ProbeGroups(ctx context.Context) ([]GroupConfig, error)
}

type GroupRunner interface {
	RunProbeGroup(ctx context.Context, group GroupConfig, manual bool) error
}

type GroupRunnerFunc func(ctx context.Context, group GroupConfig, manual bool) error

func (f GroupRunnerFunc) RunProbeGroup(ctx context.Context, group GroupConfig, manual bool) error {
	return f(ctx, group, manual)
}

type Ticker interface {
	C() <-chan time.Time
	Stop()
}

type SchedulerConfig struct {
	Enabled             bool
	EnabledFunc         func(context.Context) bool
	TickInterval        time.Duration
	MaxConcurrentGroups int
	NewTicker           func(time.Duration) Ticker
	Logger              *log.Logger
}

type Scheduler struct {
	cfg      SchedulerConfig
	provider GroupProvider
	runner   GroupRunner
}

func NewScheduler(cfg SchedulerConfig, provider GroupProvider, runner GroupRunner) *Scheduler {
	if cfg.TickInterval <= 0 {
		cfg.TickInterval = time.Minute
	}
	if cfg.NewTicker == nil {
		cfg.NewTicker = func(interval time.Duration) Ticker {
			return realTicker{Ticker: time.NewTicker(interval)}
		}
	}
	if cfg.MaxConcurrentGroups <= 0 {
		cfg.MaxConcurrentGroups = 8
	}
	return &Scheduler{cfg: cfg, provider: provider, runner: runner}
}

func (s *Scheduler) Run(ctx context.Context) error {
	ticker := s.cfg.NewTicker(s.cfg.TickInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C():
			if err := s.RunOnce(ctx, false); err != nil && s.cfg.Logger != nil {
				s.cfg.Logger.Printf("probe scheduler tick: %v", err)
			}
		}
	}
}

func (s *Scheduler) RunOnce(ctx context.Context, manual bool) error {
	if !s.enabled(ctx) {
		return nil
	}
	groups, err := s.provider.ProbeGroups(ctx)
	if err != nil {
		return err
	}
	sem := make(chan struct{}, s.cfg.MaxConcurrentGroups)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var firstErr error
	for _, group := range groups {
		select {
		case <-ctx.Done():
			wg.Wait()
			return nil
		case sem <- struct{}{}:
		}
		wg.Add(1)
		go func(group GroupConfig) {
			defer wg.Done()
			defer func() { <-sem }()
			if err := s.runner.RunProbeGroup(ctx, group, manual); err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
			}
		}(group)
	}
	wg.Wait()
	return firstErr
}

func (s *Scheduler) enabled(ctx context.Context) bool {
	if s.cfg.EnabledFunc != nil {
		return s.cfg.EnabledFunc(ctx)
	}
	return s.cfg.Enabled
}

type realTicker struct {
	*time.Ticker
}

func (t realTicker) C() <-chan time.Time {
	return t.Ticker.C
}
