package engine

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	httpapi "github.com/Wei-Shaw/sub2api/internal/pilot/http"
	"github.com/Wei-Shaw/sub2api/internal/pilot/probe"
	pilotsync "github.com/Wei-Shaw/sub2api/internal/pilot/sync"
	"github.com/stretchr/testify/require"
)

type jobMemory struct {
	configs map[string]pilotsync.TaskSchedule
	rows    map[string][]byte
}

func taskByID(t *testing.T, e *Engine, id string) Task {
	t.Helper()
	for _, task := range e.Tasks(context.Background()) {
		if task.ID == id {
			return task
		}
	}
	t.Fatalf("task %s not found", id)
	return Task{}
}

func TestPilotTaskFailureDoesNotDeferRetryForADay(t *testing.T) {
	ctx := context.Background()
	now := time.Now().Unix()
	m := &jobMemory{configs: map[string]pilotsync.TaskSchedule{
		"cost": {Enabled: true, Seconds: 86400, Last: now},
	}, rows: map[string][]byte{}}
	require.NoError(t, m.SaveTaskHistory(ctx, "cost", []TaskRun{{StartedAt: now, FinishedAt: now, Status: "failed"}}))
	e := testJobs(t, Config{Background: true}, m)
	task := taskByID(t, e, "cost")
	require.True(t, task.CanToggle)
	require.False(t, task.CanRun)
	require.LessOrEqual(t, task.NextAt, now+61)
	off := false
	require.NoError(t, e.ConfigureTask(ctx, "cost", &off, nil))
	require.False(t, m.configs["cost"].Enabled)
}

func (m *jobMemory) TaskSchedule(_ context.Context, id string) (pilotsync.TaskSchedule, error) {
	return m.configs[id], nil
}

func (m *jobMemory) SaveTaskSchedule(_ context.Context, id string, c pilotsync.TaskSchedule) error {
	m.configs[id] = c
	return nil
}
func (m *jobMemory) SaveTaskHistory(_ context.Context, id string, h any) error {
	b, err := json.Marshal(h)
	m.rows[id] = b
	return err
}
func (m *jobMemory) LoadTaskHistory(_ context.Context, id string, h any) error {
	if b := m.rows[id]; len(b) > 0 {
		return json.Unmarshal(b, h)
	}
	return nil
}
func (m *jobMemory) RecordBackgroundTaskStatus(context.Context, string, bool, string, int64) error {
	return nil
}

func testJobs(t *testing.T, cfg Config, m *jobMemory) *Engine {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	e := &Engine{ctx: ctx, cancel: cancel, server: httpapi.NewServer(httpapi.ServerConfig{})}
	e.tasks = &taskCenter{engine: e, records: m, jobs: newJobs(cfg)}
	t.Cleanup(e.Close)
	return e
}

func TestPilotTasksIsolationAndRetiredPatrol(t *testing.T) {
	m := &jobMemory{configs: map[string]pilotsync.TaskSchedule{}, rows: map[string][]byte{}}
	cfg := Config{Isolated: true, Background: true, ManualChecks: true, Retention: true}
	e := testJobs(t, cfg, m)
	ctx := context.Background()
	require.Len(t, e.Tasks(ctx), 6)
	for _, task := range e.Tasks(ctx) {
		if task.ID == "snapshot" {
			require.True(t, task.CanRun)
			require.False(t, task.CanToggle)
			continue
		}
		require.False(t, task.Available)
		require.False(t, task.CanRun)
		require.ErrorIs(t, e.RunTask(ctx, task.ID), ErrTaskDisabled)
	}
	on := true
	period := 1
	require.ErrorIs(t, e.ConfigureTask(ctx, "probe", &on, nil), ErrTaskDisabled)
	require.ErrorIs(t, e.ConfigureTask(ctx, "subscriptions", nil, &period), ErrTaskInvalid)
	require.ErrorIs(t, e.RunTask(ctx, "subscriptions"), ErrTaskInvalid)
	require.ErrorIs(t, e.ConfigureTask(ctx, "retention", nil, &period), ErrTaskInvalid)
	require.ErrorIs(t, e.RunTask(ctx, "candy"), ErrTaskInvalid)
	require.ErrorIs(t, e.RunTask(ctx, "pelican"), ErrTaskInvalid)
	require.Empty(t, m.rows)
}

