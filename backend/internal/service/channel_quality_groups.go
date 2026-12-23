package service

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/google/uuid"
)

// Serialize enrollment and plan edits, even for a group with no plans yet.
// No lock is held over an upstream or gateway request.
func (q *QualityMonitor) lockPlans(ctx context.Context, owner int64) (*sql.Tx, error) {
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('channel-quality:' || $1::bigint::text, 0))`, owner); err != nil {
		_ = tx.Rollback()
		return nil, err
	}
	return tx, nil
}

// Participation is scoped to the admin paying for the requests. Unchecking a
// group keeps enabled preferences and past results but discards queued runs.
func (q *QualityMonitor) SetParticipation(ctx context.Context, owner, group int64, selected, confirm bool) error {
	if owner <= 0 || group <= 0 {
		return ErrQualityInput
	}
	if selected {
		if _, err := q.activeConfig(ctx); err != nil {
			return err
		}
	}
	tx, err := q.lockPlans(ctx, owner)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var anyEnabled sql.NullBool
	err = tx.QueryRowContext(ctx, `SELECT bool_or(enabled) FROM channel_quality_plans WHERE owner_id=$1 AND group_id=$2`, owner, group).Scan(&anyEnabled)
	if err != nil {
		return err
	}
	if !anyEnabled.Valid {
		return ErrQualityBusy
	}
	if selected && anyEnabled.Bool && !confirm {
		return ErrQualityCost
	}
	_, err = tx.ExecContext(ctx, `UPDATE channel_quality_plans SET participating=$3,queued_at=NULL,
		next_run_at=CASE WHEN $3 AND enabled THEN now()+interval_minutes*interval '1 minute' END
		WHERE owner_id=$1 AND group_id=$2 AND participating<>$3`, owner, group, selected)
	if err != nil {
		return err
	}
	return tx.Commit()
}

// Preview IDs only identify results. Re-check visibility for each image,
// including the group and model scope and any change to publication status.
func (q *QualityMonitor) Preview(ctx context.Context, group int64, model, previewID string, allowed []int64, public bool) (string, error) {
	return q.artifact(ctx, group, model, previewID, allowed, public, false)
}

func (q *QualityMonitor) Frames(ctx context.Context, group int64, model, previewID string, allowed []int64, public bool) (string, error) {
	return q.artifact(ctx, group, model, previewID, allowed, public, true)
}

func (q *QualityMonitor) artifact(ctx context.Context, group int64, model, previewID string, allowed []int64, public, frames bool) (string, error) {
	if _, err := uuid.Parse(previewID); err != nil || len(previewID) != 36 || group <= 0 || model == "" || len(model) > 160 {
		return "", ErrQualityPreview
	}
	var cfg *ChannelMonitorV2Config
	if public {
		if !slices.Contains(allowed, group) {
			return "", ErrQualityPreview
		}
		var err error
		cfg, err = q.activeConfig(ctx)
		if err != nil {
			return "", err
		}
	}
	if frames {
		previewID = "frames:" + previewID
	}
	var platform, svg string
	err := q.db.QueryRowContext(ctx, `SELECT g.platform, COALESCE(p.previews ->> $3::text,'')
		FROM channel_quality_plans p JOIN groups g ON g.id=p.group_id
		WHERE p.group_id=$1 AND p.model=$2 AND (NOT $4 OR (p.published AND g.deleted_at IS NULL AND g.status='active'))`,
		group, model, previewID, public).Scan(&platform, &svg)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrQualityPreview
	}
	if err != nil {
		return "", err
	}
	if svg == "" || (public && !qualityInScope(cfg, group, platform, model, true)) {
		return "", ErrQualityPreview
	}
	return svg, nil
}
