package sync

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pilot/core"
	httpapi "github.com/Wei-Shaw/sub2api/internal/pilot/http"
	"github.com/Wei-Shaw/sub2api/internal/pilot/storage"
)

// SnapshotCache 是 /v1/dispatch/select 的内存快照层。
//
// 设计目标：让热路径（select）完全不触碰数据库，只读内存中的候选快照。
// 后台 RefreshLoop 定期调用 DBLoader 全量重建内存快照；刷新失败时保留上一次
// 成功的快照，保证热路径不会因为数据库短暂抖动而中断。
//
// 线程安全：读取走 atomic.Pointer 指向不可变快照，写入（刷新）整体替换指针，
// 读和写互不阻塞。
type SnapshotCache struct {
	loader  DataLoader
	logger  *log.Logger
	now     func() time.Time
	current atomic.Pointer[snapshotState]
	// refreshTimeout 是单次刷新的最大耗时（问题8）。RefreshLoop 注入；
	// refreshOnce 用它给 LoadAll 加超时 ctx，超时则保留旧快照。
	refreshTimeout time.Duration
	refreshMu      sync.Mutex

	// mu 保护 lastErr。current 用 atomic.Pointer，无需此锁。
	mu      sync.Mutex
	lastErr string
}

// DataLoader 负责从数据库全量加载调度所需的内存结构。
// 实现见 db_loader.go；测试可注入 fake。
type DataLoader interface {
	// LoadAll 返回所有可调度分组的快照数据。任何 DB 错误都应作为 error 返回，
	// 由 SnapshotCache 决定是否沿用旧快照。
	LoadAll(ctx context.Context) (snapshotState, error)
}

// snapshotState 是某一时刻的不可变内存快照。
// 一旦构建完成永不被修改，通过 atomic.Pointer 整体替换发布。
type snapshotState struct {
	// groupByID 以 group_id 索引每个分组的快照。
	groupByID map[string]*groupSnapshot
	// clientTypes indexes only explicitly restricted accounts for host-side
	// paths that bypass /select (single-account groups and native fallback).
	clientTypes map[string]map[string]string
	// apiKeyToGroup 把 api_key_id 映射到 group_id。
	apiKeyToGroup map[string]string
	// runtimeConfig 是调度总开关等全局运行时配置。由后台刷新写入，/select 热路径只读内存。
	runtimeConfig httpapi.RuntimeConfigDTO
	// refreshedAt 是本次快照成功刷新的时间。
	refreshedAt time.Time
}

// groupSnapshot 是单个分组在内存中的候选与配置。
type groupSnapshot struct {
	groupID     string
	groupName   string
	groupConfig httpapi.GroupConfigDTO
	// candidates 按平台分组，避免 select 时再遍历切片做 platform 过滤。
	candidatesByPlatform map[string][]core.ChannelCandidate
}

// SnapshotStatus 暴露快照刷新状态，供运维/UI/healthz 观测。
type SnapshotStatus struct {
	Ready         bool      `json:"ready"`
	RefreshedAt   time.Time `json:"refreshed_at"`
	GroupCount    int       `json:"group_count"`
	Stale         bool      `json:"stale"`
	AgeSeconds    int64     `json:"age_seconds"`
	ExpiresAt     time.Time `json:"expires_at"`
	MaxAgeSeconds int64     `json:"max_age_seconds"`
	// LastError 记录最近一次刷新失败错误，空字符串表示最近一次刷新成功。
	LastError string `json:"last_error,omitempty"`
}

const maxSnapshotAge = 2 * time.Minute

// CacheConfig 控制 SnapshotCache 的行为。
type CacheConfig struct {
	// Set before publication when the embedded host manages the refresh loop.
	RefreshTimeout time.Duration
	// DataLoader 是 DB 读取实现，必填。
	DataLoader DataLoader
	// Logger 可选，缺省用 log.Default。
	Logger *log.Logger
	// Now 可选，缺省 time.Now，用于测试注入固定时间。
	Now func() time.Time
}

