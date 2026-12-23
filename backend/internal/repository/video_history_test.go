package repository

import (
	"context"
	"database/sql"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

func TestVideoHistoryIndexMigration(t *testing.T) {
	raw, err := migrations.FS.ReadFile(videoHistoryIndexMigration)
	require.NoError(t, err)
	nonTx, err := validateMigrationExecutionMode(videoHistoryIndexMigration, string(raw))
	require.NoError(t, err)
	require.True(t, nonTx)
	require.Contains(t, string(raw), "CONCURRENTLY IF NOT EXISTS "+videoHistoryIndex)
	require.Contains(t, string(raw), "ON video_jobs (user_id, created_at DESC, id DESC)")
}

func TestVideoHistoryAccountScopeAndFilters(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`
		CREATE TABLE api_keys(id INTEGER PRIMARY KEY, user_id INTEGER, status TEXT, group_id INTEGER, deleted_at DATETIME);
		INSERT INTO api_keys VALUES
		  (1, 10, 'active', 1, NULL), (2, 10, 'inactive', 1, NULL),
		  (3, 10, 'active', 1, CURRENT_TIMESTAMP), (4, 10, 'active', NULL, NULL), (5, 20, 'active', 1, NULL);
		CREATE TABLE video_jobs(
		  id INTEGER PRIMARY KEY, user_id INTEGER, api_key_id INTEGER, status TEXT, job_id TEXT, model TEXT,
		  account_id INTEGER DEFAULT 1, upstream_job_id TEXT DEFAULT 'internal', resolution TEXT DEFAULT '720p',
		  duration INTEGER DEFAULT 4, aspect_ratio TEXT DEFAULT '16:9', amount REAL DEFAULT 1.5,
		  currency TEXT DEFAULT 'USD', settlement_status TEXT DEFAULT 'held',
		  created_at DATETIME DEFAULT CURRENT_TIMESTAMP, updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		  finished_at DATETIME, upstream_response TEXT DEFAULT '{"detail":"private"}'
		);
		INSERT INTO video_jobs(id,user_id,api_key_id,status,job_id,model) VALUES
		  (1, 10, 1, 'pending', 'job_A', 'text'),
		  (2, 10, 1, 'running', 'job_B', 'text'),
		  (3, 10, 2, 'settling', 'job_C', 'M%_!'),
		  (4, 10, 3, 'failed', 'job_D', 'M%_!'),
		  (5, 10, 4, 'canceled', 'job_E', 'Mxyz!'),
		  (6, 10, 5, 'completed', 'job_F', 'Mabc!'),
		  (7, 20, 5, 'completed', 'job_G', 'M%_!');
	`)
	require.NoError(t, err)
	repo := NewVideoRepository(db)
	list := func(f service.VideoHistoryFilter) service.VideoHistoryPage {
		t.Helper()
		page, err := repo.ListVideoHistory(context.Background(), 10, f)
		require.NoError(t, err)
		return page
	}
	all := list(service.VideoHistoryFilter{Page: 1, PageSize: 24, Status: "all"})
	require.Equal(t, service.VideoHistoryCounts{All: 6, Active: 3, Completed: 1, Canceled: 1, Failed: 1}, all.Counts)
	require.Len(t, all.Items, 6)
	for i, item := range all.Items {
		require.Equal(t, int64(10), item.Job.UserID)
		require.Equal(t, i >= 4, item.Accessible)
		require.Equal(t, item.Job.Status == "failed", len(item.Job.UpstreamResponse) > 0)
	}
	active := list(service.VideoHistoryFilter{Page: 2, PageSize: 1, Status: "active"})
	require.Equal(t, all.Counts, active.Counts)
	require.Len(t, active.Items, 1)
	require.Equal(t, "job_B", active.Items[0].Job.JobID)
	matched := list(service.VideoHistoryFilter{Page: 1, PageSize: 24, Status: "failed", Search: "m%_!"})
	require.Equal(t, service.VideoHistoryCounts{All: 2, Active: 1, Failed: 1}, matched.Counts)
	require.Len(t, matched.Items, 1)
	require.Equal(t, "job_D", matched.Items[0].Job.JobID)
	byID := list(service.VideoHistoryFilter{Page: 1, PageSize: 24, Search: "Ob_a", APIKeyID: 1})
	require.Len(t, byID.Items, 1)
	require.Equal(t, "job_A", byID.Items[0].Job.JobID)
	wrongKey := list(service.VideoHistoryFilter{Page: 1, PageSize: 24, Search: "job_A", APIKeyID: 2})
	require.Empty(t, wrongKey.Items)
	require.Zero(t, wrongKey.Counts)
	empty := list(service.VideoHistoryFilter{Page: 7, PageSize: 1, Status: "all"})
	require.Empty(t, empty.Items)
	require.Equal(t, all.Counts, empty.Counts)
}
