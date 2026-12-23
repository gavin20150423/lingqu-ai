package sync

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pilot/core"
	httpapi "github.com/Wei-Shaw/sub2api/internal/pilot/http"
)

// fakeLoader 是可控的 DataLoader，用于在不依赖真实 DB 的情况下验证缓存行为。
type fakeLoader struct {
	state     snapshotState
	err       error
	loadCount int
}

func (f *fakeLoader) LoadAll(_ context.Context) (snapshotState, error) {
	f.loadCount++
	if f.err != nil {
		return snapshotState{}, f.err
	}
	return f.state, nil
}

func TestSnapshotClientAccessOnlyAppliesExplicitRestrictions(t *testing.T) {
	loader := &fakeLoader{state: snapshotState{
		runtimeConfig: httpapi.RuntimeConfigDTO{DispatchEnabled: true},
		groupByID: map[string]*groupSnapshot{
			"7": {
				groupConfig: httpapi.GroupConfigDTO{GroupID: "7", Enabled: true},
				candidatesByPlatform: map[string][]core.ChannelCandidate{
					"anthropic": {{AccountID: "11", ClientType: core.ClientTypeClaudeCode}, {AccountID: "12"}},
				},
			},
		},
	}}
	c := NewSnapshotCache(CacheConfig{DataLoader: loader})
	allowed := func() bool { return c.AllowsClient("7", "11", core.ClientTypeNormal) }
	if !allowed() {
		t.Fatal("cold snapshot must not block account")
	}
	if err := c.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if allowed() || !c.AllowsClient("7", "11", core.ClientTypeClaudeCode) ||
		!c.AllowsClient("7", "12", core.ClientTypeNormal) || !c.AllowsClient("7", "13", core.ClientTypeNormal) ||
		!c.AllowsClient("8", "11", core.ClientTypeNormal) {
		t.Fatal("client restriction applied outside the configured account")
	}
	c.ApplyGroupConfig(httpapi.GroupConfigDTO{GroupID: "7", Enabled: false})
	if !allowed() {
		t.Fatal("disabled group must retain native behavior")
	}
	c.ApplyGroupConfig(httpapi.GroupConfigDTO{GroupID: "7", Enabled: true})
	if allowed() {
		t.Fatal("enabled group should use configured restrictions again")
	}
	c.ApplyRuntimeConfig(httpapi.RuntimeConfigDTO{DispatchEnabled: false})
	if !allowed() {
		t.Fatal("disabled dispatch must retain native behavior")
	}
	loader.state.groupByID = map[string]*groupSnapshot{"7": {}}
	if err := c.Refresh(context.Background()); err != nil || !allowed() {
		t.Fatalf("removed tag must not persist on refresh: %v", err)
	}
}