// NewSnapshotCache 构造一个空快照的缓存。调用方需在后台运行 RefreshLoop，
// 并在首次刷新成功前不要让 select 依赖它（Ready=false 时 Snapshot 返回空结果）。
func NewSnapshotCache(cfg CacheConfig) *SnapshotCache {
	if cfg.DataLoader == nil {
		panic("sync.NewSnapshotCache: DataLoader is required")
	}
	logger := cfg.Logger
	if logger == nil {
		logger = log.Default()
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	c := &SnapshotCache{loader: cfg.DataLoader, logger: logger, now: now, refreshTimeout: cfg.RefreshTimeout}
	c.current.Store(&snapshotState{
		groupByID:     map[string]*groupSnapshot{},
		apiKeyToGroup: map[string]string{},
		runtimeConfig: httpapi.RuntimeConfigDTO{DispatchEnabled: false},
		refreshedAt:   time.Time{},
	})
	return c
}

// Snapshot 实现 httpapi.SnapshotProvider，纯内存读取，零 DB 查询。
// 它是 /v1/dispatch/select 的数据入口；耗时应在微秒级。
func (c *SnapshotCache) Snapshot(_ context.Context, query httpapi.SnapshotQuery) (httpapi.ChannelSnapshot, error) {
	state := c.current.Load()
	if state == nil {
		return httpapi.ChannelSnapshot{}, nil
	}

	groupID := query.GroupID
	if groupID == "" && query.APIKeyID != "" {
		groupID = state.apiKeyToGroup[query.APIKeyID]
	}

	group := state.groupByID[groupID]
	if group == nil {
		return httpapi.ChannelSnapshot{GroupID: groupID, DispatchDisabled: !state.runtimeConfig.DispatchEnabled, OAuthPreference: core.OAuthPreferenceMode(state.runtimeConfig.DispatchOAuthPreference), GroupConfig: defaultGroupConfig(groupID), Candidates: []core.ChannelCandidate{}}, nil
	}

	candidates := group.candidatesByPlatform[query.Platform]
	if candidates == nil {
		candidates = []core.ChannelCandidate{}
	}
	// 复制一份返回，避免调用方修改内存快照。
	out := make([]core.ChannelCandidate, len(candidates))
	copy(out, candidates)
	return httpapi.ChannelSnapshot{GroupID: groupID, GroupName: group.groupName, DispatchDisabled: !state.runtimeConfig.DispatchEnabled, OAuthPreference: core.OAuthPreferenceMode(state.runtimeConfig.DispatchOAuthPreference), GroupConfig: group.groupConfig, Candidates: out}, nil
}

// AllowsClient never depends on a candidate being present in the snapshot.
// Newly added accounts and groups must stay usable before the next refresh.
func (c *SnapshotCache) AllowsClient(groupID, accountID, clientType string) bool {
	state := c.current.Load()
	if state == nil || !state.runtimeConfig.DispatchEnabled {
		return true
	}
	group := state.groupByID[groupID]
	if group == nil || (group.groupConfig.GroupID != "" && !group.groupConfig.Enabled) {
		return true
	}
	return core.ClientTypeMatches(clientType, state.clientTypes[groupID][accountID])
}

// Status 返回当前快照刷新状态（线程安全）。
func (c *SnapshotCache) Status() SnapshotStatus {
	state := c.current.Load()
	c.mu.Lock()
	lastErr := c.lastErr
	c.mu.Unlock()
	if state == nil {
		return SnapshotStatus{LastError: lastErr}
	}
	age := time.Duration(0)
	expiresAt := time.Time{}
	stale := false
	if !state.refreshedAt.IsZero() {
		age = c.now().Sub(state.refreshedAt)
		if age < 0 {
			age = 0
		}
		expiresAt = state.refreshedAt.Add(maxSnapshotAge)
		stale = age >= maxSnapshotAge
	}
	// Ready means "this process has a usable routing snapshot at all". Age is
	// reported separately through Stale/AgeSeconds so a refresh outage degrades
	// observability instead of turning into a dispatch outage.
	ready := !state.refreshedAt.IsZero()
	return SnapshotStatus{
		Ready:         ready,
		RefreshedAt:   state.refreshedAt,
		GroupCount:    len(state.groupByID),
		LastError:     lastErr,
		Stale:         stale,
		AgeSeconds:    int64(age / time.Second),
		ExpiresAt:     expiresAt,
		MaxAgeSeconds: int64(maxSnapshotAge / time.Second),
	}
}

// ApplyGroupConfig writes an acknowledged admin change through to the immutable
// routing snapshot. It must not wait for the next database-wide health refresh.
func (c *SnapshotCache) ApplyGroupConfig(config httpapi.GroupConfigDTO) {
	for {
		current := c.current.Load()
		if current == nil {
			return
		}
		next := *current
		next.groupByID = cloneGroupSnapshots(current.groupByID)
		group := next.groupByID[config.GroupID]
		if group == nil {
			return
		}
		updated := *group
		updated.groupConfig = config
		next.groupByID[config.GroupID] = &updated
		if c.current.CompareAndSwap(current, &next) {
			return
		}
	}
}

func (c *SnapshotCache) ApplyRuntimeConfig(config httpapi.RuntimeConfigDTO) {
	for {
		current := c.current.Load()
		if current == nil {
			return
		}
		next := *current
		next.runtimeConfig = config
		if c.current.CompareAndSwap(current, &next) {
			return
		}
	}
}

func (c *SnapshotCache) ApplyChannelScheduling(accountID string, enabled bool) {
	for {
		current := c.current.Load()
		if current == nil {
			return
		}
		next := *current
		next.groupByID = cloneGroupSnapshots(current.groupByID)
		changed := false
		for groupID, group := range next.groupByID {
			updated := *group
			updated.candidatesByPlatform = make(map[string][]core.ChannelCandidate, len(group.candidatesByPlatform))
			for platform, candidates := range group.candidatesByPlatform {
				copyOfCandidates := append([]core.ChannelCandidate(nil), candidates...)
				for index := range copyOfCandidates {
					if copyOfCandidates[index].AccountID == accountID {
						copyOfCandidates[index].Enabled = enabled
						changed = true
					}
				}
				updated.candidatesByPlatform[platform] = copyOfCandidates
			}
			next.groupByID[groupID] = &updated
		}
		if !changed || c.current.CompareAndSwap(current, &next) {
			return
		}
	}
}

func (c *SnapshotCache) ApplyChannelQuota(accountID string, blocked bool) {
	if !blocked {
		return
	}
	c.ApplyChannelScheduling(accountID, false)
}

func cloneGroupSnapshots(groups map[string]*groupSnapshot) map[string]*groupSnapshot {
	cloned := make(map[string]*groupSnapshot, len(groups))
	for groupID, group := range groups {
		cloned[groupID] = group
	}
	return cloned
}

func (c *SnapshotCache) SnapshotStatus() httpapi.SnapshotStatusDTO {
	status := c.Status()
	return httpapi.SnapshotStatusDTO{
		Ready:         status.Ready,
		RefreshedAt:   status.RefreshedAt,
		GroupCount:    status.GroupCount,
		LastError:     status.LastError,
		Stale:         status.Stale,
		AgeSeconds:    status.AgeSeconds,
		ExpiresAt:     status.ExpiresAt,
		MaxAgeSeconds: status.MaxAgeSeconds,
	}
}

// RefreshLoop 阻塞运行定期刷新，直到 ctx 取消。刷新间隔由 interval 控制。
// 首次刷新会立即执行一次，确保服务启动后能尽快 Ready。
//
// refreshTimeout 控制单次刷新的最大耗时（问题8）：超时则放弃本次刷新并保留
// 旧快照，避免一条慢查询拖垮整个刷新循环。<=0 时默认 5 秒。
func (c *SnapshotCache) RefreshLoop(ctx context.Context, interval, refreshTimeout time.Duration) error {
	if interval <= 0 {
		interval = 8 * time.Second
	}
	if refreshTimeout <= 0 {
		refreshTimeout = 5 * time.Second
	}
	c.refreshMu.Lock()
	c.refreshTimeout = refreshTimeout
	c.refreshMu.Unlock()
	// refreshWith records failures and keeps the previous snapshot. A
	// transient error must not stop retries on subsequent ticks.
	_ = c.refreshOnce(ctx)

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			_ = c.refreshOnce(ctx)
		}
	}
}

