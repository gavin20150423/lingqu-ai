package sync

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"time"
)

const dataRetentionDeleteBatchSize = 2000

type retentionDeleteTarget struct {
	table      string
	timeColumn string
}

type DataRetentionCleanupResult struct {
	EventsDeleted    int64
	ProbeRunsDeleted int64
	Cutoff           time.Time
}

func NormalizeDataRetentionDays(days int) (int, error) {
	if days == 0 {
		return 7, nil
	}
	switch days {
	case 1, 3, 7:
		return days, nil
	default:
		return 0, fmt.Errorf("data retention days must be one of 1, 3, 7")
	}
}

func (s *AdminStore) CleanupRetainedData(ctx context.Context, days int) (DataRetentionCleanupResult, error) {
	days, err := NormalizeDataRetentionDays(days)
	if err != nil {
		return DataRetentionCleanupResult{}, err
	}
	cutoff := time.Now().Add(-time.Duration(days) * 24 * time.Hour)
	result := DataRetentionCleanupResult{Cutoff: cutoff}
	if result.EventsDeleted, err = deleteRetainedRows(ctx, s.db, retentionDeleteTarget{
		table: "subpilot_events", timeColumn: "created_at",
	}, cutoff); err != nil {
		return DataRetentionCleanupResult{}, err
	}
	if result.ProbeRunsDeleted, err = deleteRetainedRows(ctx, s.db, retentionDeleteTarget{
		table: "subpilot_probe_runs", timeColumn: "started_at",
	}, cutoff); err != nil {
		return DataRetentionCleanupResult{}, err
	}
	return result, nil
}

func deleteRetainedRows(ctx context.Context, db *sql.DB, target retentionDeleteTarget, cutoff time.Time) (int64, error) {
	query := fmt.Sprintf(`DELETE FROM %s
WHERE id IN (
	SELECT id FROM %s
	WHERE %s < $1
	ORDER BY %s, id
	LIMIT $2
)`, target.table, target.table, target.timeColumn, target.timeColumn)
	var total int64
	for {
		result, err := db.ExecContext(ctx, query, cutoff, dataRetentionDeleteBatchSize)
		if err != nil {
			return total, err
		}
		rows, err := result.RowsAffected()
		if err != nil {
			return total, err
		}
		total += rows
		if rows < dataRetentionDeleteBatchSize {
			return total, nil
		}
		select {
		case <-ctx.Done():
			return total, ctx.Err()
		case <-time.After(5 * time.Millisecond):
		}
	}
}

type DataRetentionCleanerConfig struct {
	CheckInterval time.Duration
	Logger        *log.Logger
}

func RunDataRetentionCleaner(ctx context.Context, store *AdminStore, cfg DataRetentionCleanerConfig) error {
	if store == nil {
		return nil
	}
	interval := cfg.CheckInterval
	if interval <= 0 {
		interval = time.Hour
	}
	logger := cfg.Logger
	if logger == nil {
		logger = log.Default()
	}
	runDataRetentionCleanupOnce(ctx, store, logger)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			runDataRetentionCleanupOnce(ctx, store, logger)
		}
	}
}

func runDataRetentionCleanupOnce(ctx context.Context, store *AdminStore, logger *log.Logger) {
	config, err := store.GetRuntimeConfig(ctx)
	if err != nil {
		logger.Printf("load data retention config: %v", err)
		return
	}
	result, err := store.CleanupRetainedData(ctx, config.DataRetentionDays)
	if err != nil {
		logger.Printf("data retention cleanup failed: %v", err)
		return
	}
	if result.EventsDeleted > 0 || result.ProbeRunsDeleted > 0 {
		logger.Printf("data retention cleanup completed: events=%d probe_runs=%d cutoff=%s", result.EventsDeleted, result.ProbeRunsDeleted, result.Cutoff.Format(time.RFC3339))
	}
}