func TestPilotTaskClaimsHistoryAndSchedule(t *testing.T) {
	ctx := context.Background()
	m := &jobMemory{configs: map[string]pilotsync.TaskSchedule{
		"cost": {Enabled: true, Seconds: 120}, "video": {Enabled: false, Seconds: 60},
	}, rows: map[string][]byte{}}
	cfg := Config{Background: true, ManualChecks: true}
	e := testJobs(t, cfg, m)
	in := make(chan struct{}, 1)
	release := make(chan struct{})
	e.tasks.runner = func(ctx context.Context, id string, manual bool, r *TaskRun) error {
		select {
		case in <- struct{}{}:
		case <-ctx.Done():
			return ctx.Err()
		}
		select {
		case <-release:
		case <-ctx.Done():
			return ctx.Err()
		}
		r.Checked, r.Attempted, r.Succeeded, r.Failed = 6, 3, 2, 1
		return nil
	}
	period := 90
	require.NoError(t, e.ConfigureTask(ctx, "video", nil, &period))
	require.Equal(t, 5400, m.configs["video"].Seconds)
	require.False(t, m.configs["video"].Enabled)
	require.Equal(t, 120, m.configs["cost"].Seconds)
	require.NoError(t, e.tasks.launch(ctx, e.tasks.lookup("video"), false))
	require.Empty(t, in)
	require.NoError(t, e.RunTask(ctx, "cost"))
	select {
	case <-in:
	case <-time.After(time.Second):
		t.Fatal("runner never started")
	}
	require.ErrorIs(t, e.RunTask(ctx, "cost"), ErrTaskBusy)
	require.ErrorIs(t, e.ConfigureTask(ctx, "cost", nil, &period), ErrTaskBusy)
	require.True(t, taskByID(t, e, "cost").Running)
	_, err := e.manualCheck(ctx, "cost", 14)
	require.ErrorIs(t, err, httpapi.ErrCheckBusy)
	close(release)
	e.workers.Wait()
	e.Close()
	// The restored history prevents an immediate repeat after process restart.
	fresh := testJobs(t, cfg, m)
	task := taskByID(t, fresh, "cost")
	require.Len(t, task.History, 1)
	require.True(t, task.Last.Manual)
	require.Equal(t, "partial", task.Last.Status)
	require.Equal(t, 3, task.Last.Skipped)
	require.Equal(t, task.Last.StartedAt+120, task.NextAt)
	require.NoError(t, fresh.tasks.launch(ctx, fresh.tasks.lookup("cost"), false))
	fresh.workers.Wait()
	require.Len(t, taskByID(t, fresh, "cost").History, 1)
}

type blockingBalanceStore struct {
	httpapi.AdminStore
	started chan struct{}
	resume  chan struct{}
}

func (s *blockingBalanceStore) GetChannelBalanceAccount(ctx context.Context, id int64) (httpapi.ChannelBalanceAccountDTO, error) {
	close(s.started)
	select {
	case <-ctx.Done():
		return httpapi.ChannelBalanceAccountDTO{}, ctx.Err()
	case <-s.resume:
		return httpapi.ChannelBalanceAccountDTO{}, errors.New("account removed")
	}
}