// Refresh 立即执行一次同步刷新，主要用于测试和手动触发。
func (c *SnapshotCache) Refresh(ctx context.Context) error {
	return c.refreshOnce(ctx)
}

func (c *SnapshotCache) refreshOnce(ctx context.Context) error {
	return c.refreshWith(ctx, nil)
}

// Reload publishes through a local coordinator. Unlike the periodic worker,
// a conflicting write is a visible failure, never a successful no-op.
func (c *SnapshotCache) Reload(ctx context.Context, publish func(func() error) error) error {
	if publish == nil {
		return fmt.Errorf("missing snapshot publisher")
	}
	return c.refreshWith(ctx, publish)
}

func (c *SnapshotCache) refreshWith(ctx context.Context, publish func(func() error) error) error {
	c.refreshMu.Lock()
	defer c.refreshMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	previous := c.current.Load()
	// 问题8：单次刷新加超时保护，慢查询不阻塞刷新循环，超时保留旧快照。
	timeout := c.refreshTimeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	refreshCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	loader := c.loader
	if db, ok := loader.(*DBLoader); publish != nil && ok {
		// Probe freshness and rolling metrics are mutable loader state. Stage
		// them separately so even a rejected reload leaves the worker alone.
		staged := NewDBLoader(db.db, db.now)
		staged.strict = true
		db.metricsMu.Lock()
		staged.metrics, staged.metricsLoadedAt = db.metrics, db.metricsLoadedAt
		db.metricsMu.Unlock()
		loader = staged
	}
	loaded, err := loader.LoadAll(refreshCtx)
	if err != nil {
		if publish != nil {
			return err
		}
		// 区分超时：ctx 原因导致的错误记录为超时，便于运维定位。
		if ctx.Err() == nil && refreshCtx.Err() != nil {
			c.recordError(fmt.Errorf("snapshot refresh timed out after %s (keeping previous snapshot): %w", timeout, err))
			c.logger.Printf("snapshot refresh timed out after %s (keeping previous snapshot): %v", timeout, err)
			return err
		}
		c.recordError(err)
		c.logger.Printf("snapshot refresh failed (keeping previous snapshot): %v", err)
		return err
	}
	if loaded.refreshedAt.IsZero() {
		loaded.refreshedAt = c.now()
	}
	loaded.clientTypes = make(map[string]map[string]string)
	for id, group := range loaded.groupByID {
		if group == nil {
			continue
		}
		for _, candidates := range group.candidatesByPlatform {
			for i := range candidates {
				candidate := &candidates[i]
				if candidate.ClientType != core.ClientTypeAny {
					if loaded.clientTypes[id] == nil {
						loaded.clientTypes[id] = make(map[string]string)
					}
					loaded.clientTypes[id][candidate.AccountID] = candidate.ClientType
				}
			}
		}
	}
	loadedPtr := loaded
	if publish != nil {
		if loaded.groupByID == nil || (loaded.runtimeConfig.ProbeEnabled && loaded.runtimeConfig.ProbeIntervalSeconds <= 0) {
			return fmt.Errorf("invalid routing snapshot")
		}
		for id, group := range loaded.groupByID {
			if id == "" || group == nil || group.groupID != id || group.groupConfig.GroupID != id {
				return fmt.Errorf("invalid routing group")
			}
		}
		applied := false
		err := publish(func() error {
			if err := refreshCtx.Err(); err != nil {
				return err
			}
			if !c.current.CompareAndSwap(previous, &loadedPtr) {
				return fmt.Errorf("routing snapshot changed during reload")
			}
			applied = true
			return nil
		})
		if err != nil {
			return err
		}
		if !applied {
			return fmt.Errorf("routing snapshot was not applied")
		}
		c.recordSuccess()
		return nil
	}
	// A concurrent admin edit or a quota suspension is newer than the data
	// this refresh started loading. Keep its copy until the next refresh.
	if !c.current.CompareAndSwap(previous, &loadedPtr) {
		return nil
	}
	c.recordSuccess()
	return nil
}

