package storage

import (
	"context"
	"database/sql"
	"time"
)

type SubPilotRepository struct {
	db  *sql.DB
	now func() time.Time
}

func NewSubPilotRepository(db *sql.DB, now func() time.Time) *SubPilotRepository {
	if now == nil {
		now = time.Now
	}
	return &SubPilotRepository{db: db, now: now}
}

func (r *SubPilotRepository) EffectiveGroupCost24h(ctx context.Context, groupID string) (EffectiveGroupCost, error) {
	const query = `
WITH event_usage AS (
	SELECT
		account_id,
		SUM(official_usd_used) AS official_usd
	FROM subpilot_events
	WHERE group_id = $1
		AND created_at >= $2
		AND official_usd_used IS NOT NULL
	GROUP BY account_id
),
usage_fallback AS (
	SELECT
		ul.account_id::text AS account_id,
		SUM(
			CASE
				WHEN ul.actual_cost IS NOT NULL AND ul.actual_cost > 0 THEN ul.actual_cost
				WHEN ul.total_cost IS NOT NULL AND ul.total_cost > 0
					AND ul.account_rate_multiplier IS NOT NULL AND ul.account_rate_multiplier > 0
					THEN ul.total_cost / ul.account_rate_multiplier
				ELSE 0
			END
		) AS official_usd
	FROM usage_logs ul
	WHERE ul.group_id = $1
		AND ul.created_at >= $2
	GROUP BY ul.account_id
)
SELECT
	cfg.account_id,
	COALESCE(eu.official_usd, uf.official_usd, 0) AS official_usd,
	cfg.cost_cny_per_official_usd
FROM subpilot_channel_configs cfg
JOIN account_groups ag ON ag.account_id::text = cfg.account_id AND ag.group_id = $1
LEFT JOIN event_usage eu ON eu.account_id = cfg.account_id
LEFT JOIN usage_fallback uf ON uf.account_id = cfg.account_id
WHERE cfg.enabled = true
ORDER BY cfg.account_id`

	rows, err := r.db.QueryContext(ctx, query, groupID, r.now().Add(-24*time.Hour))
	if err != nil {
		return EffectiveGroupCost{}, err
	}
	defer func() { _ = rows.Close() }()

	var entries []CostUsageEntry
	for rows.Next() {
		var entry CostUsageEntry
		if err := rows.Scan(&entry.AccountID, &entry.OfficialUSD, &entry.CostCNYPerOfficialUSD); err != nil {
			return EffectiveGroupCost{}, err
		}
		entries = append(entries, entry)
	}
	if err := rows.Err(); err != nil {
		return EffectiveGroupCost{}, err
	}
	return CalculateEffectiveGroupCost(entries), nil
}
