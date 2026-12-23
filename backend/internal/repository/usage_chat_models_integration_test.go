//go:build integration

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestChatModelMetricsPostgres(t *testing.T) {
	ctx := context.Background()
	tx := testTx(t)
	// Temporary tables are private to this test transaction and discarded at rollback.
	_, err := tx.ExecContext(ctx, `
CREATE TEMP TABLE usage_logs (
 id bigint, group_id bigint, request_id text, requested_model text, model text,
 duration_ms int, first_token_ms int, actual_cost numeric, request_type int,
 created_at timestamptz DEFAULT now(), api_key_id bigint DEFAULT 7,
 output_tokens int DEFAULT 0, inbound_endpoint text, billing_mode text
);
CREATE TEMP TABLE ops_error_logs (
 id bigint, group_id bigint, request_id text, client_request_id text, model text,
 status_code int, is_count_tokens bool, requested_model text, error_type text,
 created_at timestamptz DEFAULT now(), api_key_id bigint DEFAULT 7,
 inbound_endpoint text, request_type int
);
INSERT INTO usage_logs (id, group_id, request_id, requested_model, model, duration_ms, first_token_ms, actual_cost, request_type) VALUES
 (1, 1, 'client:ok', 'public', 'mapped', 800, 20, 1, 2),
 (2, 1, 'client:ok', 'public', 'mapped', 1000, 50, 1, 2),
 (3, 1, 'client:failed', NULL, 'public', 400, NULL, 0, 2),
 (4, 1, 'web_search:tool', NULL, 'public', 400, 15, 1, 2),
 (5, 1, 'client:cyber', NULL, 'public', 400, 15, 1, 4),
 (6, 2, 'client:other', NULL, 'public', 9000, 30, 1, 2),
 (7, 1, 'client:private', NULL, 'private', 500, 20, 1, 2),
 (8, 1, 'client:partial', NULL, 'public', 600, 15, 1, 2),
 (9, 1, 'gcache:create:x', NULL, 'public', 400, 15, 1, 2),
 (10, 1, 'client:placeholder', NULL, 'public', 400, 15, 0, 2);
INSERT INTO usage_logs (id, group_id, request_id, model, duration_ms, first_token_ms, actual_cost, output_tokens, inbound_endpoint, billing_mode) VALUES
 (11, 1, 'client:free', 'public', 200, 10, 0, 40, '/v1/responses', 'token'),
 (12, 1, 'client:image', 'public', 200, 10, 1, 40, NULL, 'image'),
 (13, 1, 'client:search', 'public', 200, 10, 1, 40, '/v1/web_search', 'token');
INSERT INTO ops_error_logs (id, group_id, request_id, client_request_id, model, status_code, is_count_tokens) VALUES
 (1, 1, 'rid', 'failed', 'public', 502, false),
 (2, 1, 'rid', 'failed', 'public', 503, false),
 (3, 1, 'rid2', 'partial', 'public', 500, false),
 (4, 1, 'recovered', NULL, 'public', 200, false),
 (5, 1, 'tokens', NULL, 'public', 400, true),
 (6, 2, 'other', NULL, 'public', 500, false),
 (7, 1, 'only-errors', NULL, 'offline', 500, false);
INSERT INTO ops_error_logs (id, group_id, request_id, model, status_code, is_count_tokens, inbound_endpoint)
 VALUES (9, 1, 'not-chat', 'public', 500, false, '/v1/videos');
INSERT INTO ops_error_logs (id, group_id, request_id, model, status_code, is_count_tokens, created_at)
 VALUES (8, 1, 'old', 'public', 500, false, now() - interval '25 hours');`)
	require.NoError(t, err)
	repo := &usageLogRepository{sql: tx}
	end := time.Now().UTC().Add(time.Minute)
	start := end.Add(-24 * time.Hour)
	models := []string{"public", "offline", "missing"}
	got, err := repo.GetChatModelMetrics(ctx, 1, models, start, end, true)
	require.NoError(t, err)
	require.Len(t, got, 2)
	require.Equal(t, "offline", got[0].Model)
	require.Zero(t, *got[0].SuccessRate)
	require.Nil(t, got[0].AvgMS)
	require.Nil(t, got[0].TTFTMS)
	require.Equal(t, "public", got[1].Model)
	// Two successes (paid, free), two failures (duplicate rows, partial billed stream).
	require.Equal(t, 0.5, *got[1].SuccessRate)
	require.Equal(t, 600.0, *got[1].AvgMS)
	require.Equal(t, 30.0, *got[1].TTFTMS)

	got, err = repo.GetChatModelMetrics(ctx, 1, models, start, end, false)
	require.NoError(t, err)
	require.Len(t, got, 1)
	require.Nil(t, got[0].SuccessRate)
	require.Equal(t, 600.0, *got[0].AvgMS)
}