func (c *SnapshotCache) recordError(err error) {
	c.mu.Lock()
	c.lastErr = err.Error()
	c.mu.Unlock()
}

func (c *SnapshotCache) recordSuccess() {
	c.mu.Lock()
	c.lastErr = ""
	c.mu.Unlock()
}

func defaultGroupConfig(groupID string) httpapi.GroupConfigDTO {
	return httpapi.GroupConfigDTO{GroupID: groupID, Enabled: true, ForcedFallback: "smart", DispatchStrategy: string(core.DispatchStrategyStableFirst), IncludeNonStreamUsage: true}
}

// DBLoader 是 DataLoader 的生产实现，从 Sub2API/SubPilot 数据库全量加载。
// 它委托给已有的 *SnapshotProvider 复用单分组加载逻辑（accounts / channel
// configs / event metrics），避免重复实现和两份 SQL 漂移。
type DBLoader struct {
	provider *SnapshotProvider // 复用 adapters.go 里的单分组加载逻辑
	db       *sql.DB
	now      func() time.Time

	metricsMu       sync.Mutex
	metrics         map[string]map[string]eventMetric
	metricsLoadedAt time.Time
	metricsTTL      time.Duration
	strict          bool // Explicit reload only. Background refresh keeps its existing fallback.
	loadMetrics     func(context.Context) (map[string]map[string]eventMetric, error)
	// loadRecentMetrics 是 1h 实时层。它和 loadMetrics 一样可注入，测试才能在不连
	// 数据库的前提下验证"重查询降频、短窗口每次刷新"这两层到底有没有接上。
	loadRecentMetrics func(context.Context) (map[string]map[string]eventMetric, error)
}

