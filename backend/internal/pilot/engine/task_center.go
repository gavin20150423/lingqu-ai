package engine

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	httpapi "github.com/Wei-Shaw/sub2api/internal/pilot/http"
	pilotsync "github.com/Wei-Shaw/sub2api/internal/pilot/sync"
	"github.com/Wei-Shaw/sub2api/internal/release"
)

// Counters describe work units (accounts or individual quotes), not HTTP
// round trips. A failed notification or write may fail a run after successful reads.
type TaskRun struct {
	StartedAt  int64  `json:"started_at"`
	FinishedAt int64  `json:"finished_at"`
	Status     string `json:"status"`
	Checked    int    `json:"checked"`
	Attempted  int    `json:"attempted"`
	Succeeded  int    `json:"succeeded"`
	Failed     int    `json:"failed"`
	Skipped    int    `json:"skipped"`
	Message    string `json:"message"`
	Manual     bool   `json:"manual"`
	BalanceID  int64  `json:"balance_account_id,omitempty"`
}

type Task struct {
	ID              string `json:"id"`
	Label           string `json:"label"`
	Description     string `json:"description"`
	Enabled         bool   `json:"enabled"`
	Available       bool   `json:"available"`
	Running         bool   `json:"running"`
	Reason          string `json:"reason"`
	IntervalMinutes int    `json:"interval_minutes"`
	IntervalSeconds int    `json:"interval_seconds"`
	CanRun          bool   `json:"can_run"`
	CanToggle       bool   `json:"can_toggle"`
	CanEditInterval bool   `json:"can_edit_interval"`
	MinMinutes      int    `json:"min_minutes"`
	MaxMinutes      int    `json:"max_minutes"`
	dueAt           int64
	NextAt          int64     `json:"next_at"`
	Last            *TaskRun  `json:"last,omitempty"`
	History         []TaskRun `json:"history"`
	Href            string    `json:"href,omitempty"`
}

type taskStore interface {
	TaskSchedule(context.Context, string) (pilotsync.TaskSchedule, error)
	SaveTaskSchedule(context.Context, string, pilotsync.TaskSchedule) error
	LoadTaskHistory(context.Context, string, any) error
	SaveTaskHistory(context.Context, string, any) error
	RecordBackgroundTaskStatus(context.Context, string, bool, string, int64) error
}

type job struct {
	def                      Task
	mu                       sync.Mutex
	running, loaded, unsaved bool
	history                  []TaskRun
	nextTick                 time.Time
	tick                     time.Duration
}

type taskCenter struct {
	engine  *Engine
	store   *pilotsync.AdminStore
	records taskStore
	probes  *probeTasks
	reviews sync.Mutex
	jobs    []*job
	runner  func(context.Context, string, bool, *TaskRun) error
}

func newJobs(cfg Config) []*job {
	snapshot := seconds(cfg.Legacy.SnapshotRefreshSeconds, 8*time.Second)
	scan := seconds(cfg.Legacy.ProbeTickSeconds, time.Minute)
	jobs := []*job{
		{def: Task{ID: "snapshot", Label: "调度快照", Description: "从数据库更新内存快照，保留本次启动后的记录。", IntervalSeconds: int(snapshot / time.Second), Enabled: true, Available: true, CanRun: true}, tick: snapshot},
		{def: Task{ID: "probe", Label: "账号健康探测", Description: "按账号检查连通性，异常账号加速复查。图像探测沿用独立间隔。", MaxMinutes: 1440}, tick: scan},
		{def: Task{ID: "balance", Label: "上游余额同步", Description: "查询启用的余额账号，按原设置提醒低余额。"}},
		{def: Task{ID: "cost", Label: "采购成本检查", Description: "比对上游采购价，变更提交价格中心确认。"}},
		{def: Task{ID: "video", Label: "视频报价检查", Description: "比对已配置的视频规格，确认后才改价。"}},
		{def: Task{ID: "retention", Label: "过期记录清理", Description: "按保留天数清理调度事件与探测记录。", MinMinutes: 60}},
	}
	for _, j := range jobs {
		d := &j.def
		if j.tick == 0 {
			j.tick = time.Minute
		}
		j.nextTick = time.Now().Add(j.tick)
		if d.ID == "snapshot" {
			j.loaded = true
			continue
		}
		if d.MaxMinutes == 0 {
			d.MaxMinutes = 10080
		}
		if d.MinMinutes == 0 {
			d.MinMinutes = 1
		}
		switch {
		case cfg.Isolated:
			d.Reason = "隔离预览不执行此任务"
		case !cfg.Background:
			d.Reason = "内置后台任务未开启"
		case d.ID == "retention" && !cfg.Retention:
			d.Reason = "环境未允许清理数据"
		default:
			d.Available = true
		}
		d.CanRun = d.Available && (cfg.ManualChecks || d.ID == "retention")
		// Manual upstream checks and automatic jobs have separate permissions.
		d.CanToggle = cfg.Isolated || cfg.Background || cfg.ManualChecks || d.ID == "retention"
		if d.ID == "probe" && cfg.Isolated {
			d.CanToggle = false
		}
		d.CanEditInterval = d.CanToggle
	}
	return jobs
}

