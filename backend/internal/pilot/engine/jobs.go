package engine

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pilot/config"
	httpapi "github.com/Wei-Shaw/sub2api/internal/pilot/http"
	"github.com/Wei-Shaw/sub2api/internal/pilot/probe"
	"github.com/Wei-Shaw/sub2api/internal/pilot/storage"
	pilotsync "github.com/Wei-Shaw/sub2api/internal/pilot/sync"
)

type probeTasks struct {
	server   *httpapi.Server
	store    *pilotsync.AdminStore
	accounts *storage.ProbeStore
	base     probe.Config
}

func newProbeTasks(db *sql.DB, legacy config.Config, store *pilotsync.AdminStore) *probeTasks {
	interval := seconds(legacy.ProbeDefaultIntervalSeconds, 15*time.Minute)
	return &probeTasks{
		store: store, accounts: storage.NewProbeStore(db, interval),
		base: probe.Config{
			DefaultProbeInterval:  interval,
			Timeout:               seconds(legacy.ProbeTimeoutSeconds, 30*time.Second),
			ImageTimeout:          probe.DefaultImageTimeout,
			MaxConcurrentAccounts: int(legacy.ProbeMaxConcurrentAccounts),
			Sub2APIBaseURL:        legacy.Sub2APIBaseURL,
			Sub2APIProbeSecret:    legacy.Sub2APIProbeSecret,
		},
	}
}

func (p *probeTasks) account(ctx context.Context, id string) (probe.Account, error) {
	accounts, err := p.accounts.ProbeAccounts(ctx)
	if err != nil {
		return probe.Account{}, errors.New("probe accounts unavailable")
	}
	for _, a := range accounts {
		if a.ID == id {
			return a, nil
		}
	}
	return probe.Account{}, errors.New("account not found or not testable")
}

func (p *probeTasks) worker(runtime httpapi.RuntimeConfigDTO) *probe.Worker {
	cfg := p.base
	cfg.Timeout = seconds(int64(runtime.ProbeTimeoutSeconds), cfg.Timeout)
	if runtime.ProbeMaxConcurrentAccounts > 0 {
		cfg.MaxConcurrentAccounts = runtime.ProbeMaxConcurrentAccounts
	}
	cfg.RetryCount = runtime.ProbeRetryCount
	return probe.NewWorker(cfg)
}

func (p *probeTasks) manual(ctx context.Context, id string) (httpapi.ManualProbeResultDTO, error) {
	account, err := p.account(ctx, id)
	if err != nil {
		return httpapi.ManualProbeResultDTO{}, err
	}
	cfg, err := p.store.GetRuntimeConfig(ctx)
	if err != nil {
		return httpapi.ManualProbeResultDTO{}, errors.New("probe config unavailable")
	}
	result := p.worker(cfg).RunAccount(ctx, account)
	if len(account.GroupIDs) > 0 {
		result.GroupID = account.GroupIDs[0]
	}
	if err = p.accounts.RecordProbeResult(ctx, result); err != nil {
		return httpapi.ManualProbeResultDTO{}, errors.New("probe record unavailable")
	}
	p.store.InvalidateAccountTimelines(result.AccountID)
	// The manual handler updates the in-memory health overlay after this return.
	return httpapi.ManualProbeResultDTO{
		AccountID: result.AccountID, GroupID: result.GroupID, Platform: string(result.Platform),
		Model: result.Model, Success: result.Success, StatusCode: result.StatusCode,
		ErrorType: string(result.ErrorType), ErrorMessage: result.ErrorMessage,
		LatencyMS: result.Latency.Milliseconds(), ProbedAt: result.ProbedAt.Format(time.RFC3339Nano),
	}, nil
}

// One network request can produce a database row per bound group. Feed the
// health overlay once per account on the first committed row instead of waiting
// for the slowest account to finish or multiplying error streaks across groups.
type probeObserver struct {
	recorder  probe.ResultRecorder
	observe   func(string, bool, int, string, string)
	delivered sync.Map
}

func (o *probeObserver) RecordProbeResult(ctx context.Context, result probe.Result) error {
	if err := o.recorder.RecordProbeResult(ctx, result); err != nil {
		return err
	}
	if _, seen := o.delivered.LoadOrStore(result.AccountID, struct{}{}); !seen {
		o.observe(result.AccountID, result.Success, result.StatusCode, string(result.ErrorType), result.ErrorMessage)
	}
	return nil
}

