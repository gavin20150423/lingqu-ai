package engine

import (
	"context"
	"errors"
)

// ReloadConfig prepares the same snapshot as the periodic worker. Scheduled
// settings are already read on every tick, so validate without launching jobs,
// resetting deadlines or changing leadership.
func (e *Engine) ReloadConfig(ctx context.Context, publish func(func() error) error) (groups, tasks int, err error) {
	if !e.enter() {
		return 0, 0, context.Canceled
	}
	defer e.active.RUnlock()
	if e.tasks != nil {
		for _, j := range e.tasks.jobs {
			if j.def.ID == "snapshot" || !j.def.Available {
				continue
			}
			schedule, err := e.tasks.records.TaskSchedule(ctx, j.def.ID)
			if err != nil || (schedule.Enabled && schedule.Seconds <= 0) {
				return 0, 0, errors.New("task schedule unavailable or invalid")
			}
			tasks++
		}
	}
	err = e.snapshot.Reload(ctx, func(commit func() error) error {
		if err := e.ctx.Err(); err != nil {
			return err
		}
		return publish(commit)
	})
	if err != nil {
		return 0, 0, err
	}
	e.server.InvalidateDashboard()
	return e.snapshot.Status().GroupCount, tasks, nil
}