// snapshotMetricsTTL 只闸住 24h 全量聚合这一层。5m/30m/1h 这些"决定要不要
// 切号"的窗口由 LoadAll 里的 1h 实时查询每次刷新覆盖，所以健康信号的新鲜度
// 不取决于这个 TTL。
const snapshotMetricsTTL = time.Minute

// NewDBLoader 构造基于数据库的加载器。
func NewDBLoader(db *sql.DB, now func() time.Time) *DBLoader {
	if now == nil {
		now = time.Now
	}
	loader := &DBLoader{
		provider:   NewSnapshotProvider(db, now),
		db:         db,
		now:        now,
		metricsTTL: snapshotMetricsTTL,
	}
	loader.loadMetrics = loader.provider.loadEventMetricsAll
	loader.loadRecentMetrics = loader.provider.loadRecentEventMetricsAll
	return loader
}

// loadMergedMetrics 组装调度器实际使用的指标：先取 24h 历史聚合（走 TTL 缓存），
// 再用 1h 实时结果覆盖短窗口。实时层失败时降级为纯历史值，绝不让短窗口的一次
// 查询抖动把整轮快照刷新打掉。
func (l *DBLoader) loadMergedMetrics(ctx context.Context) (map[string]map[string]eventMetric, error) {
	historical, err := l.loadSnapshotMetrics(ctx)
	if err != nil {
		return nil, err
	}
	if l.loadRecentMetrics == nil {
		return historical, nil
	}
	recent, err := l.loadRecentMetrics(ctx)
	if err != nil {
		if l.strict {
			return nil, err
		}
		// 保留 24h 缓存里的窗口值继续服务：信号旧一点，好过整轮刷新失败后调度器
		// 继续读一份更旧的快照。
		log.Printf("snapshot realtime metrics refresh failed, keeping cached windows: %v", err)
		return historical, nil
	}
	return mergeRealtimeMetrics(historical, recent), nil
}

func (l *DBLoader) loadSnapshotMetrics(ctx context.Context) (map[string]map[string]eventMetric, error) {
	l.metricsMu.Lock()
	defer l.metricsMu.Unlock()

	if l.metrics != nil && l.now().Sub(l.metricsLoadedAt) < l.metricsTTL {
		return l.metrics, nil
	}
	metrics, err := l.loadMetrics(ctx)
	if err != nil {
		return nil, err
	}
	l.metrics = metrics
	l.metricsLoadedAt = l.now()
	return metrics, nil
}

