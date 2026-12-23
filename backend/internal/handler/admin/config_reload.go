package admin

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// ConfigReloader is only bound to the local release socket. It has no input
// settings: the authenticated admin APIs remain the only write path.
type ConfigReloader struct {
	channels *service.ChannelService
	mu       sync.Mutex
	revision uint64
}

type reloadResult struct {
	Applied         bool     `json:"applied"`
	Revision        uint64   `json:"revision"`
	Stage           string   `json:"stage"`
	AppliedAt       string   `json:"applied_at,omitempty"`
	Channels        int      `json:"channels"`
	Pilot           string   `json:"pilot"`
	Groups          int      `json:"groups"`
	TasksChecked    int      `json:"tasks_checked"`
	TaskApplication string   `json:"task_application,omitempty"`
	RestartRequired []string `json:"restart_required"`
}

func NewConfigReloader(channels *service.ChannelService) *ConfigReloader {
	return &ConfigReloader{channels: channels}
}

// Reload reports a per-process commit sequence, not a checksum or database
// revision. Failed reloads expose only the stage and last successful revision.
func (r *ConfigReloader) Reload(parent context.Context) (any, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	ctx, cancel := context.WithTimeout(parent, 20*time.Second)
	defer cancel()
	out := reloadResult{
		Revision: r.revision, Stage: "ownership", Pilot: "not_reloaded",
		RestartRequired: []string{
			"listener", "database", "redis", "secrets", "gateway_mode",
			"pilot_ownership", "worker_lifecycle", "startup_settings", "binary", "schema",
		},
	}
	failure := errors.New("configuration reload rejected")
	pilot := activePilot.Load()
	if required, ready := PilotOwnershipStatus(); required && !ready {
		return out, failure
	}
	out.Stage = "channels"
	if r.channels == nil {
		return out, failure
	}
	candidate, err := r.channels.PrepareChannelReload(ctx)
	if err != nil {
		return out, failure
	}
	publish := func(commit func() error) error {
		out.Stage = "commit"
		if activePilot.Load() != pilot {
			return failure
		}
		return candidate.Publish(ctx, commit)
	}
	if pilot != nil {
		out.Stage = "pilot"
		if pilot.local == nil || pilot.local.instance == nil {
			return out, failure
		}
		out.Groups, out.TasksChecked, err = pilot.local.instance.ReloadConfig(ctx, publish)
		if err != nil {
			return out, failure
		}
		out.Pilot = "embedded"
		if pilot.isolated {
			out.Pilot = "isolated_preview"
		}
		if out.TasksChecked > 0 {
			out.TaskApplication = "next_tick"
		}
	} else {
		if err := publish(nil); err != nil {
			return out, failure
		}
		out.Pilot = "disabled_or_external"
	}
	r.revision++
	out.Revision, out.Applied, out.Stage = r.revision, true, "applied"
	out.AppliedAt = time.Now().UTC().Format(time.RFC3339Nano)
	out.Channels = candidate.Count()
	return out, nil
}