func (e *Engine) startTasks(cfg Config, store *pilotsync.AdminStore, probes *probeTasks) {
	t := &taskCenter{engine: e, store: store, records: store, probes: probes, jobs: newJobs(cfg)}
	t.runner = t.execute
	e.tasks = t
	for _, j := range t.jobs {
		if !j.def.Available {
			continue
		}
		e.spawn(func(ctx context.Context) error {
			ticker := time.NewTicker(j.tick)
			defer ticker.Stop()
			// Preserve legacy startup behavior; account probes, price scans and
			// balances wait for their first tick.
			if j.def.ID == "retention" {
				t.schedule(ctx, j)
			}
			for {
				select {
				case <-ctx.Done():
					return nil
				case at := <-ticker.C:
					j.mu.Lock()
					j.nextTick = at.Add(j.tick)
					j.mu.Unlock()
					t.schedule(ctx, j)
				}
			}
		})
	}
}

func (t *taskCenter) schedule(ctx context.Context, j *job) {
	read, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if err := t.launch(read, j, false); err != nil && ctx.Err() == nil && !errors.Is(err, ErrTaskBusy) {
		log.Printf("pilot: cannot schedule %s, check task settings and history", j.def.ID)
	}
}

func (t *taskCenter) lookup(id string) *job {
	for _, j := range t.jobs {
		if j.def.ID == id {
			return j
		}
	}
	return nil
}

const historyLimit = 30

// Call with this job locked. Loading history is lazy so a diagnostics outage
// does not prevent startup or block the gateway snapshot worker.
func (t *taskCenter) view(ctx context.Context, j *job) (Task, error) {
	d := j.def
	d.Running = j.running
	if !j.loaded {
		var history []TaskRun
		if err := t.records.LoadTaskHistory(ctx, d.ID, &history); err != nil {
			if !errors.Is(err, pilotsync.ErrTaskHistoryCorrupt) {
				return d, err
			}
			history = nil
			j.unsaved = true
			log.Printf("pilot: ignoring invalid %s history", d.ID)
		}
		j.history = history[:min(len(history), historyLimit)]
		j.loaded = true
	}
	d.History = append([]TaskRun{}, j.history...)
	if len(d.History) > 0 {
		d.Last = &d.History[0]
	}
	if j.unsaved {
		d.Reason = "历史记录读取或保存失败，暂时仅展示内存记录"
	}
	if d.ID == "snapshot" {
		d.NextAt = j.nextTick.Unix()
		return d, nil
	}
	cfg, err := t.records.TaskSchedule(ctx, d.ID)
	if err != nil {
		return d, err
	}
	d.Enabled = cfg.Enabled
	// A check for one supplier belongs in history, but is not a batch run.
	var previous int64
	for _, last := range d.History {
		if last.BalanceID != 0 {
			continue
		}
		if last.Status != "failed" {
			previous = last.StartedAt
		} else if cfg.Last <= last.FinishedAt {
			cfg.Last = 0
		}
		break
	}
	d.IntervalSeconds = cfg.Seconds
	d.IntervalMinutes = cfg.Seconds / 60
	if d.Available && d.Enabled {
		d.NextAt = j.nextTick.Unix()
		if d.ID != "probe" {
			d.dueAt = max(previous, cfg.Last) + int64(cfg.Seconds)
			d.NextAt = max(d.NextAt, d.dueAt)
		}
	}
	return d, nil
}

