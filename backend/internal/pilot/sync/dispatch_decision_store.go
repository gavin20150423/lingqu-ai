package sync

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	httpapi "github.com/Wei-Shaw/sub2api/internal/pilot/http"
)

func (s *AdminStore) LoadDispatchDecisions(ctx context.Context, since time.Time, limit int) ([]httpapi.DashboardDecisionDTO, error) {
	if limit <= 0 {
		limit = 80
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT payload, outcome, outcome_latency_ms, outcome_reported_at
FROM subpilot_dispatch_decisions
WHERE created_at >= $1
ORDER BY created_at DESC
LIMIT $2`, since, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	items := make([]httpapi.DashboardDecisionDTO, 0, limit)
	for rows.Next() {
		var payload []byte
		var outcome sql.NullString
		var latency sql.NullInt64
		var reportedAt sql.NullTime
		if err := rows.Scan(&payload, &outcome, &latency, &reportedAt); err != nil {
			return nil, err
		}
		var item httpapi.DashboardDecisionDTO
		if err := json.Unmarshal(payload, &item); err != nil {
			continue
		}
		if outcome.Valid {
			item.Outcome = outcome.String
		}
		if latency.Valid {
			item.OutcomeLatencyMS = int(latency.Int64)
		}
		if reportedAt.Valid {
			item.OutcomeReportedAt = reportedAt.Time.Format(time.RFC3339Nano)
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *AdminStore) SaveDispatchDecision(ctx context.Context, item httpapi.DashboardDecisionDTO) error {
	payload, err := json.Marshal(item)
	if err != nil {
		return err
	}
	createdAt, err := time.Parse(time.RFC3339Nano, item.CreatedAt)
	if err != nil {
		createdAt = time.Now()
	}
	_, err = s.db.ExecContext(ctx, `
INSERT INTO subpilot_dispatch_decisions
    (request_id, created_at, group_id, account_id, decision, payload)
VALUES ($1, $2, NULLIF($3::text, ''), NULLIF($4::text, ''), $5, $6::jsonb)`,
		item.RequestID, createdAt, item.GroupID, item.SelectedAccountID, string(item.Decision), payload)
	return err
}

func (s *AdminStore) UpdateDispatchDecisionOutcome(ctx context.Context, requestID, accountID, outcome string, latencyMS int, reportedAt time.Time) error {
	_, err := s.db.ExecContext(ctx, `
UPDATE subpilot_dispatch_decisions
SET outcome = $3::text, outcome_latency_ms = $4::int, outcome_reported_at = $5::timestamptz,
    payload = payload || jsonb_build_object(
        'outcome', $3::text,
        'outcomeLatencyMs', $4::int,
        'outcomeReportedAt', to_jsonb($5::timestamptz)
    )
WHERE id = (
    SELECT id FROM subpilot_dispatch_decisions
    WHERE request_id = $1 AND account_id = $2 AND outcome IS NULL
    ORDER BY created_at DESC, id DESC
    LIMIT 1
)`, requestID, accountID, outcome, latencyMS, reportedAt)
	return err
}
