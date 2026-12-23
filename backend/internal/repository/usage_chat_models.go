package repository

import (
	"context"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

// Both logs use normalized inbound routes. Older rows can lack the endpoint.
const chatModelEndpointsSQL = `('', '/v1/messages', '/v1/chat/completions', '/v1/responses', '/v1beta/models', '/v1internal:streamGenerateContent')`

// Restrict both scans by (group_id, created_at). Include free completions
// with actual output, but not empty failure placeholders or separate tool fees.
// An interrupted stream can be charged for partial output. A terminal error
// therefore wins over a matching usage row. Recovered attempts (2xx) and
// entries in upstream_errors are not separate client requests.
const chatModelMetricsSQL = `
WITH outcomes AS (
  SELECT ` + channelMonitorV2ModelSQL + ` AS model, ul.api_key_id,
         COALESCE(NULLIF(ul.request_id, ''), 'usage:' || ul.id::text) AS request_key,
         TRUE AS success, ul.duration_ms, ul.first_token_ms, ul.created_at, ul.id
  FROM usage_logs ul
  WHERE ul.group_id = $1 AND ul.created_at >= $2 AND ul.created_at < $3
    AND ` + channelMonitorV2ModelSQL + ` = ANY($4::text[])
    AND COALESCE(ul.request_type, 0) NOT IN (4, 5, 6)
    AND (` + usageLogSuccessFilterUL + ` OR (ul.actual_cost = 0 AND ul.output_tokens > 0))
    AND COALESCE(ul.inbound_endpoint, '') IN ` + chatModelEndpointsSQL + `
    AND COALESCE(ul.billing_mode, '') NOT IN ('image', 'video')
    AND split_part(COALESCE(ul.request_id, ''), ':', 1) NOT IN ('web_search', 'gcache', 'grok-video', 'grok_audio', 'grok_realtime')
  UNION ALL
  SELECT COALESCE(NULLIF(TRIM(e.requested_model), ''), NULLIF(TRIM(e.model), '')),
         e.api_key_id,
         COALESCE('client:' || NULLIF(TRIM(e.client_request_id), ''),
                  'local:' || NULLIF(TRIM(e.request_id), ''), 'error:' || e.id::text),
         FALSE, NULL, NULL, e.created_at, e.id
  FROM ops_error_logs e
  WHERE $5::boolean AND e.group_id = $1 AND e.created_at >= $2 AND e.created_at < $3
    AND COALESCE(NULLIF(TRIM(e.requested_model), ''), NULLIF(TRIM(e.model), '')) = ANY($4::text[])
    AND COALESCE(e.inbound_endpoint, '') IN ` + chatModelEndpointsSQL + `
    AND COALESCE(e.request_type, 0) NOT IN (5, 6)
    AND NOT e.is_count_tokens AND (e.status_code >= 400 OR e.error_type = 'cyber_policy')
), requests AS (
  SELECT DISTINCT ON (model, api_key_id, request_key) model, success, duration_ms, first_token_ms
  FROM outcomes
  ORDER BY model, api_key_id, request_key, success ASC, created_at DESC, id DESC
)
SELECT model, CASE WHEN $5 THEN AVG(success::int)::float8 END,
       AVG(duration_ms) FILTER (WHERE duration_ms >= 0),
       AVG(first_token_ms) FILTER (WHERE first_token_ms >= 0)
FROM requests
GROUP BY model
ORDER BY model`

func (r *usageLogRepository) GetChatModelMetrics(ctx context.Context, groupID int64, models []string, start, end time.Time, errorsEnabled bool) ([]service.ChatModelMetric, error) {
	rows, err := r.sql.QueryContext(ctx, chatModelMetricsSQL, groupID, start, end, pq.Array(models), errorsEnabled)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	metrics := make([]service.ChatModelMetric, 0, len(models))
	for rows.Next() {
		var metric service.ChatModelMetric
		if err := rows.Scan(&metric.Model, &metric.SuccessRate, &metric.AvgMS, &metric.TTFTMS); err != nil {
			return nil, err
		}
		metrics = append(metrics, metric)
	}
	return metrics, rows.Err()
}