func (e *Engine) taskContext(parent context.Context) (context.Context, func()) {
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	stop := context.AfterFunc(e.ctx, cancel)
	return ctx, func() { stop(); cancel() }
}

func (e *Engine) Tasks(ctx context.Context) []Task {
	if !e.enter() {
		return nil
	}
	defer e.active.RUnlock()
	ctx, stop := e.taskContext(ctx)
	defer stop()
	out := make([]Task, 0, len(e.tasks.jobs))
	for _, j := range e.tasks.jobs {
		j.mu.Lock()
		d, err := e.tasks.view(ctx, j)
		j.mu.Unlock()
		if err != nil {
			d.Available, d.CanRun, d.CanToggle, d.CanEditInterval = false, false, false, false
			d.Reason = "任务配置或历史读取失败"
		}
		out = append(out, d)
	}
	return out
}

var (
	ErrTaskBusy     = errors.New("job is running")
	ErrTaskInvalid  = errors.New("invalid task or interval")
	ErrTaskDisabled = errors.New("job unavailable")
)

func (e *Engine) ConfigureTask(ctx context.Context, id string, enabled *bool, minutes *int) error {
	if !e.enter() {
		return context.Canceled
	}
	defer e.active.RUnlock()
	ctx, stop := e.taskContext(ctx)
	defer stop()
	j := e.tasks.lookup(id)
	if j == nil || (minutes == nil && enabled == nil) {
		return ErrTaskInvalid
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.running {
		return ErrTaskBusy
	}
	d := j.def
	if (enabled != nil && !d.CanToggle) || (minutes != nil && !d.CanEditInterval) {
		return ErrTaskDisabled
	}
	cfg, err := e.tasks.records.TaskSchedule(ctx, id)
	if err != nil {
		return err
	}
	if minutes != nil {
		if *minutes < d.MinMinutes || *minutes > d.MaxMinutes {
			return ErrTaskInvalid
		}
		cfg.Seconds = *minutes * 60
	}
	if enabled != nil {
		cfg.Enabled = *enabled
	}
	return e.tasks.records.SaveTaskSchedule(ctx, id, cfg)
}

func (e *Engine) RunTask(ctx context.Context, id string) error {
	if !e.enter() {
		return context.Canceled
	}
	defer e.active.RUnlock()
	ctx, stop := e.taskContext(ctx)
	defer stop()
	j := e.tasks.lookup(id)
	if j == nil {
		return ErrTaskInvalid
	}
	return e.tasks.launch(ctx, j, true)
}

func (t *taskCenter) launch(ctx context.Context, j *job, manual bool) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.running {
		return ErrTaskBusy
	}
	if !j.def.Available || manual && !j.def.CanRun {
		return ErrTaskDisabled
	}
	d, err := t.view(ctx, j)
	if err != nil {
		return err
	}
	if !manual {
		if !d.Enabled {
			return nil
		}
		if d.dueAt > time.Now().Unix() {
			return nil
		}
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = t.engine.ctx.Err(); err != nil {
		return err
	}
	// Keep read-only dispatch snapshots fresh while the listener still accepts
	// requests. Paid checks and mutations must finish before owner handoff.
	tracked := j.def.ID != "snapshot"
	if tracked && !release.ProcessTasks.Begin() {
		if manual {
			return ErrTaskBusy
		}
		return nil
	}
	j.running = true
	t.engine.workers.Go(func() {
		if tracked {
			defer release.ProcessTasks.Done()
		}
		t.perform(j, manual)
	})
	return nil
}

func (t *taskCenter) perform(j *job, manual bool) {
	id := j.def.ID
	if id == "cost" || id == "video" {
		t.reviews.Lock()
		defer t.reviews.Unlock()
	}
	run := TaskRun{StartedAt: time.Now().Unix(), Manual: manual}
	ctx, cancel := context.WithTimeout(t.engine.ctx, 30*time.Minute)
	defer cancel()
	var err error
	func() {
		defer func() {
			if recover() != nil {
				err = errors.New("worker interrupted")
			}
		}()
		if err = ctx.Err(); err == nil {
			err = t.runner(ctx, id, manual, &run)
		}
	}()
	if err == nil {
		err = ctx.Err()
	}
	t.complete(j, run, err)
}

// Called synchronously under Engine.Handler's lifecycle guard. Permission to
// check an upstream is independent of whether periodic workers are enabled.
func (e *Engine) manualCheck(ctx context.Context, id string, balanceID int64) (result httpapi.CheckResult, err error) {
	t := e.tasks
	j := t.lookup(id)
	if j == nil || (id != "cost" && id != "video" && id != "balance") {
		return result, ErrTaskInvalid
	}
	if id == "cost" || id == "video" {
		if !t.reviews.TryLock() {
			return result, httpapi.ErrCheckBusy
		}
		defer t.reviews.Unlock()
	}
	j.mu.Lock()
	if j.running {
		j.mu.Unlock()
		return result, httpapi.ErrCheckBusy
	}
	if _, err := t.view(ctx, j); err != nil {
		j.mu.Unlock()
		return result, err
	}
	j.running = true
	j.mu.Unlock()
	run := TaskRun{StartedAt: time.Now().Unix(), Manual: true, BalanceID: balanceID}
	defer func() {
		if recover() != nil {
			err = errors.New("worker interrupted")
		}
		if err == nil {
			err = ctx.Err()
		}
		t.complete(j, run, err)
	}()
	return t.check(ctx, id, &run)
}

func (t *taskCenter) complete(j *job, run TaskRun, err error) {
	id := j.def.ID
	run.finish(err)
	if run.BalanceID > 0 {
		run.Message = fmt.Sprintf("上游 #%d · %s", run.BalanceID, run.Message)
	}
	write, stop := context.WithTimeout(context.WithoutCancel(t.engine.ctx), 5*time.Second)
	defer stop()
	j.mu.Lock()
	defer j.mu.Unlock()
	defer func() { j.running = false }()
	j.history = prependRun(j.history, run)
	if id == "snapshot" {
		return
	}
	j.unsaved = t.records.SaveTaskHistory(write, id, j.history) != nil
	if j.unsaved {
		log.Printf("pilot: %s history could not be saved", id)
	}
	// Keep old diagnostics accurate. A no-op is not evidence of recovery.
	legacy := map[string]string{"cost": "cost_sync", "probe": "probe", "balance": "balance_sync"}[id]
	if legacy != "" && run.Status != "skipped" && run.BalanceID == 0 {
		if err := t.records.RecordBackgroundTaskStatus(write, legacy, run.Status == "success", run.Message, run.StartedAt); err != nil {
			log.Printf("pilot: %s diagnostic update failed", id)
		}
	}
}

func prependRun(history []TaskRun, run TaskRun) []TaskRun {
	// Don't let idle minute ticks evict real attempts from the history.
	if len(history) > 0 && run.Status == "skipped" && history[0].Status == "skipped" && !run.Manual && !history[0].Manual {
		history = history[1:]
	}
	return append([]TaskRun{run}, history[:min(len(history), historyLimit-1)]...)
}

func (r *TaskRun) finish(err error) {
	r.FinishedAt = time.Now().Unix()
	r.Skipped = max(0, r.Checked-r.Attempted)
	switch {
	case err != nil:
		r.Status = "failed"
		if r.Succeeded > 0 {
			r.Status = "partial"
		}
		r.Message = "任务未完整执行，请检查数据读取、上游和记录写入"
		if errors.Is(err, context.Canceled) {
			r.Message = "任务已中断"
		}
		if errors.Is(err, context.DeadlineExceeded) {
			r.Message = "任务执行超时"
		}
	case r.Attempted == 0:
		r.Status = "skipped"
		if r.Message == "" {
			r.Message = "没有可执行的对象"
		}
	case r.Failed > 0:
		r.Status = "failed"
		if r.Succeeded > 0 {
			r.Status = "partial"
		}
		if r.Message == "" {
			r.Message = fmt.Sprintf("%d 项未完成，请检查账号配置及上游状态", r.Failed)
		}
	default:
		r.Status = "success"
		if r.Message == "" {
			r.Message = "执行完成"
		}
	}
}
