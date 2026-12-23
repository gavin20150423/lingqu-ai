package repository

import (
	"context"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

func (r *videoRepository) ListVideoTariffs(ctx context.Context) ([]service.VideoTariff, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT model, resolution, billing_unit, unit_price, reference_video_multiplier
		FROM video_tariffs ORDER BY model, resolution
	`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	tariffs := make([]service.VideoTariff, 0)
	for rows.Next() {
		var t service.VideoTariff
		if err := rows.Scan(&t.Model, &t.Resolution, &t.BillingUnit, &t.UnitPrice, &t.ReferenceVideoMultiplier); err != nil {
			return nil, err
		}
		tariffs = append(tariffs, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return tariffs, nil
}

func (r *videoRepository) UpsertVideoTariff(ctx context.Context, t service.VideoTariff) error {
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO video_tariffs (model, resolution, billing_unit, unit_price, reference_video_multiplier)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (model, resolution) DO UPDATE SET
			billing_unit = EXCLUDED.billing_unit,
			unit_price = EXCLUDED.unit_price,
			reference_video_multiplier = EXCLUDED.reference_video_multiplier,
			updated_at = CURRENT_TIMESTAMP
	`, t.Model, t.Resolution, t.BillingUnit, t.UnitPrice, t.ReferenceVideoMultiplier)
	return err
}

func (r *videoRepository) DeleteVideoTariff(ctx context.Context, model, resolution string) error {
	_, err := r.db.ExecContext(ctx, `
		DELETE FROM video_tariffs WHERE model = $1 AND resolution = $2
	`, model, resolution)
	return err
}

func (r *videoRepository) VideoStabilityStats(ctx context.Context, accountIDs []int64) ([]service.VideoStability, error) {
	stats := make([]service.VideoStability, 0)
	if len(accountIDs) == 0 {
		return stats, nil
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT account_id, model,
			COUNT(*) FILTER (WHERE status = 'completed') AS successes,
			COUNT(*) FILTER (WHERE status = 'failed') AS failures
		FROM video_jobs
		WHERE account_id = ANY($1::bigint[])
			AND finished_at >= NOW() - INTERVAL '24 hours' AND finished_at <= NOW()
			AND status IN ('completed', 'failed')
		GROUP BY account_id, model
		ORDER BY account_id, model
	`, pq.Array(accountIDs))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	for rows.Next() {
		var stat service.VideoStability
		if err := rows.Scan(&stat.AccountID, &stat.Model, &stat.Successes, &stat.Failures); err != nil {
			return nil, err
		}
		stats = append(stats, stat)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return stats, nil
}
