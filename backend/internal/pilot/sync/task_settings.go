package sync

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"

	httpapi "github.com/Wei-Shaw/sub2api/internal/pilot/http"
)

const taskPrefix = "gavin_task_v1_"

// A task edits only its own keys. Keep the last chosen period for legacy
// switches where zero minutes is the stored representation of "off".
type TaskSchedule struct {
	Enabled bool
	Seconds int
	Last    int64
}

func (s *AdminStore) TaskSchedule(ctx context.Context, id string) (TaskSchedule, error) {
	var cfg TaskSchedule
	var minutes int
	var kind string
	switch id {
	case "probe":
		runtime, err := s.GetRuntimeConfig(ctx)
		return TaskSchedule{Enabled: runtime.ProbeEnabled, Seconds: runtime.ProbeIntervalSeconds}, err
	case "balance":
		settings, err := s.channelBalanceSettings(ctx)
		if err != nil {
			return cfg, err
		}
		minutes = settings.AutoRefreshMinutes
		if minutes > 0 {
			// Refreshing just one account must not delay the next batch.
			if err = s.db.QueryRowContext(ctx, "SELECT COALESCE(MIN(COALESCE(balance_updated_time,0)),0) FROM subpilot_channel_balance_accounts WHERE enabled").Scan(&cfg.Last); err != nil {
				return cfg, err
			}
		}
	case "cost", "video":
		kind = id
		if id == "cost" {
			kind = "costs"
		}
		view, err := s.PriceReview(ctx, kind, false)
		if err != nil {
			return cfg, err
		}
		minutes, cfg.Last = view.Settings.IntervalMinutes, view.LastFull
	case "retention":
		cfg.Enabled = true
	default:
		return cfg, errors.New("unknown task")
	}
	if minutes > 0 {
		cfg.Enabled, cfg.Seconds = true, minutes*60
		return cfg, nil
	}
	cfg.Seconds = 3600
	if id == "video" {
		cfg.Seconds = 300
	}
	if id == "balance" {
		cfg.Seconds = 900
	}
	var raw string
	err := s.db.QueryRowContext(ctx, "SELECT value FROM subpilot_runtime_settings WHERE key=$1", taskPrefix+id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	var remembered TaskSchedule
	if err = json.Unmarshal([]byte(raw), &remembered); err != nil {
		return cfg, err
	}
	if id == "retention" {
		cfg.Enabled = remembered.Enabled
	}
	if remembered.Seconds >= 60 && remembered.Seconds <= 10080*60 {
		cfg.Seconds = remembered.Seconds
	}
	return cfg, nil
}

const upsertTask = `INSERT INTO subpilot_runtime_settings (key,value,updated_at) VALUES ($1,$2,now())
ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value,updated_at=now()`

func (s *AdminStore) SaveTaskSchedule(ctx context.Context, id string, cfg TaskSchedule) error {
	if cfg.Seconds <= 0 || cfg.Seconds > 10080*60 {
		return errors.New("invalid task period")
	}
	cfg.Last = 0
	minutes := cfg.Seconds / 60
	if !cfg.Enabled {
		minutes = 0
	}
	var defaults httpapi.CostManagementSettingsDTO
	kind := id
	if id == "cost" {
		kind = "costs"
	}
	if id == "cost" || id == "video" {
		view, err := s.PriceReview(ctx, kind, false)
		if err != nil {
			return err
		}
		defaults = view.Settings
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	set := func(key, value string) error { _, err := tx.ExecContext(ctx, upsertTask, key, value); return err }
	switch id {
	case "probe":
		if cfg.Seconds > 86400 {
			return errors.New("invalid probe period")
		}
		if err = set("probe_enabled", strconv.FormatBool(cfg.Enabled)); err == nil {
			err = set("probe_interval_seconds", strconv.Itoa(cfg.Seconds))
		}
	case "balance":
		err = set("channel_balance_auto_refresh_minutes", strconv.Itoa(minutes))
	case "video", "cost":
		err = saveReviewPeriod(ctx, tx, kind, minutes, defaults)
	case "retention":
	default:
		return errors.New("unknown task")
	}
	if err != nil {
		return err
	}
	if id != "probe" {
		data, _ := json.Marshal(cfg)
		if err = set(taskPrefix+id, string(data)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func saveReviewPeriod(ctx context.Context, tx *sql.Tx, kind string, minutes int, defaults httpapi.CostManagementSettingsDTO) error {
	key := reviewPrefix + kind
	if _, err := tx.ExecContext(ctx, `INSERT INTO subpilot_runtime_settings (key,value) VALUES ($1,'{}') ON CONFLICT (key) DO NOTHING`, key); err != nil {
		return err
	}
	var raw string
	if err := tx.QueryRowContext(ctx, "SELECT value FROM subpilot_runtime_settings WHERE key=$1 FOR UPDATE", key).Scan(&raw); err != nil {
		return err
	}
	var doc reviewDocument
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return err
	}
	if doc.Settings == nil {
		doc.Settings = &defaults
	}
	doc.Settings.IntervalMinutes = minutes
	data, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, upsertTask, key, string(data))
	return err
}

var ErrTaskHistoryCorrupt = errors.New("invalid task history")

func (s *AdminStore) LoadTaskHistory(ctx context.Context, id string, dst any) error {
	var data string
	err := s.db.QueryRowContext(ctx, "SELECT value FROM subpilot_runtime_settings WHERE key=$1", taskPrefix+"history_"+id).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal([]byte(data), dst); err != nil {
		return ErrTaskHistoryCorrupt
	}
	return nil
}

func (s *AdminStore) SaveTaskHistory(ctx context.Context, id string, history any) error {
	data, err := json.Marshal(history)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, upsertTask, taskPrefix+"history_"+id, string(data))
	return err
}