// LoadAll 遍历所有分组，为每个分组重建候选账号、分组配置与事件指标。
// 任何一步 DB 错误都会让本次刷新失败，由 SnapshotCache 决定沿用旧快照。
//
// 问题8 优化：24h 事件指标（含窗口 CTE，最重的查询）一次性全量聚合
// （loadEventMetricsAll），不再按分组循环各跑一次。accounts / channelConfigs
// 仍是轻量 IN 查询，保持 per-group 调用以复用 snapshotCore。
//
// 指标分两层刷新（见下方 LoadAll 主体注释）：24h 重查询走 metricsTTL 缓存，
// 1h 轻查询每次刷新都跑，短窗口以后者为准。
func (l *DBLoader) LoadAll(ctx context.Context) (snapshotState, error) {
	groups, apiKeyMap, err := l.loadGroupsAndAPIKeys(ctx)
	if err != nil {
		return snapshotState{}, err
	}
	runtimeConfig, err := l.provider.adminStore.GetRuntimeConfig(ctx)
	if err != nil {
		return snapshotState{}, err
	}
	// 探测恢复保鲜窗口必须跟着实际探测周期走：窗口短于周期时，健康账号会在
	// 两次探测之间被反复判为「未恢复」，既会抖动成隔离状态，也会把本可调度的
	// 便宜账号挡在健康候选之外。
	l.provider.setProbeRecoveryWindow(probeRecoveryFreshnessWindow(
		runtimeConfig.ProbeIntervalSeconds,
		runtimeConfig.ProbeImageIntervalSeconds,
	))

	// Route on final dispatch outcomes first, with usage/ops logs as a fallback
	// when the upstream cancels a request before it can call SubPilot's report
	// endpoint. The full query deduplicates by request id and source priority, so
	// an intermediate upstream retry is not counted when a final event exists.
	//
	// 指标刻意分成"历史"和"实时"两层，这是之前被合并丢掉的一层：
	//   historical = 24h 全量聚合（含窗口 CTE，最重的查询），用 metricsTTL 降频；
	//   recent     = 同一口径但只扫 1h，每次刷新都重跑，用它覆盖 5m/30m/1h 窗口。
	// 只跑 24h 那一层，等于每 8 秒都在为一次刷新付全量聚合的代价；只跑缓存
	// 那一层，则账号刚刚失败、调度器还在读一分钟前的窗口——"明明失败了却不切号"
	// 就是这么来的。两层叠加后：重查询降频，真正决定"要不要切号"的短窗口保持新鲜。
	allMetrics, err := l.loadMergedMetrics(ctx)
	if err != nil {
		return snapshotState{}, err
	}

	groupByID := make(map[string]*groupSnapshot, len(groups))
	for _, group := range groups {
		groupID := group.ID
		// groupID 已由 loadGroupsAndAPIKeys 解析，直接取预加载 metrics 的对应分组，
		// 通过闭包注入 snapshotCore，避免每个分组重复跑窗口 CTE。
		groupMetrics := allMetrics[groupID]
		snap, err := l.provider.snapshotCore(ctx, httpapi.SnapshotQuery{GroupID: groupID}, groupID, group.Name, func(httpapi.GroupConfigDTO) (map[string]eventMetric, error) {
			if groupMetrics == nil {
				return map[string]eventMetric{}, nil
			}
			return groupMetrics, nil
		})
		if err != nil {
			return snapshotState{}, err
		}
		candidatesByPlatform := make(map[string][]core.ChannelCandidate)
		for _, candidate := range snap.Candidates {
			platform := candidate.Platform
			candidatesByPlatform[platform] = append(candidatesByPlatform[platform], candidate)
		}
		groupByID[groupID] = &groupSnapshot{
			groupID:              groupID,
			groupName:            snap.GroupName,
			groupConfig:          snap.GroupConfig,
			candidatesByPlatform: candidatesByPlatform,
		}
	}

	return snapshotState{
		groupByID:     groupByID,
		apiKeyToGroup: apiKeyMap,
		runtimeConfig: runtimeConfig,
		refreshedAt:   l.now(),
	}, nil
}