func TestManualBalanceSharesClaimAndHistoryWithBatch(t *testing.T) {
	ctx := context.Background()
	m := &jobMemory{configs: map[string]pilotsync.TaskSchedule{"balance": {Enabled: true, Seconds: 3600}}, rows: map[string][]byte{}}
	e := testJobs(t, Config{Background: true, ManualChecks: true}, m)
	store := &blockingBalanceStore{started: make(chan struct{}), resume: make(chan struct{})}
	e.server = httpapi.NewServer(httpapi.ServerConfig{AdminStore: store})
	done := make(chan error, 1)
	go func() {
		_, err := e.manualCheck(e.ctx, "balance", 18)
		done <- err
	}()
	select {
	case <-store.started:
	case <-time.After(time.Second):
		t.Fatal("manual check did not start")
	}
	require.True(t, taskByID(t, e, "balance").Running)
	require.ErrorIs(t, e.RunTask(ctx, "balance"), ErrTaskBusy)
	_, err := e.manualCheck(ctx, "balance", 0)
	require.ErrorIs(t, err, httpapi.ErrCheckBusy)
	close(store.resume)
	require.Error(t, <-done)
	require.False(t, taskByID(t, e, "balance").Running)
	var rows []TaskRun
	require.NoError(t, m.LoadTaskHistory(ctx, "balance", &rows))
	require.Len(t, rows, 1)
	require.True(t, rows[0].Manual)
	require.Equal(t, int64(18), rows[0].BalanceID)
	require.Equal(t, "failed", rows[0].Status)
	require.Contains(t, rows[0].Message, "#18")
}

func TestTargetedCheckDoesNotDelayScheduledBatch(t *testing.T) {
	now := time.Now().Unix()
	m := &jobMemory{configs: map[string]pilotsync.TaskSchedule{"cost": {Enabled: true, Seconds: 3600}}, rows: map[string][]byte{}}
	require.NoError(t, m.SaveTaskHistory(context.Background(), "cost", []TaskRun{
		{StartedAt: now, Status: "success", Manual: true, BalanceID: 17},
		{StartedAt: now - 1800, Status: "success"},
	}))
	e := testJobs(t, Config{Background: true, ManualChecks: true}, m)
	task := taskByID(t, e, "cost")
	require.Equal(t, now, task.Last.StartedAt)
	require.Equal(t, now+1800, task.NextAt)
}

func TestPilotTaskSnapshotStaysInMemoryAndErrorsAreSafe(t *testing.T) {
	m := &jobMemory{configs: map[string]pilotsync.TaskSchedule{}, rows: map[string][]byte{}}
	e := testJobs(t, Config{Isolated: true}, m)
	e.tasks.runner = func(context.Context, string, bool, *TaskRun) error { panic("private data") }
	require.NoError(t, e.RunTask(context.Background(), "snapshot"))
	e.workers.Wait()
	d := e.Tasks(context.Background())[0]
	require.False(t, d.Running)
	require.Equal(t, "failed", d.Last.Status)
	require.NotContains(t, d.Last.Message, "private data")
	require.Empty(t, m.rows)
}

func TestPilotTaskProbeCountsAndIdleTicks(t *testing.T) {
	r := TaskRun{}
	countProbes(&r, []probe.Account{{ID: "a"}, {ID: "b"}, {ID: "b"}, {ID: "c"}}, []probe.Result{
		{AccountID: "a", Success: true}, {AccountID: "a", Success: true}, {AccountID: "b"},
	})
	r.finish(nil)
	require.Equal(t, "partial", r.Status)
	require.Equal(t, 2, r.Attempted)
	require.Equal(t, 1, r.Skipped)
	require.Equal(t, 1, r.Succeeded)
	require.Equal(t, 1, r.Failed)
	h := []TaskRun{r}
	for i := 0; i < 40; i++ {
		idle := TaskRun{Checked: 3}
		idle.finish(nil)
		h = prependRun(h, idle)
	}
	require.Len(t, h, 2)
	require.Equal(t, "skipped", h[0].Status)
	require.Equal(t, 3, h[0].Skipped)
	for i := 0; i < 50; i++ {
		h = prependRun(h, r)
	}
	require.Len(t, h, historyLimit)
	failed := TaskRun{}
	failed.finish(errors.New("response with credentials"))
	require.Equal(t, "failed", failed.Status)
	require.False(t, strings.Contains(failed.Message, "credentials"))
}
