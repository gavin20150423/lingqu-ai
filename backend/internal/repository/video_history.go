package repository

import (
	"context"
	"database/sql"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

const videoHistoryActive = "j.status IN ('pending', 'running', 'settling')"

// Keep status counts and page contents on the same snapshot as jobs finish.
// Both queries start from the immutable owner recorded when the job was made.
func (r *videoRepository) ListVideoHistory(ctx context.Context, userID int64, filter service.VideoHistoryFilter) (service.VideoHistoryPage, error) {
	var page service.VideoHistoryPage
	args := []any{userID}
	bind := func(value any) string {
		args = append(args, value)
		return "$" + strconv.Itoa(len(args))
	}
	where := " WHERE j.user_id = $1"
	if filter.APIKeyID > 0 {
		where += " AND j.api_key_id = " + bind(filter.APIKeyID)
	}
	if filter.Search != "" {
		term := strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(filter.Search)
		pattern := bind("%" + term + "%")
		where += " AND (LOWER(j.job_id) LIKE LOWER(" + pattern + ") ESCAPE '!' OR LOWER(j.model) LIKE LOWER(" + pattern + ") ESCAPE '!')"
	}

	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return page, err
	}
	defer func() { _ = tx.Rollback() }()
	counts := &page.Counts
	err = tx.QueryRowContext(ctx, `
		SELECT COUNT(*), COUNT(*) FILTER (WHERE `+videoHistoryActive+`),
		       COUNT(*) FILTER (WHERE j.status = 'completed'),
		       COUNT(*) FILTER (WHERE j.status = 'failed'),
		       COUNT(*) FILTER (WHERE j.status = 'canceled')
		FROM video_jobs j`+where, args...).Scan(&counts.All, &counts.Active, &counts.Completed, &counts.Failed, &counts.Canceled)
	if err != nil {
		return page, err
	}
	if counts.All == 0 {
		return page, tx.Commit()
	}
	switch filter.Status {
	case "all", "":
	case "active":
		where += " AND " + videoHistoryActive
	default:
		where += " AND j.status = " + bind(filter.Status)
	}
	limit := bind(filter.PageSize)
	offset := bind(int64(filter.Page-1) * int64(filter.PageSize))

	// Mirror historicalOwner's active, grouped, owned key check without
	// removing older jobs from the result or loading any API credentials.
	rows, err := tx.QueryContext(ctx, `
		SELECT j.job_id, j.api_key_id, j.account_id, j.upstream_job_id, j.model, j.resolution,
		       j.duration, j.aspect_ratio, j.status, j.amount, j.currency, j.settlement_status,
		       j.created_at, j.updated_at, j.finished_at, k.id IS NOT NULL,
		       CASE WHEN j.status = 'failed' THEN j.upstream_response END
		FROM video_jobs j
		LEFT JOIN api_keys k ON k.id = j.api_key_id AND k.user_id = j.user_id
			AND k.status = 'active' AND k.group_id IS NOT NULL AND k.deleted_at IS NULL`+where+`
		ORDER BY j.created_at DESC, j.id DESC LIMIT `+limit+` OFFSET `+offset, args...)
	if err != nil {
		return page, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var item service.VideoHistoryItem
		j := &item.Job
		j.UserID = userID
		if err := rows.Scan(&j.JobID, &j.APIKeyID, &j.AccountID, &j.UpstreamJobID, &j.Model, &j.Resolution,
			&j.Duration, &j.AspectRatio, &j.Status, &j.Amount, &j.Currency, &j.SettlementStatus,
			&j.CreatedAt, &j.UpdatedAt, &j.FinishedAt, &item.Accessible, &j.UpstreamResponse); err != nil {
			return page, err
		}
		page.Items = append(page.Items, item)
	}
	if err := rows.Err(); err != nil {
		return page, err
	}
	return page, tx.Commit()
}