// mergeRealtimeMetrics 把 1h 实时查询的结果覆盖到 24h 历史聚合之上。
//
// 覆盖范围是被严格限定的：只有"由最近事件推导出来的字段"才允许刷新，也就是
// 5m/30m/1h 三个窗口、延迟分位、连续失败/慢、最近成功/失败时间和探测恢复标志。
// 24h 累计字段（requests24h / successes24h / failures24h / degradedSuccesses24h /
// severeSlowSuccesses24h）必须保留历史值——实时查询只扫 1 小时，它算出来的
// "24h" 其实是 1h，覆盖过去会凭空把长期样本量砍掉，让成功率与错误率失真。
//
// 时间戳只允许"变新"：实时窗口里没有任何失败时不能把历史记录的失败时间抹成
// 零值，否则一次刷新就能让仍在冷却期里的账号看起来从没失败过。
func mergeRealtimeMetrics(historical, recent map[string]map[string]eventMetric) map[string]map[string]eventMetric {
	merged := make(map[string]map[string]eventMetric, len(historical)+len(recent))
	for groupID, accounts := range historical {
		merged[groupID] = make(map[string]eventMetric, len(accounts))
		for accountID, metric := range accounts {
			merged[groupID][accountID] = metric
		}
	}
	for groupID, accounts := range recent {
		if merged[groupID] == nil {
			merged[groupID] = make(map[string]eventMetric, len(accounts))
		}
		for accountID, realtime := range accounts {
			metric := merged[groupID][accountID]
			metric.metrics5m = realtime.metrics5m
			metric.metrics30m = realtime.metrics30m
			metric.metrics1h = realtime.metrics1h
			if realtime.p50MS.Valid {
				metric.p50MS = realtime.p50MS
			}
			if realtime.p90MS.Valid {
				metric.p90MS = realtime.p90MS
			}
			metric.consecutiveFailures = realtime.consecutiveFailures
			metric.consecutiveSlow = realtime.consecutiveSlow
			if realtime.lastSuccessAt.Valid {
				metric.lastSuccessAt = realtime.lastSuccessAt
			}
			// 最近失败时间与它对应的错误类型是一对，必须同进同退：只更新其中
			// 一个会让"冷却到什么时候"和"因为什么错误冷却"互相矛盾。
			if realtime.lastFailureAt.Valid {
				metric.lastErrorType = realtime.lastErrorType
				metric.lastFailureAt = realtime.lastFailureAt
			}
			// 探测恢复标志允许被实时层直接覆盖：实时查询同样以探测事件为准，
			// 而"一小时内有真实流量、却一次探测都没有"本身就说明探测链路停了，
			// 这时保留历史里的 true 等于用旧证据放行一个没人验证过的账号。
			metric.probeRecoveryReady = realtime.probeRecoveryReady
			merged[groupID][accountID] = metric
		}
	}
	return merged
}

// loadGroupsAndAPIKeys 一次性加载所有 group 元数据和 api_key_id→group_id 映射。
func (l *DBLoader) loadGroupsAndAPIKeys(ctx context.Context) ([]storage.Sub2APIGroup, map[string]string, error) {
	groupRows, err := l.db.QueryContext(ctx, `SELECT id::text, COALESCE(name, '') FROM groups WHERE deleted_at IS NULL ORDER BY id`)
	if err != nil {
		return nil, nil, err
	}
	var groups []storage.Sub2APIGroup
	for groupRows.Next() {
		var group storage.Sub2APIGroup
		if err := groupRows.Scan(&group.ID, &group.Name); err != nil {
			_ = groupRows.Close()
			return nil, nil, err
		}
		groups = append(groups, group)
	}
	if err := groupRows.Err(); err != nil {
		_ = groupRows.Close()
		return nil, nil, err
	}
	_ = groupRows.Close()

	// api_keys.group_id 允许为 NULL（后台建的"无分组"密钥，2026-09-27 就出现过一条：
	// id=206 name=modjing user=78）。直接 group_id::text 会在扫描时抛
	// "converting NULL to string is unsupported"，让整个快照刷新失败——
	// 后果是调度器一直用旧快照、新容器永远 ready 不了。这里显式兜成空串，
	// 让"密钥存在但无分组"与"未知密钥"一样按无分组处理。
	keyRows, err := l.db.QueryContext(ctx, `SELECT id::text, COALESCE(group_id::text, '') FROM api_keys`)
	if err != nil {
		return nil, nil, err
	}
	apiKeyMap := make(map[string]string)
	for keyRows.Next() {
		var keyID, groupID string
		if err := keyRows.Scan(&keyID, &groupID); err != nil {
			_ = keyRows.Close()
			return nil, nil, err
		}
		apiKeyMap[keyID] = groupID
	}
	if err := keyRows.Err(); err != nil {
		_ = keyRows.Close()
		return nil, nil, err
	}
	_ = keyRows.Close()

	return groups, apiKeyMap, nil
}
