package probe

import (
	"context"
	"log"
	"time"
)

type AccountRunner interface {
	RunProbeAccounts(ctx context.Context, manual bool) error
}

type AccountRunnerFunc func(ctx context.Context, manual bool) error

func (f AccountRunnerFunc) RunProbeAccounts(ctx context.Context, manual bool) error {
	return f(ctx, manual)
}

type AccountSchedulerConfig struct {
	EnabledFunc  func(context.Context) bool
	TickInterval time.Duration
	NewTicker    func(time.Duration) Ticker
	Logger       *log.Logger
}

type AccountScheduler struct {
	cfg    AccountSchedulerConfig
	runner AccountRunner
}

func NewAccountScheduler(cfg AccountSchedulerConfig, runner AccountRunner) *AccountScheduler {
	if cfg.TickInterval <= 0 {
		cfg.TickInterval = time.Minute
	}
	if cfg.NewTicker == nil {
		cfg.NewTicker = func(interval time.Duration) Ticker {
			return realTicker{Ticker: time.NewTicker(interval)}
		}
	}
	return &AccountScheduler{cfg: cfg, runner: runner}
}

func (s *AccountScheduler) Run(ctx context.Context) error {
	ticker := s.cfg.NewTicker(s.cfg.TickInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C():
			if err := s.RunOnce(ctx, false); err != nil && s.cfg.Logger != nil {
				s.cfg.Logger.Printf("probe account scheduler tick: %v", err)
			}
		}
	}
}

func (s *AccountScheduler) RunOnce(ctx context.Context, manual bool) error {
	if s.cfg.EnabledFunc != nil && !s.cfg.EnabledFunc(ctx) {
		return nil
	}
	return s.runner.RunProbeAccounts(ctx, manual)
}
