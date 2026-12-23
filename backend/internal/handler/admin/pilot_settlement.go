package admin

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type pilotModelUsage struct {
	Model         string  `json:"model"`
	Requests      int64   `json:"requests"`
	Usage         float64 `json:"usage"`
	KnownRequests int64   `json:"knownRequests"`
	KnownCost     float64 `json:"knownCost"`
}

type pilotUsageDay struct {
	Date          string  `json:"date"`
	Requests      int64   `json:"requests"`
	Usage         float64 `json:"usage"`
	KnownRequests int64   `json:"knownRequests"`
	KnownCost     float64 `json:"knownCost"`
}

type pilotSettlement struct {
	Requests             int64             `json:"requests"`
	Usage                float64           `json:"usage"`
	SubscriptionRequests int64             `json:"subscriptionRequests"`
	SubscriptionUsage    float64           `json:"subscriptionUsage"`
	KnownRequests        int64             `json:"knownRequests"`
	KnownCost            float64           `json:"knownCost"`
	KnownUsage           float64           `json:"knownUsage"`
	LatestDate           string            `json:"latestDate,omitempty"`
	ByModel              []pilotModelUsage `json:"byModel"`
}

// Preserve the original day and account multiplier of each call. Subscription
// usage is included in actual_cost and is not a payment. Do not fall back to
// total_cost when the account's cost was never recorded.
const pilotSettlementSQL = `
WITH day_usage AS (
    SELECT COALESCE(NULLIF(TRIM(requested_model), ''), model, '') AS public_model,
           actual_cost, billing_type, account_stats_cost, account_rate_multiplier
    FROM usage_logs
    WHERE created_at >= $1 AND created_at < $2
)
SELECT public_model,
       COUNT(*), COALESCE(SUM(actual_cost), 0),
       COUNT(*) FILTER (WHERE billing_type = $3),
       COALESCE(SUM(actual_cost) FILTER (WHERE billing_type = $3), 0),
       COUNT(account_stats_cost),
       COALESCE(SUM(actual_cost) FILTER (WHERE account_stats_cost IS NOT NULL), 0),
       COALESCE(SUM(account_stats_cost * COALESCE(account_rate_multiplier, 1)), 0)
FROM day_usage
GROUP BY public_model
ORDER BY 3 DESC, public_model`

// PilotSettlement reads the platform's own ledger, independently of SubPilot.
func (h *ChannelHandler) PilotSettlement(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	location, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		location = time.FixedZone("Asia/Shanghai", 8*60*60)
	}
	now := time.Now().In(location)
	day := c.DefaultQuery("date", now.Format(time.DateOnly))
	start, err := time.ParseInLocation(time.DateOnly, day, location)
	if err != nil || start.Year() == 0 || start.After(now) {
		response.BadRequest(c, "请选择有效的统计日期，格式为 YYYY-MM-DD")
		return
	}
	if h.pilotDB == nil {
		response.Error(c, http.StatusServiceUnavailable, "平台用量暂不可用")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()
	if c.Query("trend") == "7" {
		points, err := readPilotWeek(ctx, h.pilotDB, start)
		if err != nil {
			response.Error(c, http.StatusServiceUnavailable, "平台趋势读取失败，请稍后重试")
			return
		}
		response.Success(c, points)
		return
	}
	result, err := readPilotSettlement(ctx, h.pilotDB, start, now)
	if err != nil {
		response.Error(c, http.StatusServiceUnavailable, "平台用量读取失败，请稍后重试")
		return
	}
	response.Success(c, result)
}

// Bound one index range and group by local midnight boundaries. Passing UTC
// instants avoids relying on the database session's time zone.
func readPilotWeek(ctx context.Context, db *sql.DB, last time.Time) ([]pilotUsageDay, error) {
	const query = `
SELECT CASE WHEN created_at < $2 THEN 0 WHEN created_at < $3 THEN 1
            WHEN created_at < $4 THEN 2 WHEN created_at < $5 THEN 3
            WHEN created_at < $6 THEN 4 WHEN created_at < $7 THEN 5 ELSE 6 END AS day_index,
       COUNT(*), COALESCE(SUM(actual_cost),0), COUNT(account_stats_cost),
       COALESCE(SUM(account_stats_cost * COALESCE(account_rate_multiplier,1)),0)
FROM usage_logs WHERE created_at >= $1 AND created_at < $8 GROUP BY 1`
	points := make([]pilotUsageDay, 7)
	bounds := make([]any, 8)
	for i := range bounds {
		day := last.AddDate(0, 0, i-6)
		bounds[i] = day.UTC()
		if i < len(points) {
			points[i].Date = day.Format(time.DateOnly)
		}
	}
	rows, err := db.QueryContext(ctx, query, bounds...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var index int
		var item pilotUsageDay
		if err := rows.Scan(&index, &item.Requests, &item.Usage, &item.KnownRequests, &item.KnownCost); err != nil {
			return nil, err
		}
		if index < 0 || index >= len(points) {
			return nil, errors.New("invalid usage period")
		}
		item.Date = points[index].Date
		points[index] = item
	}
	return points, rows.Err()
}

func readPilotSettlement(ctx context.Context, db *sql.DB, start, now time.Time) (*pilotSettlement, error) {
	rows, err := db.QueryContext(ctx, pilotSettlementSQL, start.UTC(), start.AddDate(0, 0, 1).UTC(), service.BillingTypeSubscription)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := &pilotSettlement{ByModel: []pilotModelUsage{}}
	for rows.Next() {
		var model pilotModelUsage
		var subscriptionRequests int64
		var subscriptionUsage, knownUsage float64
		if err := rows.Scan(&model.Model, &model.Requests, &model.Usage, &subscriptionRequests, &subscriptionUsage,
			&model.KnownRequests, &knownUsage, &model.KnownCost); err != nil {
			return nil, err
		}
		out.Requests += model.Requests
		out.Usage += model.Usage
		out.SubscriptionRequests += subscriptionRequests
		out.SubscriptionUsage += subscriptionUsage
		out.KnownRequests += model.KnownRequests
		out.KnownCost += model.KnownCost
		out.KnownUsage += knownUsage
		out.ByModel = append(out.ByModel, model)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if out.Requests == 0 {
		// Empty days can offer a shortcut to the latest populated day. Let
		// the created_at index find one row without scanning historical days.
		var latest time.Time
		err = db.QueryRowContext(ctx, "SELECT created_at FROM usage_logs WHERE created_at <= $1 ORDER BY created_at DESC LIMIT 1", now.UTC()).Scan(&latest)
		if err == nil {
			out.LatestDate = latest.In(start.Location()).Format(time.DateOnly)
		} else if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
	}
	return out, nil
}