// Store one count per account even if the database needs several group rows.
type accountList []probe.Account

func (a accountList) ProbeAccounts(context.Context) ([]probe.Account, error) { return a, nil }

func (p *probeTasks) sweep(ctx context.Context, manual bool, run *TaskRun) error {
	cfg, err := p.store.GetRuntimeConfig(ctx)
	if err != nil || (!cfg.ProbeEnabled && !manual) {
		return err
	}
	accounts, err := p.accounts.ProbeAccounts(ctx)
	if err != nil {
		return err
	}
	observer := &probeObserver{recorder: p.accounts, observe: p.server.ObserveProbeResult}
	results, err := p.worker(cfg).RunAccountsWithIntervals(ctx, accountList(accounts), observer,
		seconds(int64(cfg.ProbeIntervalSeconds), p.base.DefaultProbeInterval),
		seconds(int64(cfg.ProbeImageIntervalSeconds), 20*time.Minute),
		seconds(int64(cfg.ProbeJitterSeconds), 0), manual)
	countProbes(run, accounts, results)
	return err
}

func countProbes(run *TaskRun, accounts []probe.Account, results []probe.Result) {
	pending := make(map[string]bool, len(accounts))
	for _, a := range accounts {
		pending[a.ID] = true
	}
	run.Checked = len(pending)
	for _, r := range results {
		if !pending[r.AccountID] {
			continue
		}
		delete(pending, r.AccountID)
		run.Attempted++
		if r.Success {
			run.Succeeded++
		} else {
			run.Failed++
		}
	}
	if run.Attempted == 0 {
		run.Message = "没有到期的可探测账号"
	} else if run.Failed > 0 {
		run.Message = "部分账号未通过连通性检查，请查看探测历史"
	}
}

func (t *taskCenter) execute(ctx context.Context, id string, manual bool, run *TaskRun) error {
	switch id {
	case "snapshot":
		err := t.engine.snapshot.Refresh(ctx)
		run.Checked, run.Attempted = 1, 1
		if err == nil {
			run.Succeeded = 1
			run.Message = fmt.Sprintf("已更新 %d 个分组的调度快照", t.engine.snapshot.Status().GroupCount)
		} else {
			run.Failed = 1
		}
		return err
	case "probe":
		return t.probes.sweep(ctx, manual, run)
	case "balance", "cost", "video":
		_, err := t.check(ctx, id, run)
		return err
	case "retention":
		cfg, err := t.store.GetRuntimeConfig(ctx)
		if err != nil {
			return err
		}
		run.Checked, run.Attempted = 1, 1
		stats, err := t.store.CleanupRetainedData(ctx, cfg.DataRetentionDays)
		if err == nil {
			run.Succeeded = 1
			run.Message = fmt.Sprintf("清理 %d 条调度记录、%d 条探测记录，保留最近 %d 天", stats.EventsDeleted, stats.ProbeRunsDeleted, cfg.DataRetentionDays)
		} else {
			run.Failed = 1
		}
		return err
	}
	return errors.New("unknown job")
}

func (t *taskCenter) check(ctx context.Context, id string, run *TaskRun) (httpapi.CheckResult, error) {
	if run.Manual && id == "balance" && t.engine.manualBalance != nil {
		ctx = httpapi.WithManualBalancePolicy(ctx, t.engine.manualBalance)
	}
	result, err := t.engine.server.RunCheck(ctx, id, run.BalanceID)
	run.Checked = result.Checked
	if id == "balance" {
		run.Attempted = len(result.Balances)
		for _, item := range result.Balances {
			if item.Skipped {
				run.Attempted--
			} else if item.Success {
				run.Succeeded++
			} else {
				run.Failed++
			}
		}
		if n := len(result.Balances) - run.Attempted; n > 0 {
			run.Message = fmt.Sprintf("成功 %d 项，失败 %d 项，跳过 %d 个未授权地址", run.Succeeded, run.Failed, n)
		}
	} else {
		stats := result.Review
		run.Attempted = stats.Observed
		run.Failed, run.Succeeded = stats.Failures, max(0, stats.Observed-stats.Failures)
		if err == nil && stats.Observed > 0 {
			run.Message = fmt.Sprintf("新增 %d 条待确认报价，未自动改价", stats.Added)
		}
	}
	return result, err
}