func TestDBLoaderCachesSnapshotMetricsForOneMinute(t *testing.T) {
	now := time.Date(2026, 7, 20, 12, 0, 0, 0, time.UTC)
	calls := 0
	loader := &DBLoader{
		now:        func() time.Time { return now },
		metricsTTL: snapshotMetricsTTL,
		loadMetrics: func(context.Context) (map[string]map[string]eventMetric, error) {
			calls++
			return map[string]map[string]eventMetric{"1": {"2": {requests24h: calls}}}, nil
		},
	}

	first, err := loader.loadSnapshotMetrics(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(59 * time.Second)
	second, err := loader.loadSnapshotMetrics(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 || first["1"]["2"].requests24h != second["1"]["2"].requests24h {
		t.Fatalf("metrics should be reused within TTL: calls=%d first=%v second=%v", calls, first, second)
	}

	now = now.Add(2 * time.Second)
	third, err := loader.loadSnapshotMetrics(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 || third["1"]["2"].requests24h != 2 {
		t.Fatalf("metrics should refresh after TTL: calls=%d third=%v", calls, third)
	}
}

// TestLoadMergedMetricsRefreshesRealtimeLayerEveryCall 锁住两层指标的核心契约：
// 24h 全量聚合在 TTL 内只跑一次（保护数据库），而 1h 实时层每次刷新都重跑，
// 并且它覆盖短窗口、不动 24h 累计值。
func TestLoadMergedMetricsRefreshesRealtimeLayerEveryCall(t *testing.T) {
	now := time.Date(2026, 7, 20, 12, 0, 0, 0, time.UTC)
	historicalCalls := 0
	recentCalls := 0
	loader := &DBLoader{
		now:        func() time.Time { return now },
		metricsTTL: snapshotMetricsTTL,
		loadMetrics: func(context.Context) (map[string]map[string]eventMetric, error) {
			historicalCalls++
			return map[string]map[string]eventMetric{
				"group-a": {"acct-1": {requests24h: 100, successes24h: 95, failures24h: 5, metrics5m: core.WindowMetrics{Requests: 1, Failures: 1}}},
			}, nil
		},
		loadRecentMetrics: func(context.Context) (map[string]map[string]eventMetric, error) {
			recentCalls++
			// 实时层只扫 1 小时：它的 requests24h 其实是 1h，绝不能覆盖历史值。
			return map[string]map[string]eventMetric{
				"group-a": {"acct-1": {requests24h: 4, metrics5m: core.WindowMetrics{Requests: 2, Failures: 2}}},
			}, nil
		},
	}

	if _, err := loader.loadMergedMetrics(context.Background()); err != nil {
		t.Fatal(err)
	}
	now = now.Add(5 * time.Second)
	second, err := loader.loadMergedMetrics(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if historicalCalls != 1 {
		t.Fatalf("24h aggregation must stay cached inside the TTL: calls=%d", historicalCalls)
	}
	if recentCalls != 2 {
		t.Fatalf("realtime layer must refresh on every call: calls=%d", recentCalls)
	}
	metric := second["group-a"]["acct-1"]
	if metric.requests24h != 100 || metric.successes24h != 95 || metric.failures24h != 5 {
		t.Fatalf("realtime overlay must not clobber 24h totals: %+v", metric)
	}
	if metric.metrics5m.Requests != 2 || metric.metrics5m.Failures != 2 {
		t.Fatalf("realtime overlay must refresh short windows: %+v", metric.metrics5m)
	}
}

// TestLoadMergedMetricsFallsBackToHistoricalWindows 证明实时层查询失败只让信号
// 变旧，不会让整轮快照刷新失败（那会让调度器继续读更旧的快照）。
func TestLoadMergedMetricsFallsBackToHistoricalWindows(t *testing.T) {
	now := time.Date(2026, 7, 20, 12, 0, 0, 0, time.UTC)
	loader := &DBLoader{
		now:        func() time.Time { return now },
		metricsTTL: snapshotMetricsTTL,
		loadMetrics: func(context.Context) (map[string]map[string]eventMetric, error) {
			return map[string]map[string]eventMetric{
				"group-a": {"acct-1": {requests24h: 10, metrics5m: core.WindowMetrics{Requests: 3, Failures: 1}}},
			}, nil
		},
		loadRecentMetrics: func(context.Context) (map[string]map[string]eventMetric, error) {
			return nil, errors.New("realtime query timeout")
		},
	}

	merged, err := loader.loadMergedMetrics(context.Background())
	if err != nil {
		t.Fatalf("realtime failure must not fail the refresh: %v", err)
	}
	if merged["group-a"]["acct-1"].metrics5m.Requests != 3 {
		t.Fatalf("cached historical windows must survive: %+v", merged["group-a"]["acct-1"])
	}
}

func TestMergeRealtimeMetricsKeepsHistoricalAndRefreshesRecentWindows(t *testing.T) {
	historical := map[string]map[string]eventMetric{
		"group-a": {"acct-1": {requests24h: 100, successes24h: 95, failures24h: 5, metrics30m: core.WindowMetrics{Requests: 3}, metrics1h: core.WindowMetrics{Requests: 4}, p50MS: sql.NullInt64{Int64: 9000, Valid: true}, p90MS: sql.NullInt64{Int64: 12000, Valid: true}}},
	}
	recent := map[string]map[string]eventMetric{
		"group-a": {"acct-1": {metrics5m: core.WindowMetrics{Requests: 2, Successes: 1, Failures: 1}, metrics30m: core.WindowMetrics{Requests: 8, Successes: 7, Failures: 1}, metrics1h: core.WindowMetrics{Requests: 12, Successes: 11, Failures: 1}, p50MS: sql.NullInt64{Int64: 900, Valid: true}, p90MS: sql.NullInt64{Int64: 1200, Valid: true}, consecutiveFailures: 1}},
	}

	merged := mergeRealtimeMetrics(historical, recent)["group-a"]["acct-1"]
	if merged.requests24h != 100 || merged.successes24h != 95 || merged.failures24h != 5 {
		t.Fatalf("historical metrics changed: %+v", merged)
	}
	if merged.metrics5m.Requests != 2 || merged.metrics30m.Requests != 8 || merged.metrics1h.Requests != 12 || merged.consecutiveFailures != 1 {
		t.Fatalf("recent metrics were not refreshed: %+v", merged)
	}
	if !merged.p50MS.Valid || merged.p50MS.Int64 != 900 || !merged.p90MS.Valid || merged.p90MS.Int64 != 1200 {
		t.Fatalf("recent latency percentiles were not refreshed: %+v", merged)
	}
}

func newSnapshotWithGroup(groupID string, candidates ...core.ChannelCandidate) snapshotState {
	return newSnapshotWithNamedGroup(groupID, groupID, candidates...)
}

func newSnapshotWithNamedGroup(groupID, groupName string, candidates ...core.ChannelCandidate) snapshotState {
	byPlatform := map[string][]core.ChannelCandidate{}
	for _, c := range candidates {
		byPlatform[c.Platform] = append(byPlatform[c.Platform], c)
	}
	return snapshotState{
		groupByID: map[string]*groupSnapshot{
			groupID: {
				groupID:              groupID,
				groupName:            groupName,
				groupConfig:          defaultGroupConfig(groupID),
				candidatesByPlatform: byPlatform,
			},
		},
		apiKeyToGroup: map[string]string{"key-1": groupID},
		refreshedAt:   time.Date(2026, 6, 13, 12, 0, 0, 0, time.UTC),
	}
}

func TestSnapshotCacheReturnsGroupNameFromMemory(t *testing.T) {
	loader := &fakeLoader{state: newSnapshotWithNamedGroup("group-a", "速度专线", candidate("acct-1", "openai"))}
	cache := NewSnapshotCache(CacheConfig{
		DataLoader: loader,
		Now:        func() time.Time { return time.Date(2026, 6, 13, 12, 0, 0, 0, time.UTC) },
	})
	if err := cache.Refresh(context.Background()); err != nil {
		t.Fatalf("initial refresh: %v", err)
	}

	got, err := cache.Snapshot(context.Background(), httpapi.SnapshotQuery{GroupID: "group-a", Platform: "openai"})
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if got.GroupName != "速度专线" {
		t.Fatalf("group name = %q, want 速度专线", got.GroupName)
	}
}

func candidate(id, platform string) core.ChannelCandidate {
	return core.ChannelCandidate{
		AccountID:      id,
		Name:           id,
		Platform:       platform,
		GroupIDs:       []string{"group-a"},
		Enabled:        true,
		HealthStatus:   core.HealthHealthy,
		MaxConcurrency: 10,
		Requests24h:    100,
		SuccessRate24h: 0.99,
		ErrorRate24h:   0.01,
	}
}

// TestSnapshotCacheServesFromMemoryWithoutDB 证明 Snapshot 热路径完全不触发
// DataLoader（即不查 DB）。首次 Refresh 后，多次 Snapshot 调用都不会增加
// loadCount，说明读路径零 DB。
func TestSnapshotCacheServesFromMemoryWithoutDB(t *testing.T) {
	loader := &fakeLoader{state: newSnapshotWithGroup("group-a",
		candidate("acct-1", "openai"),
		candidate("acct-2", "anthropic"),
	)}
	cache := NewSnapshotCache(CacheConfig{
		DataLoader: loader,
		Now:        func() time.Time { return time.Date(2026, 6, 13, 12, 0, 0, 0, time.UTC) },
	})
	if err := cache.Refresh(context.Background()); err != nil {
		t.Fatalf("initial refresh: %v", err)
	}
	loadsAfterRefresh := loader.loadCount

	// 连续读多次，证明读路径不再触发 loader。
	for i := 0; i < 10; i++ {
		got, err := cache.Snapshot(context.Background(), httpapi.SnapshotQuery{
			GroupID:  "group-a",
			Platform: "openai",
		})
		if err != nil {
			t.Fatalf("Snapshot[%d]: %v", i, err)
		}
		if len(got.Candidates) != 1 || got.Candidates[0].AccountID != "acct-1" {
			t.Fatalf("Snapshot[%d] candidates = %+v", i, got.Candidates)
		}
	}
	if loader.loadCount != loadsAfterRefresh {
		t.Fatalf("read path triggered loader: loadCount=%d, want %d (must be zero DB on hot path)",
			loader.loadCount, loadsAfterRefresh)
	}
}

func TestSnapshotCacheExposesRuntimeDispatchDisabledFromMemory(t *testing.T) {
	state := newSnapshotWithGroup("group-a", candidate("acct-1", "openai"))
	state.runtimeConfig = httpapi.RuntimeConfigDTO{DispatchEnabled: false}
	loader := &fakeLoader{state: state}
	cache := NewSnapshotCache(CacheConfig{DataLoader: loader})
	if err := cache.Refresh(context.Background()); err != nil {
		t.Fatalf("refresh: %v", err)
	}

	got, err := cache.Snapshot(context.Background(), httpapi.SnapshotQuery{
		GroupID:  "group-a",
		Platform: "openai",
	})
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if !got.DispatchDisabled {
		t.Fatalf("DispatchDisabled = false, want true")
	}
	if len(got.Candidates) != 1 {
		t.Fatalf("snapshot should preserve candidates for observability, got %+v", got.Candidates)
	}
	if loader.loadCount != 1 {
		t.Fatalf("Snapshot should not reload runtime config, loadCount=%d", loader.loadCount)
	}
}

// TestSnapshotCacheKeepsPreviousSnapshotOnDBFailure 证明 DB 抖动时缓存沿用上一次
// 成功快照，select 不会中断也不会报错。
func TestSnapshotCacheKeepsPreviousSnapshotOnDBFailure(t *testing.T) {
	now := time.Date(2026, 6, 13, 12, 0, 0, 0, time.UTC)
	loader := &fakeLoader{state: newSnapshotWithGroup("group-a", candidate("acct-1", "openai"))}
	cache := NewSnapshotCache(CacheConfig{DataLoader: loader, Now: func() time.Time { return now }})
	if err := cache.Refresh(context.Background()); err != nil {
		t.Fatalf("initial refresh: %v", err)
	}

	// 模拟 DB 故障：后续刷新全部失败。
	loader.err = errors.New("db connection refused")
	if err := cache.Refresh(context.Background()); err == nil {
		t.Fatalf("expected refresh error when loader fails")
	}

	// 读路径仍应返回上一次成功快照。
	got, err := cache.Snapshot(context.Background(), httpapi.SnapshotQuery{
		GroupID:  "group-a",
		Platform: "openai",
	})
	if err != nil {
		t.Fatalf("Snapshot during DB outage should not error: %v", err)
	}
	if len(got.Candidates) != 1 || got.Candidates[0].AccountID != "acct-1" {
		t.Fatalf("stale snapshot should still return acct-1, got %+v", got.Candidates)
	}

	// 状态应记录最近一次错误。
	status := cache.Status()
	if status.LastError == "" {
		t.Fatalf("Status.LastError should be set after a failed refresh, got %+v", status)
	}
	if !status.Ready {
		t.Fatalf("Status.Ready should stay true during the short outage grace period")
	}

	now = now.Add(maxSnapshotAge)
	staleStatus := cache.Status()
	// Ready means "a routing snapshot has loaded at least once". Age is reported
	// separately so an expired snapshot degrades observability through Stale
	// instead of turning a slow refresh into a dispatch outage.
	if !staleStatus.Ready {
		t.Fatal("Status.Ready should stay true once a snapshot has loaded, even past the grace period")
	}
	if !staleStatus.Stale || staleStatus.AgeSeconds != int64(maxSnapshotAge/time.Second) {
		t.Fatalf("stale status should expose snapshot age: %+v", staleStatus)
	}
	if staleStatus.ExpiresAt.IsZero() || staleStatus.MaxAgeSeconds != int64(maxSnapshotAge/time.Second) {
		t.Fatalf("stale status should expose expiry metadata: %+v", staleStatus)
	}
}

func TestSnapshotCacheAppliesGroupConfigImmediately(t *testing.T) {
	now := time.Date(2026, 6, 13, 12, 0, 0, 0, time.UTC)
	loader := &fakeLoader{state: newSnapshotWithGroup("group-a", candidate("acct-1", "openai"), candidate("acct-2", "openai"))}
	cache := NewSnapshotCache(CacheConfig{DataLoader: loader, Now: func() time.Time { return now }})
	if err := cache.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}

	config := defaultGroupConfig("group-a")
	config.ForcedAccountID = "acct-2"
	config.ForcedFallback = "reject"
	cache.ApplyGroupConfig(config)

	snapshot, err := cache.Snapshot(context.Background(), httpapi.SnapshotQuery{GroupID: "group-a", Platform: "openai"})
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.GroupConfig.ForcedAccountID != "acct-2" || snapshot.GroupConfig.ForcedFallback != "reject" {
		t.Fatalf("group config was not applied immediately: %+v", snapshot.GroupConfig)
	}
}

// TestSnapshotCacheResolvesAPIKeyToGroup 证明 api_key_id 走内存映射解析到 group。
func TestSnapshotCacheResolvesAPIKeyToGroup(t *testing.T) {
	loader := &fakeLoader{state: newSnapshotWithGroup("group-a", candidate("acct-1", "openai"))}
	cache := NewSnapshotCache(CacheConfig{DataLoader: loader})
	if err := cache.Refresh(context.Background()); err != nil {
		t.Fatalf("refresh: %v", err)
	}

	got, err := cache.Snapshot(context.Background(), httpapi.SnapshotQuery{
		APIKeyID: "key-1",
		Platform: "openai",
	})
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if got.GroupID != "group-a" {
		t.Fatalf("GroupID = %q, want group-a (resolved via in-memory api_key map)", got.GroupID)
	}
}

// TestSnapshotCacheFiltersByPlatform 证明缓存按平台分组，只返回匹配平台的候选。
func TestSnapshotCacheFiltersByPlatform(t *testing.T) {
	loader := &fakeLoader{state: newSnapshotWithGroup("group-a",
		candidate("acct-openai", "openai"),
		candidate("acct-claude", "anthropic"),
	)}
	cache := NewSnapshotCache(CacheConfig{DataLoader: loader})
	if err := cache.Refresh(context.Background()); err != nil {
		t.Fatalf("refresh: %v", err)
	}

	got, err := cache.Snapshot(context.Background(), httpapi.SnapshotQuery{
		GroupID:  "group-a",
		Platform: "anthropic",
	})
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if len(got.Candidates) != 1 || got.Candidates[0].AccountID != "acct-claude" {
		t.Fatalf("platform filter failed: %+v", got.Candidates)
	}
}

// TestSnapshotCacheReturnsEmptyForUnknownGroup 证明未知分组返回空候选且不报错，
// 不影响 Sub2API fail-open 行为。
func TestSnapshotCacheReturnsEmptyForUnknownGroup(t *testing.T) {
	loader := &fakeLoader{state: newSnapshotWithGroup("group-a", candidate("acct-1", "openai"))}
	cache := NewSnapshotCache(CacheConfig{DataLoader: loader})
	if err := cache.Refresh(context.Background()); err != nil {
		t.Fatalf("refresh: %v", err)
	}

	got, err := cache.Snapshot(context.Background(), httpapi.SnapshotQuery{
		GroupID:  "does-not-exist",
		Platform: "openai",
	})
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if len(got.Candidates) != 0 {
		t.Fatalf("unknown group should return zero candidates, got %+v", got.Candidates)
	}
}

// TestSnapshotCacheSnapshotDoesNotMutateInternalState 证明 Snapshot 返回的是候选的
// 副本，调用方修改不会污染内存快照。
func TestSnapshotCacheSnapshotDoesNotMutateInternalState(t *testing.T) {
	loader := &fakeLoader{state: newSnapshotWithGroup("group-a", candidate("acct-1", "openai"))}
	cache := NewSnapshotCache(CacheConfig{DataLoader: loader})
	if err := cache.Refresh(context.Background()); err != nil {
		t.Fatalf("refresh: %v", err)
	}

	got, _ := cache.Snapshot(context.Background(), httpapi.SnapshotQuery{
		GroupID: "group-a", Platform: "openai",
	})
	got.Candidates[0].AccountID = "tampered"

	again, _ := cache.Snapshot(context.Background(), httpapi.SnapshotQuery{
		GroupID: "group-a", Platform: "openai",
	})
	if again.Candidates[0].AccountID != "acct-1" {
		t.Fatalf("internal snapshot was mutated by caller: %+v", again.Candidates)
	}
}
