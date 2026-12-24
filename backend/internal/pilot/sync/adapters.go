package sync

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"sort"
	"strconv"
	"strings"
	stdsync "sync"
	"sync/atomic"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pilot/core"
	httpapi "github.com/Wei-Shaw/sub2api/internal/pilot/http"
	"github.com/Wei-Shaw/sub2api/internal/pilot/storage"
)

type SnapshotProvider struct {
	sub2api    *storage.Sub2APIRepository
	adminStore *AdminStore
	db         *sql.DB
	now        func() time.Time
	// probeRecoveryWindow 是「最近一次探测成功」仍被视为恢复证据的最大年龄。
	// 由 DBLoader 在每次全量刷新时按运行时探测周期写入；单分组路径只读默认值。
	probeRecoveryWindow atomic.Int64
}

const (
	// probeRecoveryFreshnessFloor 是探测恢复证据的最小保鲜窗口。默认探测周期为
	// 15 分钟、图片探测为 20 分钟，若窗口短于周期，账号会在两次探测之间被判为
	// 「未恢复」，出现健康/隔离周期性抖动。因此窗口至少覆盖一次完整的探测周期。
	probeRecoveryFreshnessFloor = 20 * time.Minute
	// probeRecoveryFreshnessSlack 为探测调度抖动、单次探测耗时和写库延迟留出余量。
	probeRecoveryFreshnessSlack = 5 * time.Minute
)

// probeRecoveryFreshnessWindow 根据配置的探测周期（秒）计算探测恢复保鲜窗口。
// 取所有传入周期中的最大值，保证每个分组/渠道的探测节奏都能覆盖到。
func probeRecoveryFreshnessWindow(intervalSeconds ...int) time.Duration {
	longest := 0
	for _, seconds := range intervalSeconds {
		if seconds > longest {
			longest = seconds
		}
	}
	window := time.Duration(longest)*time.Second + probeRecoveryFreshnessSlack
	if window < probeRecoveryFreshnessFloor {
		window = probeRecoveryFreshnessFloor
	}
	return window
}

func (p *SnapshotProvider) setProbeRecoveryWindow(window time.Duration) {
	p.probeRecoveryWindow.Store(int64(window))
}

func (p *SnapshotProvider) probeRecoveryFreshness() time.Duration {
	window := time.Duration(p.probeRecoveryWindow.Load())
	if window <= 0 {
		return probeRecoveryFreshnessFloor
	}
	return window
}

func NewSnapshotProvider(db *sql.DB, now func() time.Time) *SnapshotProvider {
	if now == nil {
		now = time.Now
	}
	return &SnapshotProvider{
		sub2api:    storage.NewSub2APIRepository(db),
		adminStore: NewAdminStore(db),
		db:         db,
		now:        now,
	}
}

func (p *SnapshotProvider) Snapshot(ctx context.Context, query httpapi.SnapshotQuery) (httpapi.ChannelSnapshot, error) {
	group, err := p.sub2api.ResolveGroup(ctx, query.APIKeyID, query.GroupID)
	if err != nil {
		return httpapi.ChannelSnapshot{}, err
	}
	// metrics 通过回调在 channelConfigs 查询之后加载，保持与重构前一致的查询顺序
	//（groupConfig → accounts → channelConfigs → events），避免破坏 sqlmock 顺序断言。
	return p.snapshotCore(ctx, query, group.ID, group.Name, func(groupConfig httpapi.GroupConfigDTO) (map[string]eventMetric, error) {
		return p.loadEventMetrics(ctx, group.ID, defaultPositive(groupConfig.MaxAcceptableTTFTMS, defaultMaxAcceptableTTFTMS), groupConfig.IncludeNonStreamUsage)
	})
}

// snapshotCore 是单分组加载的共享内核：组装 groupConfig / accounts / channelConfigs /
// metrics 为候选列表。metrics 通过 metricsLoader 回调在 channelConfigs 之后加载，
// 保持查询顺序与重构前一致：
//   - HTTP 单分组快照端点：metricsLoader = loadEventMetrics(groupID)；
//   - DBLoader.LoadAll：metricsLoader 直接返回预加载的 loadEventMetricsAll() 对应分组
//     切片，避免每个分组重复跑窗口 CTE（问题8）。
func (p *SnapshotProvider) snapshotCore(
	ctx context.Context,
	query httpapi.SnapshotQuery,
	groupID string,
	groupName string,
	metricsLoader func(httpapi.GroupConfigDTO) (map[string]eventMetric, error),
) (httpapi.ChannelSnapshot, error) {
	groupConfig, err := p.adminStore.GetGroupConfig(ctx, groupID)
	if err != nil {
		return httpapi.ChannelSnapshot{}, err
	}
	accounts, err := p.sub2api.ListAccountsForGroup(ctx, groupID)
	if err != nil {
		return httpapi.ChannelSnapshot{}, err
	}

	accountIDs := make([]string, 0, len(accounts))
	for _, account := range accounts {
		if query.Platform != "" && account.Platform != query.Platform {
			continue
		}
		accountIDs = append(accountIDs, account.ID)
	}
	configs, err := p.loadChannelConfigs(ctx, accountIDs)
	if err != nil {
		return httpapi.ChannelSnapshot{}, err
	}
	metrics, err := metricsLoader(groupConfig)
	if err != nil {
		return httpapi.ChannelSnapshot{}, err
	}

	candidates := make([]core.ChannelCandidate, 0, len(accountIDs))
	for _, account := range accounts {
		if query.Platform != "" && account.Platform != query.Platform {
			continue
		}
		config := configs[account.ID]
		metric := metrics[account.ID]
		candidates = append(candidates, channelCandidateAt(groupID, account, config, metric, p.now().UnixMilli()))
	}
	return httpapi.ChannelSnapshot{GroupID: groupID, GroupName: defaultString(groupName, groupID), GroupConfig: groupConfig, Candidates: candidates}, nil
}

type channelConfig struct {
	present               bool
	enabled               bool
	manualPriority        int
	maxConcurrency        int
	costCNYPerOfficialUSD sql.NullFloat64
	// clientType 是账号级客户端类型标签（'' 不限 / 'claude_code' / 'normal'）。
	// 用于把只接受 Claude Code 请求的上游账号与普通账号分流。
	clientType string
	// suspendedUntilMS 是"配额耗尽"硬禁用的截止时间（Unix 毫秒）。非空且大于当前
	// 时间时该账号不参与调度；到期后自动恢复，无需定时任务。nil = 未挂起。
	// 由调度失败上报里识别为配额耗尽（402/429 + 配额特征）时写入。
	suspendedUntilMS *int64
}

// SetChannelQuotaSuspension 持久化账号的"配额耗尽挂起"截止时间（Unix 毫秒）。
//
// 为什么需要它：进程内的挂起状态只负责即时生效，跨不了重启、面板也看不到
// （面板字段来自 DB 快照）。写入 DB 后，调度快照（loadChannelConfigs）与面板
// （DashboardChannelDTO.QuotaSuspendedUntilMs）都能看到同一条时间戳。
// 到点无需清理——所有消费者都用 "suspended_until_ms > now()" 判定，
// 过期时间戳等价于未挂起。
//
// 只做 UPDATE、不做 INSERT：没有被 subpilot 纳管的账号（没有 channel 配置行）
// 本来就不参与调度，写进去反而制造孤儿行。重复调用幂等（只会把时间戳推后）。
//
// 同时把这笔挂起同步到 Sub2API 侧的 accounts.temp_unschedulable_until：
// 那是 Sub2API 原生的"临时不可调度、到点自动恢复"字段，它的调度查询会过滤它
// （`temp_unschedulable_until IS NULL OR <= NOW()`）。少了这一步，SubPilot 的挂起
// 只对自己生效——直连 Sub2API 的入口（cdn/api.gavinteam.online）会继续调度已耗尽
// 配额的账号，持续 402 直到人工干预（2026-10-12 ccmax-tg/921 实例）。
//
// 刻意不改 accounts.schedulable：那是管理员的手动开关（由 SetChannelScheduling
// 双向同步），而挂起是系统行为、到点自动失效，不应覆盖人的意图。
// 写入用"取较晚者"（仅在既有 temp_unschedulable_until 更早时才落笔），
// 与 Sub2API 自己的 SetTempUnschedulable 同款保护，避免互相覆盖。
func (s *AdminStore) SetChannelQuotaSuspension(ctx context.Context, accountID string, untilMS int64) error {
	accountID = strings.TrimSpace(accountID)
	if s == nil || s.db == nil || accountID == "" || untilMS <= 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx,
		`UPDATE subpilot_channel_configs SET suspended_until_ms = $2, updated_at = now() WHERE account_id = $1`,
		accountID, untilMS); err != nil {
		return err
	}
	if s.observationsOnly {
		return tx.Commit()
	}

	if _, err := tx.ExecContext(ctx, `
UPDATE accounts
SET temp_unschedulable_until = to_timestamp($2::double precision / 1000.0),
    temp_unschedulable_reason = 'quota exhausted (subpilot, auto-resume)',
    updated_at = now()
WHERE id::text = $1
  AND deleted_at IS NULL
  AND (temp_unschedulable_until IS NULL OR temp_unschedulable_until < to_timestamp($2::double precision / 1000.0))`,
		accountID, untilMS); err != nil {
		return err
	}

	return tx.Commit()
}

func (p *SnapshotProvider) loadChannelConfigs(ctx context.Context, accountIDs []string) (map[string]channelConfig, error) {
	configs := map[string]channelConfig{}
	if len(accountIDs) == 0 {
		return configs, nil
	}
	query := fmt.Sprintf(`
SELECT COALESCE(cfg.account_id, ids.account_id), COALESCE(cfg.enabled, true), COALESCE(cfg.manual_priority, 0), COALESCE(cfg.max_concurrency, 0), cfg.cost_cny_per_official_usd,
       COALESCE(cfg.client_type, ''),
       cfg.suspended_until_ms
FROM subpilot_channel_configs cfg
FULL OUTER JOIN (SELECT unnest(ARRAY[%s]::text[]) AS account_id) ids ON ids.account_id = cfg.account_id
WHERE COALESCE(cfg.account_id, ids.account_id) IN (%s)`, placeholders(len(accountIDs), 1), placeholders(len(accountIDs), 1))
	args := make([]any, len(accountIDs))
	for i, id := range accountIDs {
		args[i] = id
	}
	rows, err := p.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	columns, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var accountID string
		config := channelConfig{present: true}
		dest := []any{&accountID, &config.enabled, &config.manualPriority, &config.maxConcurrency, &config.costCNYPerOfficialUSD}
		if len(columns) >= 6 {
			dest = append(dest, &config.clientType)
		}
		if len(columns) >= 7 {
			dest = append(dest, &config.suspendedUntilMS)
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		configs[accountID] = config
	}
	return configs, rows.Err()
}

type eventMetric struct {
	requests24h            int
	successes24h           int
	failures24h            int
	degradedSuccesses24h   int
	severeSlowSuccesses24h int
	metrics5m              core.WindowMetrics
	metrics30m             core.WindowMetrics
	metrics1h              core.WindowMetrics
	p50MS                  sql.NullInt64
	p90MS                  sql.NullInt64
	consecutiveFailures    int
	consecutiveSlow        int
	lastErrorType          sql.NullString
	lastSuccessAt          sql.NullTime
	lastFailureAt          sql.NullTime
	probeRecoveryReady     bool
}

func eventMetricDestinations(metric *eventMetric, accountID *string, groupID *string, hasLastSuccessAt bool) []any {
	dest := make([]any, 0, 31)
	if groupID != nil {
		dest = append(dest, groupID)
	}
	dest = append(dest,
		accountID,
		&metric.requests24h, &metric.successes24h, &metric.failures24h,
		&metric.metrics5m.Requests, &metric.metrics5m.Successes, &metric.metrics5m.Failures, &metric.metrics5m.DegradedSuccesses, &metric.metrics5m.SevereSlowSuccesses,
		&metric.metrics30m.Requests, &metric.metrics30m.Successes, &metric.metrics30m.Failures, &metric.metrics30m.DegradedSuccesses, &metric.metrics30m.SevereSlowSuccesses,
		&metric.metrics1h.Requests, &metric.metrics1h.Successes, &metric.metrics1h.Failures, &metric.metrics1h.DegradedSuccesses, &metric.metrics1h.SevereSlowSuccesses,
		&metric.degradedSuccesses24h, &metric.severeSlowSuccesses24h, &metric.p50MS, &metric.p90MS,
		&metric.consecutiveFailures, &metric.consecutiveSlow, &metric.lastErrorType,
	)
	if hasLastSuccessAt {
		dest = append(dest, &metric.lastSuccessAt)
	}
	dest = append(dest, &metric.lastFailureAt, &metric.probeRecoveryReady)
	return dest
}

const dashboardDegradedThresholdMS = 6000
const clientTimeoutLikeThresholdMS = 45000

// syncSevereSlowThresholdMS 是非流式（request_type=sync）请求的"严重慢"门槛。
// 非流式请求没有首字时间，total 时长天然就比首字长得多（一次长回答几十秒很
// 正常），所以不能套用流式的 6s/45s 首字门槛；但完全不算又会让慢的同步流量
// 变成调度盲区。折中：以"已经接近客户端超时体验"的 2 分钟作为独立门槛。
const syncSevereSlowThresholdMS = 120000
const defaultMaxAcceptableTTFTMS = 2500

// probeRecoverySuccessRun 是「探测恢复」所需连续成功的探测次数。
//
// 语义背景：ProbeRecoveryReady 是解锁账号的唯一闸门——core.GradeCandidateHealth
// 的多数硬门槛都带 `!ProbeRecoveryReady`，所以它一旦为 true，账号会立刻回到正常
// 评分池并拿到全量流量。旧实现只要求「最近一次探测成功」，于是探测成功率只有 10%
// 的账号可以靠一次偶然成功重新拿到一波真实流量："真实请求连续失败 → 隔离 → 偶然
// 探测成功 → 全量回归 → 再次失败"就此无限循环，用户侧看到的是「隔一阵被选一波、
// 然后又开始报错」，并且每次都要切号。
//
// 要求连续成功两次，把「偶然成功」和「真的恢复了」区分开：对探测本来就稳定的账号
// 几乎无感（它们本来就连续成功），对偶发成功的账号则显著收紧。取 2 而不是更大，
// 是因为分组探测间隔可能长达 15 分钟，门槛越高、真实恢复的账号出池越慢。
const probeRecoverySuccessRun = 2

// SQL 模板占位符：这些阈值过去以字面量 45000 散落在十几处 SQL 里，改一处要
// 全文件搜索，且和 clientTimeoutLikeThresholdMS 常量各说各话。用字符串替换
// 注入（SQL 里本身含有 LIKE '%model%' 这类百分号，不能用 fmt.Sprintf）。
const (
	clientTimeoutThresholdToken = "{{client_timeout_ms}}"
	syncSlowThresholdToken      = "{{sync_slow_ms}}"
	// nonAccountErrorTypesToken 统一注入「与账号健康无关的错误类型」清单。
	// 这段清单过去在十几处 SQL 里各写一份，结果漏掉了 client_canceled：
	// 调用方主动取消（用户关掉页面、499、context canceled）被当成一次真实
	// 账号失败计入成功率、连续失败数和探测恢复判定，把健康账号一步步推向
	// 隔离，也让看板上的失败数永远说不清「是上游问题还是被主动取消」。
	nonAccountErrorTypesToken = "{{non_account_error_types}}"
	// probeRecoveryRunToken 注入「探测恢复所需连续成功次数」（见 probeRecoverySuccessRun）。
	probeRecoveryRunToken = "{{probe_recovery_run}}"
)

// nonAccountErrorTypesSQL 是「只用于观测、绝不参与账号健康」的错误类型清单：
//   - model_error / client_error：请求自身的问题（模型不支持、上下文超长、400 类），
//     换一个账号也是同样的结果；
//   - client_canceled：调用方主动取消，只说明这次请求被放弃了，和账号无关。
//
// 调用方主动取消必须保留在调度记录里作为审计线索，但绝不能计入账号的成功率、
// 连续失败、最近失败原因或「探测恢复」判定——这正是 core.ErrClientCanceled
// 注释里写下的不变式（「只用于观测」），也是探测查询早已遵循的口径。
const nonAccountErrorTypesSQL = "'model_error', 'client_error', 'client_canceled'"

// withSQLTokens 注入 SQL 模板占位符。SQL 里本身含有 LIKE '%model%' 这类百分号，
// 不能用 fmt.Sprintf，只能做字符串替换。
func withSQLTokens(query string) string {
	query = strings.ReplaceAll(query, clientTimeoutThresholdToken, strconv.Itoa(clientTimeoutLikeThresholdMS))
	query = strings.ReplaceAll(query, syncSlowThresholdToken, strconv.Itoa(syncSevereSlowThresholdMS))
	query = strings.ReplaceAll(query, probeRecoveryRunToken, strconv.Itoa(probeRecoverySuccessRun))
	return strings.ReplaceAll(query, nonAccountErrorTypesToken, nonAccountErrorTypesSQL)
}

// consecutive_failures：按时间倒序，遇到第一笔 success 为止之前的连续 failure 数。
// 同时纳入 probe 事件：probe 成功（error_type 为空）视为恢复信号，probe 失败
// （error_type 非空）视为失败；再纳入 usage_logs 和 Sub2API ops_error_logs 的账号级结果，
// 让 fork 失败上报不完整时调度仍能感知真实异常。
// requests_24h / successes_24h / failures_24h 是调度健康窗口口径，会合并真实请求与 probe；
// dashboard 展示层另行拆分真实请求柱状图和自动探测柱状图。
// 用两层 CTE：ranked 先给每行按时间倒序编号（窗口函数只在这一层用）；
// recent 在外层用窗口 MIN 算出"第一条成功（含 probe 成功）的序号"。
// 若最近全是失败（无任何成功），first_success_rn 为 NULL，
// 此时连续失败数 = 该窗口内失败行数（failure + probe 失败）。
const loadEventMetricsQueryTemplate = `
WITH raw_events AS (
	SELECT
		e.account_id,
		e.event_type,
		e.error_type,
		CASE
			WHEN e.event_type = 'probe' THEN NULL
			WHEN COALESCE(NULLIF(e.request_type, ''), CASE ul_report.request_type WHEN 1 THEN 'sync' WHEN 2 THEN 'stream' WHEN 3 THEN 'ws_v2' END, CASE WHEN COALESCE(e.stream, ul_report.stream, false) THEN 'stream' END, 'unknown') = 'sync' THEN NULL
			ELSE COALESCE(NULLIF(e.first_token_ms, 0), NULLIF(e.duration_ms, 0), 0)
		END::int AS duration_ms,
		e.created_at,
		CASE
			WHEN e.event_type = 'probe' THEN NULL
			WHEN COALESCE(NULLIF(e.request_type, ''), CASE ul_report.request_type WHEN 1 THEN 'sync' WHEN 2 THEN 'stream' WHEN 3 THEN 'ws_v2' END, CASE WHEN COALESCE(e.stream, ul_report.stream, false) THEN 'stream' END, 'unknown') = 'sync' THEN NULLIF(e.duration_ms, 0)
			ELSE NULL
		END::int AS sync_duration_ms,
		$3::int AS degraded_threshold_ms,
		CASE
			WHEN COALESCE(ops_report.is_business_limited, false) THEN 'ignored'
			WHEN e.error_type IN ({{non_account_error_types}})
				OR (COALESCE(e.status_code, 0) IN (400, 404, 413, 422) AND COALESCE(e.error_type, '') IN ('', 'unknown_error')) THEN 'ignored'
			WHEN e.event_type = 'success' THEN 'success'
			WHEN e.event_type = 'failure' THEN 'failure'
			WHEN e.event_type = 'probe' AND (e.error_type IS NULL OR e.error_type = '') THEN 'success'
			WHEN e.event_type = 'probe' THEN 'failure'
		END AS normalized_outcome,
		CASE
			WHEN e.event_type = 'probe' THEN 'probe:' || e.id::text
			ELSE COALESCE(NULLIF(e.request_id, ''), 'subpilot:' || e.id::text)
		END AS event_key,
		1 AS source_priority
	FROM subpilot_events e
	LEFT JOIN usage_logs ul_report ON ul_report.request_id = e.request_id AND ul_report.account_id::text = e.account_id
	LEFT JOIN ops_error_logs ops_report ON ops_report.request_id = e.request_id AND ops_report.account_id::text = e.account_id
	WHERE e.group_id = $1
		AND e.created_at >= $2::timestamptz
		AND e.account_id IS NOT NULL
		AND e.event_type IN ('success', 'failure', 'probe')
		AND (e.event_type = 'probe' OR $4::boolean OR COALESCE(NULLIF(e.request_type, ''), CASE ul_report.request_type WHEN 1 THEN 'sync' WHEN 2 THEN 'stream' WHEN 3 THEN 'ws_v2' END, CASE WHEN COALESCE(e.stream, ul_report.stream, false) THEN 'stream' END, 'unknown') <> 'sync')
	UNION ALL
	SELECT
		account_id::text AS account_id,
		'success' AS event_type,
		NULL::text AS error_type,
		CASE
			WHEN COALESCE(NULLIF(request_type, 0), CASE WHEN stream THEN 2 ELSE 1 END) = 1 THEN NULL
			ELSE COALESCE(NULLIF(first_token_ms, 0), NULLIF(duration_ms, 0), 0)
		END::int AS duration_ms,
		created_at,
		CASE
			WHEN COALESCE(NULLIF(request_type, 0), CASE WHEN stream THEN 2 ELSE 1 END) = 1 THEN NULLIF(duration_ms, 0)
			ELSE NULL
		END::int AS sync_duration_ms,
		$3::int AS degraded_threshold_ms,
		'success' AS normalized_outcome,
		-- Billing namespaces gateway UUIDs. Match their original dispatch ID only in health metrics.
		CASE WHEN request_id ~ '^(client|local):[[:xdigit:]]{8}-[[:xdigit:]]{4}-[[:xdigit:]]{4}-[[:xdigit:]]{4}-[[:xdigit:]]{12}$'
			THEN right(request_id, 36)
			ELSE COALESCE(NULLIF(request_id, ''), 'usage:' || id::text) END AS event_key,
		2 AS source_priority
	FROM usage_logs
	WHERE group_id = $1::bigint
		AND created_at >= $2::timestamptz
		AND account_id IS NOT NULL
		AND ($4::boolean OR COALESCE(NULLIF(request_type, 0), CASE WHEN stream THEN 2 ELSE 1 END) <> 1)
	UNION ALL
	SELECT
		account_id::text AS account_id,
		'failure' AS event_type,
		CASE
			WHEN error_type ILIKE '%model%'
				OR lower(concat_ws(' ', error_message, upstream_error_message, provider_error_code)) LIKE '%model%not supported%'
				OR (lower(concat_ws(' ', error_message, upstream_error_message, provider_error_code)) LIKE '%no auth available%'
					AND lower(concat_ws(' ', error_message, upstream_error_message, provider_error_code)) LIKE '%model=%') THEN 'model_error'
			WHEN status_code = 429 OR error_type ILIKE '%rate%' THEN 'rate_limited'
			WHEN error_type ILIKE '%quota%' OR error_type ILIKE '%billing%' THEN 'quota_exhausted'
			WHEN status_code IN (401, 403) OR error_type ILIKE '%auth%' THEN 'auth_error'
			WHEN status_code IN (400, 404, 413, 422)
				OR error_type ILIKE '%invalid%'
				OR error_type ILIKE '%bad_request%'
				OR error_type ILIKE '%context%'
				OR lower(concat_ws(' ', error_message, upstream_error_message, provider_error_code)) ~ '(context window|context_length|maximum context|input too long|too many tokens)'
				OR error_type ILIKE '%unsupported%' THEN 'client_error'
			WHEN error_type ILIKE '%timeout%' THEN 'timeout'
			WHEN error_type ILIKE '%network%' THEN 'network_error'
			WHEN status_code >= 500 OR error_type ILIKE '%upstream%' THEN 'server_error'
			ELSE 'unknown_error'
		END AS error_type,
		COALESCE(NULLIF(time_to_first_token_ms, 0), NULLIF(upstream_latency_ms, 0), NULLIF(duration_ms, 0))::int AS duration_ms,
		created_at,
		-- 失败行不参与 slow-success 统计，同步耗时的盲区只存在于成功行。
		NULL::int AS sync_duration_ms,
		$3::int AS degraded_threshold_ms,
		CASE
			WHEN COALESCE(is_business_limited, false) THEN 'ignored'
			WHEN error_type ILIKE '%model%'
				OR lower(concat_ws(' ', error_message, upstream_error_message, provider_error_code)) LIKE '%model%not supported%'
				OR (lower(concat_ws(' ', error_message, upstream_error_message, provider_error_code)) LIKE '%no auth available%'
					AND lower(concat_ws(' ', error_message, upstream_error_message, provider_error_code)) LIKE '%model=%')
				OR status_code IN (400, 404, 413, 422)
				OR error_type ILIKE '%invalid%'
				OR error_type ILIKE '%bad_request%'
				OR error_type ILIKE '%context%'
				OR lower(concat_ws(' ', error_message, upstream_error_message, provider_error_code)) ~ '(context window|context_length|maximum context|input too long|too many tokens)'
				OR error_type ILIKE '%unsupported%' THEN 'ignored'
			ELSE 'failure'
		END AS normalized_outcome,
		COALESCE(NULLIF(request_id, ''), 'ops:' || id::text) AS event_key,
		3 AS source_priority
	FROM ops_error_logs
	WHERE group_id = $1::bigint
		AND created_at >= $2::timestamptz
		AND account_id IS NOT NULL
),
deduped AS (
	SELECT DISTINCT ON (account_id, event_key)
		account_id, event_type, error_type, duration_ms, sync_duration_ms, created_at, degraded_threshold_ms, normalized_outcome, event_key, source_priority
	FROM raw_events
	-- A SubPilot report is the authoritative final outcome. When the integration
	-- did not report, choose the newest usage/ops record; on an exact timestamp
	-- tie prefer failure so an upstream cancellation is not hidden by a success
	-- usage row written by a late server-side completion.
	ORDER BY account_id, event_key,
		CASE WHEN source_priority = 1 THEN 0 ELSE 1 END,
		created_at DESC,
		CASE normalized_outcome WHEN 'failure' THEN 0 WHEN 'success' THEN 1 ELSE 2 END,
		source_priority
),
ranked AS (
	SELECT
		account_id,
		event_type,
		error_type,
		duration_ms,
		sync_duration_ms,
		created_at,
		degraded_threshold_ms,
		normalized_outcome,
		event_key,
		source_priority,
		ROW_NUMBER() OVER (
			PARTITION BY account_id
			ORDER BY created_at DESC,
				CASE normalized_outcome WHEN 'failure' THEN 0 WHEN 'success' THEN 1 ELSE 2 END,
				source_priority,
				event_key DESC
		) AS rn
	FROM deduped
),
recent AS (
	SELECT
		account_id,
		event_type,
		error_type,
		normalized_outcome,
		duration_ms,
		sync_duration_ms,
		created_at,
		degraded_threshold_ms,
		rn,
		MIN(CASE WHEN normalized_outcome = 'success' THEN rn END) OVER (PARTITION BY account_id) AS first_success_rn,
		MIN(CASE WHEN normalized_outcome = 'success' AND duration_ms < degraded_threshold_ms THEN rn END) OVER (PARTITION BY account_id) AS first_fast_success_rn
	FROM ranked
),
annotated AS (
	SELECT
		recent.*,
		CASE
			WHEN first_success_rn IS NULL AND normalized_outcome = 'failure' THEN true
			WHEN first_success_rn IS NOT NULL AND rn < first_success_rn THEN true
			ELSE false
		END AS is_consecutive_failure,
		CASE
			WHEN first_fast_success_rn IS NULL AND normalized_outcome = 'success' AND duration_ms >= degraded_threshold_ms THEN true
			WHEN first_fast_success_rn IS NOT NULL AND normalized_outcome = 'success' AND duration_ms >= degraded_threshold_ms AND rn < first_fast_success_rn THEN true
			ELSE false
		END AS is_consecutive_slow,
		CASE
			WHEN normalized_outcome = 'failure' AND (first_success_rn IS NULL OR rn < first_success_rn) THEN error_type
		END AS last_failure_error_type
	FROM recent
)
SELECT
	annotated.account_id,
	-- 调度健康指标只统计真实请求；probe 仅用于恢复资格，model_error/client_error 被 normalized_outcome='ignored' 排除。
	-- Probe events are recovery evidence, not user traffic. Never let an idle
	-- account receive a request failure/success rate from probe samples.
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND normalized_outcome IN ('success', 'failure'))::int AS requests_24h,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND normalized_outcome = 'success')::int AS successes_24h,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND normalized_outcome = 'failure')::int AS failures_24h,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND created_at >= $2::timestamptz + interval '23 hours 55 minutes' AND normalized_outcome IN ('success', 'failure'))::int AS requests_5m,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND created_at >= $2::timestamptz + interval '23 hours 55 minutes' AND normalized_outcome = 'success')::int AS successes_5m,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND created_at >= $2::timestamptz + interval '23 hours 55 minutes' AND normalized_outcome = 'failure')::int AS failures_5m,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND created_at >= $2::timestamptz + interval '23 hours 55 minutes' AND normalized_outcome = 'success' AND duration_ms >= degraded_threshold_ms)::int AS degraded_successes_5m,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND created_at >= $2::timestamptz + interval '23 hours 55 minutes' AND normalized_outcome = 'success' AND (duration_ms >= {{client_timeout_ms}} OR sync_duration_ms >= {{sync_slow_ms}}))::int AS severe_slow_successes_5m,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND created_at >= $2::timestamptz + interval '23 hours 30 minutes' AND normalized_outcome IN ('success', 'failure'))::int AS requests_30m,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND created_at >= $2::timestamptz + interval '23 hours 30 minutes' AND normalized_outcome = 'success')::int AS successes_30m,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND created_at >= $2::timestamptz + interval '23 hours 30 minutes' AND normalized_outcome = 'failure')::int AS failures_30m,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND created_at >= $2::timestamptz + interval '23 hours 30 minutes' AND normalized_outcome = 'success' AND duration_ms >= degraded_threshold_ms)::int AS degraded_successes_30m,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND created_at >= $2::timestamptz + interval '23 hours 30 minutes' AND normalized_outcome = 'success' AND (duration_ms >= {{client_timeout_ms}} OR sync_duration_ms >= {{sync_slow_ms}}))::int AS severe_slow_successes_30m,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND created_at >= $2::timestamptz + interval '23 hours' AND normalized_outcome IN ('success', 'failure'))::int AS requests_1h,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND created_at >= $2::timestamptz + interval '23 hours' AND normalized_outcome = 'success')::int AS successes_1h,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND created_at >= $2::timestamptz + interval '23 hours' AND normalized_outcome = 'failure')::int AS failures_1h,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND created_at >= $2::timestamptz + interval '23 hours' AND normalized_outcome = 'success' AND duration_ms >= degraded_threshold_ms)::int AS degraded_successes_1h,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND created_at >= $2::timestamptz + interval '23 hours' AND normalized_outcome = 'success' AND (duration_ms >= {{client_timeout_ms}} OR sync_duration_ms >= {{sync_slow_ms}}))::int AS severe_slow_successes_1h,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND normalized_outcome = 'success' AND duration_ms >= degraded_threshold_ms)::int AS degraded_successes_24h,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND normalized_outcome = 'success' AND (duration_ms >= {{client_timeout_ms}} OR sync_duration_ms >= {{sync_slow_ms}}))::int AS severe_slow_successes_24h,
	-- Latency is a live dispatch signal. Keep the candidate field's historical
	-- p90 name for API compatibility, but calculate both percentiles from the
	-- most recent hour so an old 24h tail cannot hold a recovered account in
	-- the degraded tier.
	percentile_cont(0.5) WITHIN GROUP (ORDER BY
		CASE WHEN event_type <> 'probe' AND normalized_outcome = 'success'
			AND created_at >= $2::timestamptz + interval '23 hours' THEN duration_ms END)::int AS p50_ms,
	percentile_cont(0.95) WITHIN GROUP (ORDER BY
		CASE WHEN event_type <> 'probe' AND normalized_outcome = 'success'
			AND created_at >= $2::timestamptz + interval '23 hours' THEN duration_ms END)::int AS p90_ms,
	-- 连续失败数（含 probe 失败）：第一条成功之前的行数；无成功时为全部失败数。
	COUNT(*) FILTER (WHERE is_consecutive_failure)::int AS consecutive_failures,
	COUNT(*) FILTER (WHERE is_consecutive_slow)::int AS consecutive_slow,
	-- 最近一次失败（含 probe 失败）的错误类型（取 rn 最小的那行失败）。
	(array_agg(last_failure_error_type ORDER BY rn) FILTER (WHERE last_failure_error_type IS NOT NULL))[1] AS last_error_type,
	-- This timestamp feeds LastSuccessAgeMS, which is a real-request signal in
	-- the scheduler. Probe successes are recovery evidence only and must not
	-- make an idle account look like it has recent traffic.
	MAX(created_at) FILTER (WHERE event_type <> 'probe' AND normalized_outcome = 'success') AS last_success_at,
	-- 与 last_error_type 取同一失败链的同一条记录，避免其他事件改写冷却基准。
	(array_agg(created_at ORDER BY rn) FILTER (WHERE last_failure_error_type IS NOT NULL))[1] AS last_failure_at,
	-- 后续真实调度失败会作废旧的探测成功；无真实失败时保留原有恢复语义。
	-- 最近 {{probe_recovery_run}} 次探测需全部成功，而不是只看最近一次
	-- （见 probeRecoverySuccessRun 的说明）。array_position 给出"最新一次探测失败"
	-- 的位置：位置超过门槛数即说明最近门槛次全是成功；无失败时返回 NULL，用
	-- 门槛数+1 兜底。同时要求探测样本数达到门槛，避免只有一次探测就判定恢复。
	COALESCE(
		array_length(array_agg(rn ORDER BY rn) FILTER (WHERE event_type = 'probe'), 1) >= {{probe_recovery_run}}
		AND COALESCE(array_position(
			array_agg(normalized_outcome = 'success' ORDER BY rn) FILTER (WHERE event_type = 'probe'),
			false
		), {{probe_recovery_run}} + 1) > {{probe_recovery_run}},
		false
	)
		AND (array_agg(created_at ORDER BY rn) FILTER (WHERE event_type = 'probe'))[1]
			>= $5::timestamptz
		AND (
			MAX(created_at) FILTER (WHERE event_type <> 'probe' AND normalized_outcome = 'failure') IS NULL
			OR (array_agg(created_at ORDER BY rn) FILTER (WHERE event_type = 'probe'))[1]
				> MAX(created_at) FILTER (WHERE event_type <> 'probe' AND normalized_outcome = 'failure')
		) AS probe_recovery_ready
FROM annotated
GROUP BY annotated.account_id`

// loadEventMetricsQuery 是单分组口径的调度健康指标查询。
var loadEventMetricsQuery = withSQLTokens(loadEventMetricsQueryTemplate)

const loadEventMetricsAllQueryTemplate = `
WITH raw_events AS (
	SELECT
		subpilot_events.group_id,
		subpilot_events.account_id,
		subpilot_events.event_type,
		subpilot_events.error_type,
		CASE
			WHEN subpilot_events.event_type = 'probe' THEN NULL
			WHEN COALESCE(NULLIF(subpilot_events.request_type, ''), CASE ul_report.request_type WHEN 1 THEN 'sync' WHEN 2 THEN 'stream' WHEN 3 THEN 'ws_v2' END, CASE WHEN COALESCE(subpilot_events.stream, ul_report.stream, false) THEN 'stream' END, 'unknown') = 'sync' THEN NULL
			ELSE COALESCE(NULLIF(subpilot_events.first_token_ms, 0), NULLIF(subpilot_events.duration_ms, 0), 0)
		END::int AS duration_ms,
		subpilot_events.created_at,
		CASE
			WHEN subpilot_events.event_type = 'probe' THEN NULL
			WHEN COALESCE(NULLIF(subpilot_events.request_type, ''), CASE ul_report.request_type WHEN 1 THEN 'sync' WHEN 2 THEN 'stream' WHEN 3 THEN 'ws_v2' END, CASE WHEN COALESCE(subpilot_events.stream, ul_report.stream, false) THEN 'stream' END, 'unknown') = 'sync' THEN NULLIF(subpilot_events.duration_ms, 0)
			ELSE NULL
		END::int AS sync_duration_ms,
		COALESCE(NULLIF(cfg.max_acceptable_ttft_ms, 0), 2500)::int AS degraded_threshold_ms,
		CASE
			WHEN COALESCE(ops_report.is_business_limited, false) THEN 'ignored'
			WHEN subpilot_events.error_type IN ({{non_account_error_types}})
				OR (COALESCE(subpilot_events.status_code, 0) IN (400, 404, 413, 422) AND COALESCE(subpilot_events.error_type, '') IN ('', 'unknown_error')) THEN 'ignored'
			WHEN subpilot_events.event_type = 'success' THEN 'success'
			WHEN subpilot_events.event_type = 'failure' THEN 'failure'
			WHEN subpilot_events.event_type = 'probe' AND (subpilot_events.error_type IS NULL OR subpilot_events.error_type = '') THEN 'success'
			WHEN subpilot_events.event_type = 'probe' THEN 'failure'
		END AS normalized_outcome,
		CASE
			WHEN subpilot_events.event_type = 'probe' THEN 'probe:' || subpilot_events.id::text
			ELSE COALESCE(NULLIF(subpilot_events.request_id, ''), 'subpilot:' || subpilot_events.id::text)
		END AS event_key,
		1 AS source_priority
	FROM subpilot_events
	CROSS JOIN (SELECT set_config('max_parallel_workers_per_gather', '0', true) AS disabled_parallel) query_settings
	LEFT JOIN subpilot_group_configs cfg ON cfg.group_id = subpilot_events.group_id
	LEFT JOIN usage_logs ul_report ON ul_report.request_id = subpilot_events.request_id AND ul_report.account_id::text = subpilot_events.account_id
	LEFT JOIN ops_error_logs ops_report ON ops_report.request_id = subpilot_events.request_id AND ops_report.account_id::text = subpilot_events.account_id
	WHERE subpilot_events.created_at >= $1::timestamptz
		AND subpilot_events.account_id IS NOT NULL
		AND subpilot_events.event_type IN ('success', 'failure', 'probe')
		AND (subpilot_events.event_type = 'probe' OR COALESCE((cfg.policy->>'include_non_stream_usage')::boolean, true) OR COALESCE(NULLIF(subpilot_events.request_type, ''), CASE ul_report.request_type WHEN 1 THEN 'sync' WHEN 2 THEN 'stream' WHEN 3 THEN 'ws_v2' END, CASE WHEN COALESCE(subpilot_events.stream, ul_report.stream, false) THEN 'stream' END, 'unknown') <> 'sync')
	UNION ALL
	SELECT
		ul.group_id::text AS group_id,
		ul.account_id::text AS account_id,
		'success' AS event_type,
		NULL::text AS error_type,
		CASE
			WHEN COALESCE(NULLIF(ul.request_type, 0), CASE WHEN ul.stream THEN 2 ELSE 1 END) = 1 THEN NULL
			ELSE COALESCE(NULLIF(ul.first_token_ms, 0), NULLIF(ul.duration_ms, 0), 0)
		END::int AS duration_ms,
		ul.created_at,
		CASE
			WHEN COALESCE(NULLIF(ul.request_type, 0), CASE WHEN ul.stream THEN 2 ELSE 1 END) = 1 THEN NULLIF(ul.duration_ms, 0)
			ELSE NULL
		END::int AS sync_duration_ms,
		COALESCE(NULLIF(cfg.max_acceptable_ttft_ms, 0), 2500)::int AS degraded_threshold_ms,
		'success' AS normalized_outcome,
		CASE WHEN ul.request_id ~ '^(client|local):[[:xdigit:]]{8}-[[:xdigit:]]{4}-[[:xdigit:]]{4}-[[:xdigit:]]{4}-[[:xdigit:]]{12}$'
			THEN right(ul.request_id, 36)
			ELSE COALESCE(NULLIF(ul.request_id, ''), 'usage:' || ul.id::text) END AS event_key,
		2 AS source_priority
	FROM usage_logs ul
	LEFT JOIN subpilot_group_configs cfg ON cfg.group_id = ul.group_id::text
	WHERE ul.created_at >= $1::timestamptz
		AND ul.account_id IS NOT NULL
		AND ul.group_id IS NOT NULL
		AND (COALESCE((cfg.policy->>'include_non_stream_usage')::boolean, true) OR COALESCE(NULLIF(ul.request_type, 0), CASE WHEN ul.stream THEN 2 ELSE 1 END) <> 1)
	UNION ALL
	SELECT
		ops_error_logs.group_id::text AS group_id,
		ops_error_logs.account_id::text AS account_id,
		'failure' AS event_type,
		CASE
			WHEN ops_error_logs.error_type ILIKE '%model%'
				OR lower(concat_ws(' ', ops_error_logs.error_message, ops_error_logs.upstream_error_message, ops_error_logs.provider_error_code)) LIKE '%model%not supported%'
				OR (lower(concat_ws(' ', ops_error_logs.error_message, ops_error_logs.upstream_error_message, ops_error_logs.provider_error_code)) LIKE '%no auth available%'
					AND lower(concat_ws(' ', ops_error_logs.error_message, ops_error_logs.upstream_error_message, ops_error_logs.provider_error_code)) LIKE '%model=%') THEN 'model_error'
			WHEN ops_error_logs.status_code = 429 OR ops_error_logs.error_type ILIKE '%rate%' THEN 'rate_limited'
			WHEN ops_error_logs.error_type ILIKE '%quota%' OR ops_error_logs.error_type ILIKE '%billing%' THEN 'quota_exhausted'
			WHEN ops_error_logs.status_code IN (401, 403) OR ops_error_logs.error_type ILIKE '%auth%' THEN 'auth_error'
			WHEN ops_error_logs.status_code IN (400, 404, 413, 422)
				OR ops_error_logs.error_type ILIKE '%invalid%'
				OR ops_error_logs.error_type ILIKE '%bad_request%'
				OR ops_error_logs.error_type ILIKE '%context%'
				OR lower(concat_ws(' ', ops_error_logs.error_message, ops_error_logs.upstream_error_message, ops_error_logs.provider_error_code)) ~ '(context window|context_length|maximum context|input too long|too many tokens)'
				OR ops_error_logs.error_type ILIKE '%unsupported%' THEN 'client_error'
			WHEN ops_error_logs.error_type ILIKE '%timeout%' THEN 'timeout'
			WHEN ops_error_logs.error_type ILIKE '%network%' THEN 'network_error'
			WHEN ops_error_logs.status_code >= 500 OR ops_error_logs.error_type ILIKE '%upstream%' THEN 'server_error'
			ELSE 'unknown_error'
		END AS error_type,
		COALESCE(NULLIF(ops_error_logs.time_to_first_token_ms, 0), NULLIF(ops_error_logs.upstream_latency_ms, 0), NULLIF(ops_error_logs.duration_ms, 0))::int AS duration_ms,
		ops_error_logs.created_at,
		-- 失败行不参与 slow-success 统计，同步耗时的盲区只存在于成功行。
		NULL::int AS sync_duration_ms,
		COALESCE(NULLIF(cfg.max_acceptable_ttft_ms, 0), 2500)::int AS degraded_threshold_ms,
		CASE
			WHEN COALESCE(ops_error_logs.is_business_limited, false) THEN 'ignored'
			WHEN ops_error_logs.error_type ILIKE '%model%'
				OR lower(concat_ws(' ', ops_error_logs.error_message, ops_error_logs.upstream_error_message, ops_error_logs.provider_error_code)) LIKE '%model%not supported%'
				OR (lower(concat_ws(' ', ops_error_logs.error_message, ops_error_logs.upstream_error_message, ops_error_logs.provider_error_code)) LIKE '%no auth available%'
					AND lower(concat_ws(' ', ops_error_logs.error_message, ops_error_logs.upstream_error_message, ops_error_logs.provider_error_code)) LIKE '%model=%')
				OR ops_error_logs.status_code IN (400, 404, 413, 422)
				OR ops_error_logs.error_type ILIKE '%invalid%'
				OR ops_error_logs.error_type ILIKE '%bad_request%'
				OR ops_error_logs.error_type ILIKE '%context%'
				OR lower(concat_ws(' ', ops_error_logs.error_message, ops_error_logs.upstream_error_message, ops_error_logs.provider_error_code)) ~ '(context window|context_length|maximum context|input too long|too many tokens)'
				OR ops_error_logs.error_type ILIKE '%unsupported%' THEN 'ignored'
			ELSE 'failure'
		END AS normalized_outcome,
		COALESCE(NULLIF(ops_error_logs.request_id, ''), 'ops:' || ops_error_logs.id::text) AS event_key,
		3 AS source_priority
	FROM ops_error_logs
	LEFT JOIN subpilot_group_configs cfg ON cfg.group_id = ops_error_logs.group_id::text
	WHERE ops_error_logs.created_at >= $1::timestamptz
		AND ops_error_logs.account_id IS NOT NULL
		AND ops_error_logs.group_id IS NOT NULL
),
deduped AS (
	SELECT DISTINCT ON (group_id, account_id, event_key)
		group_id, account_id, event_type, error_type, duration_ms, sync_duration_ms, created_at, degraded_threshold_ms, normalized_outcome, event_key, source_priority
	FROM raw_events
	-- A SubPilot report is the authoritative final outcome. When the integration
	-- did not report, choose the newest usage/ops record; on an exact timestamp
	-- tie prefer failure so an upstream cancellation is not hidden by a success
	-- usage row written by a late server-side completion.
	ORDER BY group_id, account_id, event_key,
		CASE WHEN source_priority = 1 THEN 0 ELSE 1 END,
		created_at DESC,
		CASE normalized_outcome WHEN 'failure' THEN 0 WHEN 'success' THEN 1 ELSE 2 END,
		source_priority
),
ranked AS (
	SELECT
		group_id,
		account_id,
		event_type,
		error_type,
		duration_ms,
		sync_duration_ms,
		created_at,
		degraded_threshold_ms,
		normalized_outcome,
		event_key,
		source_priority,
		ROW_NUMBER() OVER (
			PARTITION BY group_id, account_id
			ORDER BY created_at DESC,
				CASE normalized_outcome WHEN 'failure' THEN 0 WHEN 'success' THEN 1 ELSE 2 END,
				source_priority,
				event_key DESC
		) AS rn
	FROM deduped
),
recent AS (
	SELECT
		group_id,
		account_id,
		event_type,
		error_type,
		normalized_outcome,
		duration_ms,
		sync_duration_ms,
		created_at,
		degraded_threshold_ms,
		rn,
		MIN(CASE WHEN normalized_outcome = 'success' THEN rn END) OVER (PARTITION BY group_id, account_id) AS first_success_rn,
		MIN(CASE WHEN normalized_outcome = 'success' AND duration_ms < degraded_threshold_ms THEN rn END) OVER (PARTITION BY group_id, account_id) AS first_fast_success_rn
	FROM ranked
),
annotated AS (
	SELECT
		recent.*,
		CASE
			WHEN first_success_rn IS NULL AND normalized_outcome = 'failure' THEN true
			WHEN first_success_rn IS NOT NULL AND rn < first_success_rn THEN true
			ELSE false
		END AS is_consecutive_failure,
		CASE
			WHEN first_fast_success_rn IS NULL AND normalized_outcome = 'success' AND duration_ms >= degraded_threshold_ms THEN true
			WHEN first_fast_success_rn IS NOT NULL AND normalized_outcome = 'success' AND duration_ms >= degraded_threshold_ms AND rn < first_fast_success_rn THEN true
			ELSE false
		END AS is_consecutive_slow,
		CASE
			WHEN normalized_outcome = 'failure' AND (first_success_rn IS NULL OR rn < first_success_rn) THEN error_type
		END AS last_failure_error_type
	FROM recent
)
SELECT
	annotated.group_id,
	annotated.account_id,
	-- Probe events are recovery evidence, not user traffic. Keep them out of
	-- request-rate, failure-rate, and latency health windows.
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND normalized_outcome IN ('success', 'failure'))::int AS requests_24h,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND normalized_outcome = 'success')::int AS successes_24h,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND normalized_outcome = 'failure')::int AS failures_24h,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND created_at >= $3::timestamptz AND normalized_outcome IN ('success', 'failure'))::int AS requests_5m,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND created_at >= $3::timestamptz AND normalized_outcome = 'success')::int AS successes_5m,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND created_at >= $3::timestamptz AND normalized_outcome = 'failure')::int AS failures_5m,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND created_at >= $3::timestamptz AND normalized_outcome = 'success' AND duration_ms >= degraded_threshold_ms)::int AS degraded_successes_5m,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND created_at >= $3::timestamptz AND normalized_outcome = 'success' AND (duration_ms >= {{client_timeout_ms}} OR sync_duration_ms >= {{sync_slow_ms}}))::int AS severe_slow_successes_5m,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND created_at >= $2::timestamptz AND normalized_outcome IN ('success', 'failure'))::int AS requests_30m,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND created_at >= $2::timestamptz AND normalized_outcome = 'success')::int AS successes_30m,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND created_at >= $2::timestamptz AND normalized_outcome = 'failure')::int AS failures_30m,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND created_at >= $2::timestamptz AND normalized_outcome = 'success' AND duration_ms >= degraded_threshold_ms)::int AS degraded_successes_30m,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND created_at >= $2::timestamptz AND normalized_outcome = 'success' AND (duration_ms >= {{client_timeout_ms}} OR sync_duration_ms >= {{sync_slow_ms}}))::int AS severe_slow_successes_30m,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND created_at >= $2::timestamptz - interval '30 minutes' AND normalized_outcome IN ('success', 'failure'))::int AS requests_1h,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND created_at >= $2::timestamptz - interval '30 minutes' AND normalized_outcome = 'success')::int AS successes_1h,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND created_at >= $2::timestamptz - interval '30 minutes' AND normalized_outcome = 'failure')::int AS failures_1h,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND created_at >= $2::timestamptz - interval '30 minutes' AND normalized_outcome = 'success' AND duration_ms >= degraded_threshold_ms)::int AS degraded_successes_1h,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND created_at >= $2::timestamptz - interval '30 minutes' AND normalized_outcome = 'success' AND (duration_ms >= {{client_timeout_ms}} OR sync_duration_ms >= {{sync_slow_ms}}))::int AS severe_slow_successes_1h,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND normalized_outcome = 'success' AND duration_ms >= degraded_threshold_ms)::int AS degraded_successes_24h,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND normalized_outcome = 'success' AND (duration_ms >= {{client_timeout_ms}} OR sync_duration_ms >= {{sync_slow_ms}}))::int AS severe_slow_successes_24h,
	-- Keep the runtime candidate shape stable while feeding it live P50/P95
	-- latency. $2 is the 30-minute boundary; subtracting 30 minutes gives a
	-- consistent one-hour latency window for both full and recent loads.
	percentile_cont(0.5) WITHIN GROUP (ORDER BY
		CASE WHEN event_type <> 'probe' AND normalized_outcome = 'success'
			AND created_at >= $2::timestamptz - interval '30 minutes' THEN duration_ms END)::int AS p50_ms,
	percentile_cont(0.95) WITHIN GROUP (ORDER BY
		CASE WHEN event_type <> 'probe' AND normalized_outcome = 'success'
			AND created_at >= $2::timestamptz - interval '30 minutes' THEN duration_ms END)::int AS p90_ms,
	COUNT(*) FILTER (WHERE is_consecutive_failure)::int AS consecutive_failures,
	COUNT(*) FILTER (WHERE is_consecutive_slow)::int AS consecutive_slow,
	(array_agg(last_failure_error_type ORDER BY rn) FILTER (WHERE last_failure_error_type IS NOT NULL))[1] AS last_error_type,
	-- Keep probe recovery separate from the real-request success age used by
	-- cost-first health gating and controlled exploration.
	MAX(created_at) FILTER (WHERE event_type <> 'probe' AND normalized_outcome = 'success') AS last_success_at,
	-- 与 last_error_type 取同一失败链的同一条记录，避免其他事件改写冷却基准。
	(array_agg(created_at ORDER BY rn) FILTER (WHERE last_failure_error_type IS NOT NULL))[1] AS last_failure_at,
	-- 后续真实调度失败会作废旧的探测成功；无真实失败时保留原有恢复语义。
	-- 最近 {{probe_recovery_run}} 次探测需全部成功，而不是只看最近一次
	-- （见 probeRecoverySuccessRun 的说明）。array_position 给出"最新一次探测失败"
	-- 的位置：位置超过门槛数即说明最近门槛次全是成功；无失败时返回 NULL，用
	-- 门槛数+1 兜底。同时要求探测样本数达到门槛，避免只有一次探测就判定恢复。
	COALESCE(
		array_length(array_agg(rn ORDER BY rn) FILTER (WHERE event_type = 'probe'), 1) >= {{probe_recovery_run}}
		AND COALESCE(array_position(
			array_agg(normalized_outcome = 'success' ORDER BY rn) FILTER (WHERE event_type = 'probe'),
			false
		), {{probe_recovery_run}} + 1) > {{probe_recovery_run}},
		false
	)
		AND (array_agg(created_at ORDER BY rn) FILTER (WHERE event_type = 'probe'))[1]
			>= $4::timestamptz
		AND (
			MAX(created_at) FILTER (WHERE event_type <> 'probe' AND normalized_outcome = 'failure') IS NULL
			OR (array_agg(created_at ORDER BY rn) FILTER (WHERE event_type = 'probe'))[1]
				> MAX(created_at) FILTER (WHERE event_type <> 'probe' AND normalized_outcome = 'failure')
		) AS probe_recovery_ready
FROM annotated
GROUP BY annotated.group_id, annotated.account_id`

// loadEventMetricsAllQuery 是全分组口径的调度健康指标查询（语义与单分组一致）。
var loadEventMetricsAllQuery = withSQLTokens(loadEventMetricsAllQueryTemplate)

func (p *SnapshotProvider) loadEventMetrics(ctx context.Context, groupID string, degradedThresholdMS int, includeNonStreamUsage bool) (map[string]eventMetric, error) {
	// probe_recovery_ready 的保鲜窗口必须覆盖一次完整的探测周期，否则探测成功
	// 后账号只会在窗口内被当作「已恢复」，两次探测之间反复被判回不健康。
	now := p.now()
	rows, err := p.db.QueryContext(
		ctx,
		loadEventMetricsQuery,
		groupID,
		now.Add(-24*time.Hour),
		degradedThresholdMS,
		includeNonStreamUsage,
		now.Add(-p.probeRecoveryFreshness()),
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	columns, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	metrics := map[string]eventMetric{}
	for rows.Next() {
		var accountID string
		var metric eventMetric
		if err := rows.Scan(eventMetricDestinations(&metric, &accountID, nil, len(columns) >= 29)...); err != nil {
			return nil, err
		}
		metrics[accountID] = metric
	}
	return metrics, rows.Err()
}

// loadEventMetricsAll 一次性聚合所有分组的 24h 事件指标，返回 groupID -> accountID -> metric。
// 它与 loadEventMetrics 的语义完全一致（probe 只用于恢复资格，不计入真实请求窗口），区别在于：
//   - 去掉 WHERE group_id = $1，扫描全表 24h 窗口；
//   - 窗口 PARTITION BY (group_id, account_id)，保证同一账号在不同分组的
//     连续失败/冷却独立计算（账号可归属多个分组）。
//
// 这是问题8 的核心优化：把 N 个分组各自一次的窗口 CTE 查询合并成一次，
// 大幅降低后台快照刷新的 DB 压力（每 8 秒一轮）。
// 注意：24h 窗口内若无事件，该 (group, account) 不会出现在结果里，
// 调用方按缺失处理（metric 为零值 → healthy）。
func (p *SnapshotProvider) loadEventMetricsAll(ctx context.Context) (map[string]map[string]eventMetric, error) {
	return p.loadEventMetricsAllSince(ctx, p.now().Add(-24*time.Hour))
}

func (p *SnapshotProvider) loadRecentEventMetricsAll(ctx context.Context) (map[string]map[string]eventMetric, error) {
	return p.loadEventMetricsAllSince(ctx, p.now().Add(-time.Hour))
}

// loadFastRecentDispatchMetricsAll is deliberately narrower than the full
// snapshot query. Dashboard health only needs recent dispatch signals; joining
// usage_logs and ops_error_logs here made a small badge depend on a 24-hour
// cross-table sort. The event sink and probe recorder both write
// subpilot_events, so this query preserves the dispatch health signal while
// keeping the work bounded to the last hour.
const loadFastRecentDispatchMetricsAllQueryTemplate = `
WITH raw_events AS MATERIALIZED (
	SELECT
		e.group_id,
		e.account_id,
		e.event_type,
		e.error_type,
		CASE
			WHEN e.event_type = 'probe' THEN NULL
			WHEN COALESCE(NULLIF(e.request_type, ''), 'unknown') = 'sync' THEN NULL
			ELSE COALESCE(NULLIF(e.first_token_ms, 0), NULLIF(e.duration_ms, 0), 0)
		END::int AS duration_ms,
		e.created_at,
		CASE
			WHEN e.event_type = 'probe' THEN NULL
			WHEN COALESCE(NULLIF(e.request_type, ''), 'unknown') = 'sync' THEN NULLIF(e.duration_ms, 0)
			ELSE NULL
		END::int AS sync_duration_ms,
		COALESCE(NULLIF(cfg.max_acceptable_ttft_ms, 0), 2500)::int AS degraded_threshold_ms,
		CASE
			WHEN e.error_type IN ({{non_account_error_types}}) THEN 'ignored'
			WHEN e.event_type = 'success' THEN 'success'
			WHEN e.event_type = 'failure' THEN 'failure'
			WHEN e.event_type = 'probe' AND COALESCE(e.error_type, '') = '' THEN 'success'
			WHEN e.event_type = 'probe' THEN 'failure'
		END AS normalized_outcome,
		CASE
			WHEN e.event_type = 'probe' THEN 'probe:' || e.id::text
			ELSE COALESCE(NULLIF(e.request_id, ''), 'subpilot:' || e.id::text)
		END AS event_key
	FROM subpilot_events e
	LEFT JOIN subpilot_group_configs cfg ON cfg.group_id = e.group_id
	WHERE e.created_at >= $1::timestamptz
		AND e.account_id IS NOT NULL
		AND e.group_id IS NOT NULL
		AND e.event_type IN ('success', 'failure', 'probe')
		AND COALESCE(e.error_type, '') NOT IN ({{non_account_error_types}})
		AND NOT (COALESCE(e.status_code, 0) IN (400, 404, 413, 422)
			AND COALESCE(NULLIF(e.error_type, ''), 'unknown_error') = 'unknown_error')
		AND (e.event_type = 'probe' OR COALESCE((cfg.policy->>'include_non_stream_usage')::boolean, true)
			OR COALESCE(NULLIF(e.request_type, ''), 'unknown') <> 'sync')
),
deduped AS (
	SELECT DISTINCT ON (group_id, account_id, event_key)
		group_id, account_id, event_type, error_type, duration_ms, sync_duration_ms, created_at,
		degraded_threshold_ms, normalized_outcome, event_key
	FROM raw_events
	ORDER BY group_id, account_id, event_key, created_at DESC
),
ranked AS (
	SELECT
		deduped.*,
		ROW_NUMBER() OVER (
			PARTITION BY group_id, account_id
			ORDER BY created_at DESC,
				CASE normalized_outcome WHEN 'failure' THEN 0 WHEN 'success' THEN 1 ELSE 2 END,
				event_key DESC
		) AS rn
	FROM deduped
),
annotated AS (
	SELECT
		ranked.*,
		MIN(CASE WHEN normalized_outcome = 'success' THEN rn END)
			OVER (PARTITION BY group_id, account_id) AS first_success_rn,
		MIN(CASE WHEN normalized_outcome = 'success' AND duration_ms < degraded_threshold_ms THEN rn END)
			OVER (PARTITION BY group_id, account_id) AS first_fast_success_rn
	FROM ranked
),
final AS (
	SELECT
		annotated.*,
		CASE
			WHEN normalized_outcome = 'failure' AND (first_success_rn IS NULL OR rn < first_success_rn) THEN true
			ELSE false
		END AS is_consecutive_failure,
		CASE
			WHEN normalized_outcome = 'success' AND duration_ms >= degraded_threshold_ms
				AND (first_fast_success_rn IS NULL OR rn < first_fast_success_rn) THEN true
			ELSE false
		END AS is_consecutive_slow,
		CASE
			WHEN normalized_outcome = 'failure' AND (first_success_rn IS NULL OR rn < first_success_rn) THEN error_type
		END AS last_failure_error_type
	FROM annotated
)
SELECT
	group_id,
	account_id,
	-- Probe events are recovery evidence, not user traffic. Keep them out of
	-- request-rate, failure-rate, and latency health windows.
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND normalized_outcome IN ('success', 'failure'))::int AS requests_24h,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND normalized_outcome = 'success')::int AS successes_24h,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND normalized_outcome = 'failure')::int AS failures_24h,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND created_at >= now() - interval '5 minutes' AND normalized_outcome IN ('success', 'failure'))::int AS requests_5m,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND created_at >= now() - interval '5 minutes' AND normalized_outcome = 'success')::int AS successes_5m,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND created_at >= now() - interval '5 minutes' AND normalized_outcome = 'failure')::int AS failures_5m,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND created_at >= now() - interval '5 minutes' AND normalized_outcome = 'success' AND duration_ms >= degraded_threshold_ms)::int AS degraded_successes_5m,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND created_at >= now() - interval '5 minutes' AND normalized_outcome = 'success' AND (duration_ms >= {{client_timeout_ms}} OR sync_duration_ms >= {{sync_slow_ms}}))::int AS severe_slow_successes_5m,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND created_at >= now() - interval '30 minutes' AND normalized_outcome IN ('success', 'failure'))::int AS requests_30m,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND created_at >= now() - interval '30 minutes' AND normalized_outcome = 'success')::int AS successes_30m,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND created_at >= now() - interval '30 minutes' AND normalized_outcome = 'failure')::int AS failures_30m,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND created_at >= now() - interval '30 minutes' AND normalized_outcome = 'success' AND duration_ms >= degraded_threshold_ms)::int AS degraded_successes_30m,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND created_at >= now() - interval '30 minutes' AND normalized_outcome = 'success' AND (duration_ms >= {{client_timeout_ms}} OR sync_duration_ms >= {{sync_slow_ms}}))::int AS severe_slow_successes_30m,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND normalized_outcome IN ('success', 'failure'))::int AS requests_1h,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND normalized_outcome = 'success')::int AS successes_1h,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND normalized_outcome = 'failure')::int AS failures_1h,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND normalized_outcome = 'success' AND duration_ms >= degraded_threshold_ms)::int AS degraded_successes_1h,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND normalized_outcome = 'success' AND (duration_ms >= {{client_timeout_ms}} OR sync_duration_ms >= {{sync_slow_ms}}))::int AS severe_slow_successes_1h,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND normalized_outcome = 'success' AND duration_ms >= degraded_threshold_ms)::int AS degraded_successes_24h,
	COUNT(*) FILTER (WHERE event_type <> 'probe' AND normalized_outcome = 'success' AND (duration_ms >= {{client_timeout_ms}} OR sync_duration_ms >= {{sync_slow_ms}}))::int AS severe_slow_successes_24h,
	percentile_cont(0.5) WITHIN GROUP (ORDER BY CASE WHEN event_type <> 'probe' AND normalized_outcome = 'success' THEN duration_ms END)::int AS p50_ms,
	-- The scheduler consumes this compatibility field as its adaptive P95
	-- timeout signal. Keep the fast recent query on the same percentile as the
	-- full 24h query; using P90 here made the timeout envelope jump whenever the
	-- realtime layer refreshed and cancelled the slow tail prematurely.
	percentile_cont(0.95) WITHIN GROUP (ORDER BY CASE WHEN event_type <> 'probe' AND normalized_outcome = 'success' THEN duration_ms END)::int AS p90_ms,
	COUNT(*) FILTER (WHERE is_consecutive_failure)::int AS consecutive_failures,
	COUNT(*) FILTER (WHERE is_consecutive_slow)::int AS consecutive_slow,
	(array_agg(last_failure_error_type ORDER BY rn) FILTER (WHERE last_failure_error_type IS NOT NULL))[1] AS last_error_type,
	-- Probe successes restore eligibility but do not count as recent real
	-- traffic for scheduler health evidence.
	MAX(created_at) FILTER (WHERE event_type <> 'probe' AND normalized_outcome = 'success') AS last_success_at,
	(array_agg(created_at ORDER BY rn) FILTER (WHERE last_failure_error_type IS NOT NULL))[1] AS last_failure_at,
	-- 最近 {{probe_recovery_run}} 次探测需全部成功，而不是只看最近一次
	-- （见 probeRecoverySuccessRun 的说明）。array_position 给出"最新一次探测失败"
	-- 的位置：位置超过门槛数即说明最近门槛次全是成功；无失败时返回 NULL，用
	-- 门槛数+1 兜底。同时要求探测样本数达到门槛，避免只有一次探测就判定恢复。
	COALESCE(
		array_length(array_agg(rn ORDER BY rn) FILTER (WHERE event_type = 'probe'), 1) >= {{probe_recovery_run}}
		AND COALESCE(array_position(
			array_agg(normalized_outcome = 'success' ORDER BY rn) FILTER (WHERE event_type = 'probe'),
			false
		), {{probe_recovery_run}} + 1) > {{probe_recovery_run}},
		false
	)
		AND (
			MAX(created_at) FILTER (WHERE event_type <> 'probe' AND normalized_outcome = 'failure') IS NULL
			OR (array_agg(created_at ORDER BY rn) FILTER (WHERE event_type = 'probe'))[1]
				> MAX(created_at) FILTER (WHERE event_type <> 'probe' AND normalized_outcome = 'failure')
		) AS probe_recovery_ready
FROM final
GROUP BY group_id, account_id`

var loadFastRecentDispatchMetricsAllQuery = withSQLTokens(loadFastRecentDispatchMetricsAllQueryTemplate)

func (p *SnapshotProvider) loadEventMetricsAllSince(ctx context.Context, start time.Time) (map[string]map[string]eventMetric, error) {
	now := p.now()
	// $3 仍然是 5 分钟真实请求窗口；$4 是探测恢复保鲜窗口，两者语义不同，不能共用。
	rows, err := p.db.QueryContext(
		ctx,
		loadEventMetricsAllQuery,
		start,
		now.Add(-30*time.Minute),
		now.Add(-5*time.Minute),
		now.Add(-p.probeRecoveryFreshness()),
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	columns, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	out := map[string]map[string]eventMetric{}
	for rows.Next() {
		var groupID string
		var accountID string
		var metric eventMetric
		if err := rows.Scan(eventMetricDestinations(&metric, &accountID, &groupID, len(columns) >= 30)...); err != nil {
			return nil, err
		}
		if out[groupID] == nil {
			out[groupID] = map[string]eventMetric{}
		}
		out[groupID][accountID] = metric
	}
	return out, rows.Err()
}

func channelCandidate(groupID string, account storage.Sub2APIAccount, config channelConfig, metric eventMetric) core.ChannelCandidate {
	return channelCandidateAt(groupID, account, config, metric, core.NowMS())
}

func channelCandidateAt(groupID string, account storage.Sub2APIAccount, config channelConfig, metric eventMetric, nowMS int64) core.ChannelCandidate {
	enabled := account.Schedulable && accountStatusEnabled(account.Status)
	if config.present {
		enabled = enabled && config.enabled
	}
	// 配额耗尽挂起：到点自动恢复，所以只比较时间戳，不需要额外的清理任务。
	if config.suspendedUntilMS != nil && *config.suspendedUntilMS > nowMS {
		enabled = false
	}
	maxConcurrency := account.Concurrency
	if config.present && config.maxConcurrency > 0 {
		maxConcurrency = config.maxConcurrency
	}
	manualPriority := 0
	if config.present {
		manualPriority = config.manualPriority
	}
	// Probe events are deliberately excluded from requests24h.  An account
	// with no real-request samples is idle, not a proven 100% healthy account.
	// Keep the scheduler's legacy score neutral until real traffic exists.
	successRate := 0.0
	errorRate := 0.0
	if metric.requests24h > 0 {
		successRate = float64(metric.successes24h) / float64(metric.requests24h)
		errorRate = float64(metric.failures24h) / float64(metric.requests24h)
	}

	// 由最近事件特征推导健康状态与冷却：auth/quota 硬禁用，rate/overload 短冷却，
	// transient 错误连续达阈值后短冷却，成功则清零失败回到 healthy。
	// 冷却到期基于 LastFailureAt（对应错误的发生时间）计算，不随其他事件或刷新续期。
	lastErrorType := core.ErrorType("")
	if metric.lastErrorType.Valid {
		lastErrorType = core.ErrorType(metric.lastErrorType.String)
	}
	var lastFailureAt time.Time
	if metric.lastFailureAt.Valid {
		lastFailureAt = metric.lastFailureAt.Time
	}
	health := core.DeriveHealth(core.HealthDerivationInput{
		Enabled:             enabled,
		ConsecutiveFailures: metric.consecutiveFailures,
		LastErrorType:       lastErrorType,
		LastFailureAt:       lastFailureAt,
	}, nowMS)

	// Sub2API dispatches smaller account_groups.priority values first inside a
	// group. accounts.priority remains only the native SQL tie-break and is not
	// mixed with SubPilot's larger-is-better manual priority.
	candidate := core.ChannelCandidate{
		AccountID:             account.ID,
		Name:                  account.Name,
		Platform:              account.Platform,
		AccountType:           account.Type,
		GroupIDs:              []string{groupID},
		ModelPatterns:         accountModelPatterns(account.Credentials),
		Enabled:               enabled,
		HealthStatus:          health.HealthStatus,
		CooldownUntilMS:       health.CooldownUntilMS,
		QuotaSuspendedUntilMS: config.suspendedUntilMS,
		LastErrorType:         lastErrorType,
		MaxConcurrency:        maxConcurrency,
		NativePriority:        account.GroupPriority,
		ManualPriority:        manualPriority,
		ClientType:            config.clientType,
		Requests24h:           metric.requests24h,
		SuccessRate24h:        successRate,
		ErrorRate24h:          errorRate,
		ConsecutiveFailures:   metric.consecutiveFailures,
		ConsecutiveSlow:       metric.consecutiveSlow,
		Metrics5m:             metric.metrics5m,
		Metrics30m:            metric.metrics30m,
		Metrics1h:             metric.metrics1h,
		ProbeRecoveryReady:    metric.probeRecoveryReady,
		Metrics24h: core.WindowMetrics{
			Requests:            metric.requests24h,
			Successes:           metric.successes24h,
			Failures:            metric.failures24h,
			DegradedSuccesses:   metric.degradedSuccesses24h,
			SevereSlowSuccesses: metric.severeSlowSuccesses24h,
		},
	}
	if config.costCNYPerOfficialUSD.Valid && config.costCNYPerOfficialUSD.Float64 > 0 {
		cost := config.costCNYPerOfficialUSD.Float64
		candidate.CostCNYPerOfficialUSD = &cost
	} else if account.RateMultiplier > 0 {
		// Keep runtime selection aligned with the dashboard's established cost
		// fallback. Newly imported accounts should not become an artificial 999
		// cost merely because their SubPilot-specific acquisition cost has not
		// been configured yet.
		cost := account.RateMultiplier
		candidate.CostCNYPerOfficialUSD = &cost
	}
	if metric.p50MS.Valid {
		p50 := int(metric.p50MS.Int64)
		candidate.TTFTP50MS = &p50
	}
	if metric.p90MS.Valid {
		p90 := int(metric.p90MS.Int64)
		candidate.TTFTP90MS = &p90
	}
	if metric.lastSuccessAt.Valid {
		age := nowMS - metric.lastSuccessAt.Time.UnixMilli()
		if age < 0 {
			age = 0
		}
		candidate.LastSuccessAgeMS = &age
	}
	return candidate
}

func accountStatusEnabled(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "", "active", "enabled", "healthy":
		return true
	default:
		return false
	}
}

type AdminStore struct {
	db                 *sql.DB
	observationsOnly   bool
	allowMembership    bool
	newAPIDB           *sql.DB
	newAPIQuotaPerUnit float64
	timelineMu         stdsync.Mutex
	timelineCache      map[string]dashboardTimelineCacheEntry
	timelineVersion    map[string]uint64
}

// ObservationsOnly avoids mirroring quota suspensions into gateway accounts.
// Configure once during engine initialization, before starting any workers.
func (s *AdminStore) ObservationsOnly() { s.observationsOnly = true }

// Only an explicit operator grant may permit a cost change to reassign accounts.
func (s *AdminStore) AllowMembershipChanges() { s.allowMembership = true }

type dashboardTimelineCacheEntry struct {
	timeline, usageTimeline, probeTimeline []httpapi.DashboardTimelinePointDTO
	probeLogs                              []httpapi.DashboardProbeLogDTO
	latestTTFT, latestPing                 *int
	expiresAt                              time.Time
}

const dashboardTimelineCacheTTL = 45 * time.Second
const dashboardGroupTimelineTimeout = 10 * time.Second
const dashboardOptionalQueryTimeout = 10 * time.Second

// dashboardEventMetricsTimeout bounds the combined success/failure aggregate.
// The usage-only fallback below keeps real request counters available when
// failure classification is slow on a busy production database.
const dashboardEventMetricsTimeout = 1 * time.Second
const dashboardEventMetricsFallbackTimeout = 2 * time.Second
const dashboardHealthQueryTimeout = 2 * time.Second
const dashboardHealthUnknownGrade = "unknown"

// independentDashboardQueryContext keeps request-scoped values while giving
// each bounded dashboard query its own complete timeout budget. Optional
// queries must not inherit a nearly exhausted deadline from earlier queries.
func independentDashboardQueryContext(parent context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(parent), timeout)
}

func NewAdminStore(db *sql.DB) *AdminStore {
	return NewAdminStoreWithNewAPIDB(db, nil, 500000)
}

func NewAdminStoreWithNewAPIDB(db *sql.DB, newAPIDB *sql.DB, newAPIQuotaPerUnit float64) *AdminStore {
	if newAPIQuotaPerUnit <= 0 {
		newAPIQuotaPerUnit = 500000
	}
	return &AdminStore{db: db, newAPIDB: newAPIDB, newAPIQuotaPerUnit: newAPIQuotaPerUnit}
}

func (s *AdminStore) GetGroupConfig(ctx context.Context, groupID string) (httpapi.GroupConfigDTO, error) {
	const query = `
SELECT group_id, enabled, sticky_ttl_ms, max_acceptable_ttft_ms, forced_account_id, forced_fallback, probe_interval_seconds, COALESCE(policy->>'dispatch_strategy', 'stable_first'), COALESCE((policy->>'include_non_stream_usage')::boolean, true), COALESCE(policy, '{}'::jsonb), COALESCE(preferred_account_id, '')
FROM subpilot_group_configs
WHERE group_id = $1`
	var config httpapi.GroupConfigDTO
	var forcedAccountID sql.NullString
	var forcedFallback sql.NullString
	var policyJSON []byte
	err := s.db.QueryRowContext(ctx, query, groupID).Scan(
		&config.GroupID,
		&config.Enabled,
		&config.StickyTTLMS,
		&config.MaxAcceptableTTFTMS,
		&forcedAccountID,
		&forcedFallback,
		&config.ProbeIntervalSeconds,
		&config.DispatchStrategy,
		&config.IncludeNonStreamUsage,
		&policyJSON,
		&config.PreferredAccountID,
	)
	if err == sql.ErrNoRows {
		return httpapi.GroupConfigDTO{GroupID: groupID, Enabled: true, ForcedFallback: "smart", DispatchStrategy: string(core.DispatchStrategyStableFirst), IncludeNonStreamUsage: true, DispatchAdaptiveTimeout: true}, nil
	}
	if err != nil {
		return httpapi.GroupConfigDTO{}, err
	}
	config.ForcedAccountID = forcedAccountID.String
	if forcedFallback.Valid && forcedFallback.String != "" {
		config.ForcedFallback = forcedFallback.String
	} else {
		config.ForcedFallback = "smart"
	}
	config.DispatchStrategy = normalizeDispatchStrategy(config.DispatchStrategy)
	if len(policyJSON) > 0 {
		_ = json.Unmarshal(policyJSON, &config)
		var policyFields map[string]json.RawMessage
		if json.Unmarshal(policyJSON, &policyFields) == nil {
			if _, configured := policyFields["dispatch_adaptive_timeout"]; !configured {
				config.DispatchAdaptiveTimeout = true
			} else {
				config.DispatchAdaptiveTimeoutConfigured = true
			}
		}
		config.GroupID = groupID
	}
	return config, nil
}

func (s *AdminStore) SaveGroupConfig(ctx context.Context, config httpapi.GroupConfigDTO) error {
	if config.ForcedFallback == "" {
		config.ForcedFallback = "smart"
	}
	config.DispatchStrategy = normalizeDispatchStrategy(config.DispatchStrategy)
	policyFields := map[string]any{
		"dispatch_strategy":                config.DispatchStrategy,
		"include_non_stream_usage":         config.IncludeNonStreamUsage,
		"dispatch_max_attempts":            config.DispatchMaxAttempts,
		"dispatch_retry_budget_ms":         config.DispatchRetryBudgetMS,
		"dispatch_image_retry_budget_ms":   config.DispatchImageRetryBudgetMS,
		"dispatch_adaptive_timeout":        config.DispatchAdaptiveTimeout,
		"dispatch_adaptive_timeout_min_ms": config.DispatchAdaptiveTimeoutMinMS,
		"dispatch_adaptive_timeout_max_ms": config.DispatchAdaptiveTimeoutMaxMS,
		"dispatch_adaptive_timeout_factor": config.DispatchAdaptiveTimeoutFactor,
		"dispatch_model_policies":          config.DispatchModelPolicies,
	}
	// 调度口味覆盖：nil 会写成 JSON null。policy 列是 `||` 合并更新，省略这个
	// 键等于"保持原样"，那样用户就永远无法把分组改回系统默认；显式写 null
	// 才能真正清掉历史覆盖。
	policyFields["dispatch_tuning"] = config.DispatchTuning
	policyJSON, err := json.Marshal(policyFields)
	if err != nil {
		return err
	}
	const query = `
INSERT INTO subpilot_group_configs (
	group_id, enabled, sticky_ttl_ms, max_acceptable_ttft_ms, forced_account_id, forced_fallback, probe_interval_seconds, preferred_account_id, policy, updated_at
) VALUES ($1, $2, $3, $4, NULLIF($5, ''), $6, $7, $8, $9::jsonb, now())
ON CONFLICT (group_id) DO UPDATE SET
	enabled = EXCLUDED.enabled,
	sticky_ttl_ms = EXCLUDED.sticky_ttl_ms,
	max_acceptable_ttft_ms = EXCLUDED.max_acceptable_ttft_ms,
	forced_account_id = EXCLUDED.forced_account_id,
	forced_fallback = EXCLUDED.forced_fallback,
	probe_interval_seconds = EXCLUDED.probe_interval_seconds,
	preferred_account_id = EXCLUDED.preferred_account_id,
	policy = COALESCE(subpilot_group_configs.policy, '{}'::jsonb) || EXCLUDED.policy,
	updated_at = now()`
	// 两列的空值语义不同，别再给 preferred_account_id 加 NULLIF：
	//   forced_account_id     可空，'' 用 NULLIF 转成 NULL 表示未设置；
	//   preferred_account_id  是 TEXT NOT NULL DEFAULT ''（迁移 023），'' 本身就是"未设置"。
	// 曾把 $8 也写成 NULLIF($8, '')，前端传空串时 upsert 直接撞 NOT NULL，
	// 所有分组的 PUT /v1/admin/groups/{id}/config 报 503 "group config unavailable"。
	_, err = s.db.ExecContext(ctx, query,
		config.GroupID,
		config.Enabled,
		config.StickyTTLMS,
		config.MaxAcceptableTTFTMS,
		config.ForcedAccountID,
		config.ForcedFallback,
		config.ProbeIntervalSeconds,
		config.PreferredAccountID,
		policyJSON,
	)
	return err
}

var dynamicGroupPlatforms = map[string]struct{}{
	"openai": {}, "anthropic": {}, "gemini": {}, "grok": {},
	"antigravity": {}, "openrouter": {}, "xiaoapi": {},
}

func validateDynamicGroupInput(input httpapi.DynamicGroupInput) (httpapi.DynamicGroupInput, error) {
	input.Name = strings.TrimSpace(input.Name)
	input.Platform = strings.ToLower(strings.TrimSpace(input.Platform))
	if input.Name == "" || len(input.Name) > 100 {
		return input, errors.New("group name must be between 1 and 100 characters")
	}
	if _, ok := dynamicGroupPlatforms[input.Platform]; !ok {
		return input, fmt.Errorf("unsupported group platform %q", input.Platform)
	}
	if input.RateMultiplier <= 0 {
		return input, errors.New("rateMultiplier must be > 0")
	}
	if input.AutoAssignAccountsByRate {
		if input.AutoAssignMaxRate == nil {
			return input, errors.New("autoAssignMaxRate is required when automatic account assignment is enabled")
		}
		if *input.AutoAssignMaxRate < 0 {
			return input, errors.New("autoAssignMaxRate must be >= 0")
		}
	} else {
		input.AutoAssignMaxRate = nil
	}
	return input, nil
}

func scanDynamicGroup(row interface{ Scan(...any) error }) (httpapi.DynamicGroupDTO, error) {
	var group httpapi.DynamicGroupDTO
	var maxRate sql.NullFloat64
	err := row.Scan(&group.ID, &group.Name, &group.Platform, &group.RateMultiplier, &group.AutoAssignAccountsByRate, &maxRate)
	if maxRate.Valid {
		group.AutoAssignMaxRate = &maxRate.Float64
	}
	return group, err
}

func (s *AdminStore) CreateDynamicGroup(ctx context.Context, input httpapi.DynamicGroupInput) (httpapi.DynamicGroupDTO, error) {
	input, err := validateDynamicGroupInput(input)
	if err != nil {
		return httpapi.DynamicGroupDTO{}, err
	}
	const query = `
INSERT INTO groups (name, platform, rate_multiplier, auto_assign_accounts_by_rate, auto_assign_max_rate, status, subscription_type, is_exclusive)
VALUES ($1, $2, $3, $4, $5, 'active', 'standard', false)
RETURNING id::text, name, platform, rate_multiplier, auto_assign_accounts_by_rate, auto_assign_max_rate`
	group, err := scanDynamicGroup(s.db.QueryRowContext(ctx, query,
		input.Name, input.Platform, input.RateMultiplier, input.AutoAssignAccountsByRate, input.AutoAssignMaxRate,
	))
	if err != nil {
		return httpapi.DynamicGroupDTO{}, err
	}
	return group, nil
}

func (s *AdminStore) UpdateDynamicGroup(ctx context.Context, groupID string, input httpapi.DynamicGroupInput) (httpapi.DynamicGroupDTO, error) {
	input, err := validateDynamicGroupInput(input)
	if err != nil {
		return httpapi.DynamicGroupDTO{}, err
	}
	const query = `
UPDATE groups
SET name = $2,
    platform = $3,
    rate_multiplier = $4,
    auto_assign_accounts_by_rate = $5,
    auto_assign_max_rate = $6,
    updated_at = now()
WHERE id::text = $1 AND deleted_at IS NULL
RETURNING id::text, name, platform, rate_multiplier, auto_assign_accounts_by_rate, auto_assign_max_rate`
	group, err := scanDynamicGroup(s.db.QueryRowContext(ctx, query,
		strings.TrimSpace(groupID), input.Name, input.Platform, input.RateMultiplier, input.AutoAssignAccountsByRate, input.AutoAssignMaxRate,
	))
	if err == sql.ErrNoRows {
		return httpapi.DynamicGroupDTO{}, fmt.Errorf("group %s not found", groupID)
	}
	if err != nil {
		return httpapi.DynamicGroupDTO{}, err
	}
	return group, nil
}

func (s *AdminStore) GetChannelConfig(ctx context.Context, accountID string) (httpapi.ChannelConfigDTO, error) {
	const query = `
SELECT account_id, enabled, manual_priority, max_concurrency, cost_cny_per_official_usd, probe_interval_seconds, probe_model, probe_prompt, probe_as_claude_code, client_type
FROM subpilot_channel_configs
WHERE account_id = $1`
	var config httpapi.ChannelConfigDTO
	var cost sql.NullFloat64
	var probeModel sql.NullString
	var probePrompt string
	err := s.db.QueryRowContext(ctx, query, accountID).Scan(
		&config.AccountID,
		&config.Enabled,
		&config.ManualPriority,
		&config.MaxConcurrency,
		&cost,
		&config.ProbeIntervalSeconds,
		&probeModel,
		&probePrompt,
		&config.ProbeAsClaudeCode,
		&config.ClientType,
	)
	if err == sql.ErrNoRows {
		return httpapi.ChannelConfigDTO{AccountID: accountID, Enabled: true}, nil
	}
	if err != nil {
		return httpapi.ChannelConfigDTO{}, err
	}
	if cost.Valid {
		config.CostCNYPerOfficialUSD = &cost.Float64
	}
	config.ProbeModel = probeModel.String
	config.ProbePrompt = probePrompt
	return config, nil
}

func (s *AdminStore) SaveChannelConfig(ctx context.Context, config httpapi.ChannelConfigDTO) error {
	cost := 0.0
	if config.CostCNYPerOfficialUSD != nil {
		cost = *config.CostCNYPerOfficialUSD
	}

	// 用事务保证 channel_configs 更新与成本价格历史写入原子一致。
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()

	// 1. 先读当前成本价，用于判断是否变化（避免无变化时重复写历史）。
	var oldCost sql.NullFloat64
	err = tx.QueryRowContext(ctx,
		`SELECT cost_cny_per_official_usd FROM subpilot_channel_configs WHERE account_id = $1`,
		config.AccountID,
	).Scan(&oldCost)
	if err != nil && err != sql.ErrNoRows {
		return err
	}

	// 2. UPSERT 渠道配置。
	const upsertQuery = `
INSERT INTO subpilot_channel_configs (
    account_id, enabled, manual_priority, max_concurrency, cost_cny_per_official_usd, probe_interval_seconds, probe_model, probe_prompt, probe_as_claude_code, client_type, updated_at
) VALUES ($1, $2, $3, $4, $5, $6, NULLIF($7, ''), $8, $9, $10, now())
ON CONFLICT (account_id) DO UPDATE SET
    enabled = EXCLUDED.enabled,
    manual_priority = EXCLUDED.manual_priority,
    max_concurrency = EXCLUDED.max_concurrency,
    cost_cny_per_official_usd = EXCLUDED.cost_cny_per_official_usd,
    probe_interval_seconds = EXCLUDED.probe_interval_seconds,
    probe_model = EXCLUDED.probe_model,
    probe_prompt = EXCLUDED.probe_prompt,
    probe_as_claude_code = EXCLUDED.probe_as_claude_code,
    client_type = EXCLUDED.client_type,
    updated_at = now()`
	if _, err := tx.ExecContext(ctx, upsertQuery,
		config.AccountID, config.Enabled, config.ManualPriority,
		config.MaxConcurrency, cost, config.ProbeIntervalSeconds, config.ProbeModel,
		strings.TrimSpace(config.ProbePrompt), config.ProbeAsClaudeCode,
		strings.TrimSpace(config.ClientType),
	); err != nil {
		return err
	}

	// 3. 维护成本价格历史（仅当成本价变化或尚无历史时）。
	//    价格未变 → 不重复写历史。
	//    价格变化 → 关闭上一条 open-ended 历史，插入新 open-ended 历史。
	//    无历史记录 → 补一条 open-ended 历史作为兜底（兼容旧数据/直接改 DB 的场景）。
	//    注意：成本价历史只保证通过 SubPilot 后台/API 修改时准确；直接改 DB 不追踪。
	costChanged := !oldCost.Valid || oldCost.Float64 != cost
	if err := upsertCostHistory(ctx, tx, config.AccountID, cost, costChanged); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return err
	}
	tx = nil
	return nil
}

// SetChannelScheduling mirrors Sub2API's account scheduling switch while keeping
// SubPilot's local channel switch in sync.
func (s *AdminStore) SetChannelScheduling(ctx context.Context, accountID string, enabled bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.ExecContext(ctx, `UPDATE accounts SET schedulable = $2, updated_at = now() WHERE id::text = $1 AND deleted_at IS NULL`, accountID, enabled)
	if err != nil {
		return err
	}
	if affected, err := result.RowsAffected(); err != nil || affected != 1 {
		if err != nil {
			return err
		}
		return fmt.Errorf("account %s not found", accountID)
	}
	_, err = tx.ExecContext(ctx, `
INSERT INTO subpilot_channel_configs (account_id, enabled, updated_at)
VALUES ($1, $2, now())
ON CONFLICT (account_id) DO UPDATE SET enabled = EXCLUDED.enabled, updated_at = now()`, accountID, enabled)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (s *AdminStore) SetChannelDynamicGroupEnabled(ctx context.Context, accountID string, enabled bool) error {
	result, err := s.db.ExecContext(ctx, `
INSERT INTO subpilot_channel_configs (account_id, dynamic_group_enabled, updated_at)
SELECT a.id::text, $2, now()
FROM accounts a
WHERE a.id::text = $1 AND a.deleted_at IS NULL
ON CONFLICT (account_id) DO UPDATE SET
    dynamic_group_enabled = EXCLUDED.dynamic_group_enabled,
    updated_at = now()`, strings.TrimSpace(accountID), enabled)
	if err != nil {
		return err
	}
	if affected, err := result.RowsAffected(); err != nil || affected != 1 {
		if err != nil {
			return err
		}
		return fmt.Errorf("account %s not found", accountID)
	}
	return nil
}

// upsertCostHistory 在事务内维护某账号的成本价格历史。
//   - costChanged=true：关闭上一条 open-ended 历史（effective_to=now），插入新 open-ended 历史。
//   - costChanged=false 但无任何历史：补一条 open-ended 历史作为兜底（旧数据迁移）。
//   - costChanged=false 且已有历史：无操作（不重复写）。
func upsertCostHistory(ctx context.Context, tx *sql.Tx, accountID string, cost float64, costChanged bool) error {
	if cost <= 0 {
		// 0 表示未配置有效成本价。若此前有 open-ended 历史，关闭它，避免旧价格继续覆盖
		// 当前"未配置"状态；若本次价格未变化，则无需查询/写入历史。
		if costChanged {
			_, err := tx.ExecContext(ctx,
				`UPDATE subpilot_channel_cost_history SET effective_to = now()
				 WHERE account_id = $1 AND effective_to IS NULL`,
				accountID,
			)
			return err
		}
		return nil
	}
	if costChanged {
		// 关闭上一条 open-ended 历史。
		if _, err := tx.ExecContext(ctx,
			`UPDATE subpilot_channel_cost_history SET effective_to = now()
			 WHERE account_id = $1 AND effective_to IS NULL`,
			accountID,
		); err != nil {
			return err
		}
		// 插入新 open-ended 历史。
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO subpilot_channel_cost_history (account_id, cost_cny_per_official_usd, effective_from, effective_to)
			 VALUES ($1, $2, now(), NULL)`,
			accountID, cost,
		); err != nil {
			return err
		}
		return nil
	}
	// 价格未变：若该账号无任何历史记录，补一条兜底（兼容旧数据）。
	var exists bool
	err := tx.QueryRowContext(ctx,
		`SELECT EXISTS(SELECT 1 FROM subpilot_channel_cost_history WHERE account_id = $1)`,
		accountID,
	).Scan(&exists)
	if err != nil {
		return err
	}
	if !exists {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO subpilot_channel_cost_history (account_id, cost_cny_per_official_usd, effective_from, effective_to)
			 VALUES ($1, $2, '1970-01-01'::timestamptz, NULL)`,
			accountID, cost,
		); err != nil {
			return err
		}
	}
	return nil
}

func (s *AdminStore) GetRuntimeConfig(ctx context.Context) (httpapi.RuntimeConfigDTO, error) {
	const query = `
SELECT
	COALESCE((SELECT value FROM subpilot_runtime_settings WHERE key = 'dispatch_enabled'), 'false') AS dispatch_enabled,
	COALESCE((SELECT value FROM subpilot_runtime_settings WHERE key = 'dispatch_fail_open'), 'true') AS dispatch_fail_open,
	COALESCE((SELECT value FROM subpilot_runtime_settings WHERE key = 'dispatch_select_timeout_ms'), '80') AS dispatch_select_timeout_ms,
	COALESCE((SELECT value FROM subpilot_runtime_settings WHERE key = 'dispatch_auto_bypass_failures'), '3') AS dispatch_auto_bypass_failures,
	COALESCE((SELECT value FROM subpilot_runtime_settings WHERE key = 'dispatch_auto_recover'), 'true') AS dispatch_auto_recover,
	COALESCE((SELECT value FROM subpilot_runtime_settings WHERE key = 'probe_enabled'), 'false') AS probe_enabled,
	COALESCE((SELECT value FROM subpilot_runtime_settings WHERE key = 'probe_interval_seconds'), '900') AS probe_interval_seconds,
	COALESCE((SELECT value FROM subpilot_runtime_settings WHERE key = 'probe_image_interval_seconds'), '1200') AS probe_image_interval_seconds,
	COALESCE((SELECT value FROM subpilot_runtime_settings WHERE key = 'probe_jitter_seconds'), '0') AS probe_jitter_seconds,
	COALESCE((SELECT value FROM subpilot_runtime_settings WHERE key = 'probe_max_concurrent_accounts'), '8') AS probe_max_concurrent_accounts,
	COALESCE((SELECT value FROM subpilot_runtime_settings WHERE key = 'probe_timeout_seconds'), '30') AS probe_timeout_seconds,
	COALESCE((SELECT value FROM subpilot_runtime_settings WHERE key = 'probe_retry_count'), '1') AS probe_retry_count,
	COALESCE((SELECT value FROM subpilot_runtime_settings WHERE key = 'alert_merge_window_minutes'), '30') AS alert_merge_window_minutes,
		COALESCE((SELECT value FROM subpilot_runtime_settings WHERE key = 'data_retention_days'), '7') AS data_retention_days,
		COALESCE((SELECT value FROM subpilot_runtime_settings WHERE key = 'dispatch_oauth_preference'), 'prefer_healthy') AS dispatch_oauth_preference`
	var rawDispatch, rawDispatchFailOpen, rawDispatchTimeout, rawDispatchBypassFailures, rawDispatchAutoRecover string
	var rawProbe, rawProbeInterval, rawProbeImageInterval, rawProbeJitter, rawProbeConcurrency, rawProbeTimeout, rawProbeRetries string
	var rawAlertMergeWindow, rawDataRetention, rawOAuthPreference string
	err := s.db.QueryRowContext(ctx, query).Scan(
		&rawDispatch,
		&rawDispatchFailOpen,
		&rawDispatchTimeout,
		&rawDispatchBypassFailures,
		&rawDispatchAutoRecover,
		&rawProbe,
		&rawProbeInterval,
		&rawProbeImageInterval,
		&rawProbeJitter,
		&rawProbeConcurrency,
		&rawProbeTimeout,
		&rawProbeRetries,
		&rawAlertMergeWindow,
		&rawDataRetention,
		&rawOAuthPreference,
	)
	if err != nil {
		return httpapi.RuntimeConfigDTO{}, err
	}
	dispatchEnabled, err := parseRuntimeBool(rawDispatch)
	if err != nil {
		return httpapi.RuntimeConfigDTO{}, err
	}
	dispatchFailOpen, err := parseRuntimeBool(rawDispatchFailOpen)
	if err != nil {
		return httpapi.RuntimeConfigDTO{}, err
	}
	dispatchTimeout, err := parseRuntimePositiveInt(rawDispatchTimeout, 80)
	if err != nil {
		return httpapi.RuntimeConfigDTO{}, err
	}
	dispatchBypassFailures, err := parseRuntimePositiveInt(rawDispatchBypassFailures, 3)
	if err != nil {
		return httpapi.RuntimeConfigDTO{}, err
	}
	dispatchAutoRecover, err := parseRuntimeBool(rawDispatchAutoRecover)
	if err != nil {
		return httpapi.RuntimeConfigDTO{}, err
	}
	probeEnabled, err := parseRuntimeBool(rawProbe)
	if err != nil {
		return httpapi.RuntimeConfigDTO{}, err
	}
	probeIntervalSeconds, err := parseRuntimePositiveInt(rawProbeInterval, 900)
	if err != nil {
		return httpapi.RuntimeConfigDTO{}, err
	}
	probeImageIntervalSeconds, err := parseRuntimePositiveInt(rawProbeImageInterval, 1200)
	if err != nil {
		return httpapi.RuntimeConfigDTO{}, err
	}
	probeJitterSeconds, err := parseRuntimeNonNegativeInt(rawProbeJitter, 0)
	if err != nil {
		return httpapi.RuntimeConfigDTO{}, err
	}
	probeConcurrency, err := parseRuntimePositiveInt(rawProbeConcurrency, 8)
	if err != nil {
		return httpapi.RuntimeConfigDTO{}, err
	}
	probeTimeout, err := parseRuntimePositiveInt(rawProbeTimeout, 30)
	if err != nil {
		return httpapi.RuntimeConfigDTO{}, err
	}
	probeRetries, err := parseRuntimeNonNegativeInt(rawProbeRetries, 1)
	if err != nil {
		return httpapi.RuntimeConfigDTO{}, err
	}
	alertMergeWindow, err := parseRuntimeNonNegativeInt(rawAlertMergeWindow, 30)
	if err != nil {
		return httpapi.RuntimeConfigDTO{}, err
	}
	dataRetentionDays, err := parseRuntimePositiveInt(rawDataRetention, 7)
	if err != nil {
		return httpapi.RuntimeConfigDTO{}, err
	}
	dataRetentionDays, err = NormalizeDataRetentionDays(dataRetentionDays)
	if err != nil {
		dataRetentionDays = 7
	}
	return httpapi.RuntimeConfigDTO{
		DispatchEnabled:            dispatchEnabled,
		DispatchOAuthPreference:    normalizeOAuthPreference(rawOAuthPreference),
		DispatchFailOpen:           dispatchFailOpen,
		DispatchSelectTimeoutMS:    dispatchTimeout,
		DispatchAutoBypassFailures: dispatchBypassFailures,
		DispatchAutoRecover:        dispatchAutoRecover,
		ProbeEnabled:               probeEnabled,
		ProbeIntervalSeconds:       probeIntervalSeconds,
		ProbeImageIntervalSeconds:  probeImageIntervalSeconds,
		ProbeJitterSeconds:         probeJitterSeconds,
		ProbeMaxConcurrentAccounts: probeConcurrency,
		ProbeTimeoutSeconds:        probeTimeout,
		ProbeRetryCount:            probeRetries,
		AlertMergeWindowMinutes:    alertMergeWindow,
		DataRetentionDays:          dataRetentionDays,
	}, nil
}

func (s *AdminStore) SaveRuntimeConfig(ctx context.Context, config httpapi.RuntimeConfigDTO) error {
	const query = `
INSERT INTO subpilot_runtime_settings (key, value, updated_at)
VALUES ($1, $2, now())
ON CONFLICT (key) DO UPDATE SET
	value = EXCLUDED.value,
	updated_at = now()`
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if config.ProbeIntervalSeconds <= 0 {
		config.ProbeIntervalSeconds = 900
	}
	if config.ProbeImageIntervalSeconds <= 0 {
		config.ProbeImageIntervalSeconds = 1200
	}
	if config.ProbeJitterSeconds < 0 {
		config.ProbeJitterSeconds = 0
	}
	if config.ProbeJitterSeconds > 3600 {
		config.ProbeJitterSeconds = 3600
	}
	dataRetentionDays, err := NormalizeDataRetentionDays(config.DataRetentionDays)
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	settings := [][2]string{
		{"dispatch_enabled", strconv.FormatBool(config.DispatchEnabled)},
		{"dispatch_oauth_preference", normalizeOAuthPreference(config.DispatchOAuthPreference)},
		{"dispatch_fail_open", strconv.FormatBool(config.DispatchFailOpen)},
		{"dispatch_select_timeout_ms", strconv.Itoa(defaultPositive(config.DispatchSelectTimeoutMS, 80))},
		{"dispatch_auto_bypass_failures", strconv.Itoa(defaultPositive(config.DispatchAutoBypassFailures, 3))},
		{"dispatch_auto_recover", strconv.FormatBool(config.DispatchAutoRecover)},
		{"probe_enabled", strconv.FormatBool(config.ProbeEnabled)},
		{"probe_interval_seconds", strconv.Itoa(config.ProbeIntervalSeconds)},
		{"probe_image_interval_seconds", strconv.Itoa(config.ProbeImageIntervalSeconds)},
		{"probe_jitter_seconds", strconv.Itoa(config.ProbeJitterSeconds)},
		{"probe_max_concurrent_accounts", strconv.Itoa(defaultPositive(config.ProbeMaxConcurrentAccounts, 8))},
		{"probe_timeout_seconds", strconv.Itoa(defaultPositive(config.ProbeTimeoutSeconds, 30))},
		{"probe_retry_count", strconv.Itoa(max(0, config.ProbeRetryCount))},
		{"alert_merge_window_minutes", strconv.Itoa(max(0, config.AlertMergeWindowMinutes))},
		{"data_retention_days", strconv.Itoa(dataRetentionDays)},
	}
	for _, setting := range settings {
		if _, err := tx.ExecContext(ctx, query, setting[0], setting[1]); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

func (s *AdminStore) RecordBackgroundTaskStatus(ctx context.Context, task string, success bool, message string, runAt int64) error {
	task = strings.TrimSpace(task)
	switch task {
	case "balance_sync", "cost_sync", "probe":
	default:
		return fmt.Errorf("unsupported background task %q", task)
	}
	const query = `
INSERT INTO subpilot_runtime_settings (key, value, updated_at)
VALUES ($1, $2, now())
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now()`
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	values := [][2]string{
		{"background_task_" + task + "_last_run_time", strconv.FormatInt(runAt, 10)},
		{"background_task_" + task + "_last_success", strconv.FormatBool(success)},
		{"background_task_" + task + "_last_message", strings.TrimSpace(message)},
	}
	for _, value := range values {
		if _, err := tx.ExecContext(ctx, query, value[0], value[1]); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *AdminStore) ClaimNotificationDedup(ctx context.Context, key string, windowMinutes int, now int64) (bool, error) {
	key = strings.TrimSpace(key)
	if key == "" || windowMinutes <= 0 {
		return true, nil
	}
	cutoff := now - int64(windowMinutes)*60
	var claimed string
	err := s.db.QueryRowContext(ctx, `
INSERT INTO subpilot_notification_dedup (dedup_key, last_sent_at, updated_at)
VALUES ($1, $2, now())
ON CONFLICT (dedup_key) DO UPDATE SET
	last_sent_at = EXCLUDED.last_sent_at,
	updated_at = now()
WHERE subpilot_notification_dedup.last_sent_at <= $3
RETURNING dedup_key`, key, now, cutoff).Scan(&claimed)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func (s *AdminStore) SystemDiagnostics(ctx context.Context) (httpapi.SystemDiagnosticsDTO, error) {
	diagnostics := httpapi.SystemDiagnosticsDTO{
		Tasks:   []httpapi.BackgroundTaskStatusDTO{},
		Storage: []httpapi.StorageUsageDTO{},
	}
	if err := s.db.QueryRowContext(ctx, `
SELECT
	COALESCE((SELECT MAX(balance_updated_time) FROM subpilot_channel_balance_accounts), 0),
	COALESCE((SELECT MAX(cost_sync_last_time) FROM subpilot_channel_balance_accounts), 0),
	COALESCE((SELECT EXTRACT(EPOCH FROM MAX(started_at))::bigint FROM subpilot_probe_runs), 0)`).
		Scan(&diagnostics.LastBalanceSyncAt, &diagnostics.LastCostSyncAt, &diagnostics.LastProbeAt); err != nil {
		return httpapi.SystemDiagnosticsDTO{}, err
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT key, value
FROM subpilot_runtime_settings
WHERE key LIKE 'background_task_%'
ORDER BY updated_at DESC`)
	if err != nil {
		return httpapi.SystemDiagnosticsDTO{}, err
	}
	values := map[string]string{}
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			_ = rows.Close()
			return httpapi.SystemDiagnosticsDTO{}, err
		}
		values[key] = value
	}
	if err := rows.Close(); err != nil {
		return httpapi.SystemDiagnosticsDTO{}, err
	}
	latestFailureAt := int64(0)
	for _, item := range []struct{ key, label string }{
		{"balance_sync", "余额同步"},
		{"cost_sync", "倍率同步"},
		{"probe", "自动探测"},
	} {
		status := httpapi.BackgroundTaskStatusDTO{
			Task:      item.key,
			Label:     item.label,
			LastRunAt: int64Setting(values["background_task_"+item.key+"_last_run_time"]),
			Success:   boolSetting(values["background_task_"+item.key+"_last_success"]),
			Message:   strings.TrimSpace(values["background_task_"+item.key+"_last_message"]),
		}
		diagnostics.Tasks = append(diagnostics.Tasks, status)
		if !status.Success && status.LastRunAt > latestFailureAt && status.Message != "" {
			latestFailureAt = status.LastRunAt
			diagnostics.LatestFailure = status.Label + "：" + status.Message
		}
	}
	sizeRows, err := s.db.QueryContext(ctx, `
WITH table_stats AS (
	SELECT relname, COALESCE(n_live_tup, 0)::bigint AS estimated_rows
	FROM pg_stat_user_tables
	WHERE schemaname = current_schema()
)
SELECT 'events', '真实请求事件', pg_total_relation_size('subpilot_events')::bigint,
	COALESCE((SELECT estimated_rows FROM table_stats WHERE relname = 'subpilot_events'), 0)
UNION ALL
SELECT 'probes', '自动探测记录', pg_total_relation_size('subpilot_probe_runs')::bigint,
	COALESCE((SELECT estimated_rows FROM table_stats WHERE relname = 'subpilot_probe_runs'), 0)
UNION ALL
SELECT 'costs', '成本同步记录',
	pg_total_relation_size('subpilot_cost_sync_snapshots')::bigint + pg_total_relation_size('subpilot_cost_sync_history')::bigint,
	COALESCE((SELECT estimated_rows FROM table_stats WHERE relname = 'subpilot_cost_sync_snapshots'), 0) +
	COALESCE((SELECT estimated_rows FROM table_stats WHERE relname = 'subpilot_cost_sync_history'), 0)
UNION ALL
SELECT 'balances', '余额与配置',
	pg_total_relation_size('subpilot_channel_balance_accounts')::bigint + pg_total_relation_size('subpilot_runtime_settings')::bigint,
	COALESCE((SELECT estimated_rows FROM table_stats WHERE relname = 'subpilot_channel_balance_accounts'), 0) +
	COALESCE((SELECT estimated_rows FROM table_stats WHERE relname = 'subpilot_runtime_settings'), 0)`)
	if err != nil {
		return httpapi.SystemDiagnosticsDTO{}, err
	}
	defer func() { _ = sizeRows.Close() }()
	for sizeRows.Next() {
		var item httpapi.StorageUsageDTO
		if err := sizeRows.Scan(&item.Category, &item.Label, &item.Bytes, &item.Rows); err != nil {
			return httpapi.SystemDiagnosticsDTO{}, err
		}
		diagnostics.Storage = append(diagnostics.Storage, item)
	}
	return diagnostics, sizeRows.Err()
}

func parseRuntimeBool(raw string) (bool, error) {
	return strconv.ParseBool(strings.TrimSpace(raw))
}

func parseRuntimePositiveInt(raw string, fallback int) (int, error) {
	value, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return 0, err
	}
	if value <= 0 {
		return fallback, nil
	}
	return value, nil
}

func parseRuntimeNonNegativeInt(raw string, fallback int) (int, error) {
	value, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return 0, err
	}
	if value < 0 {
		return fallback, nil
	}
	return value, nil
}

// dashboardRecentFailuresQuery 是看板顶部的「24h 失败数」。它和调度健康口径共用
// 同一份「与账号无关的错误类型」清单：调用方主动取消（client_canceled）不是上游
// 失败，混进来只会让这个数字永远说不清「到底谁的问题」。
var dashboardRecentFailuresQuery = withSQLTokens(`
SELECT COUNT(*)::int
FROM subpilot_events
WHERE event_type = 'failure'
	AND COALESCE(error_type, '') NOT IN ({{non_account_error_types}})
	AND created_at >= $1::timestamptz`)

func (s *AdminStore) DashboardSummary(ctx context.Context) (httpapi.DashboardSummaryDTO, error) {
	const query = `
SELECT
	COUNT(*)::int AS total_channels,
	COUNT(*) FILTER (WHERE enabled = true)::int AS healthy_channels,
	COUNT(*) FILTER (WHERE enabled = false)::int AS disabled_channels
FROM subpilot_channel_configs`
	var summary httpapi.DashboardSummaryDTO
	if err := s.db.QueryRowContext(ctx, query).Scan(&summary.TotalChannels, &summary.HealthyChannels, &summary.DisabledChannels); err != nil {
		return httpapi.DashboardSummaryDTO{}, err
	}
	if err := s.db.QueryRowContext(ctx, dashboardRecentFailuresQuery, time.Now().Add(-24*time.Hour)).Scan(&summary.RecentFailures); err != nil {
		return httpapi.DashboardSummaryDTO{}, err
	}
	return summary, nil
}

func (s *AdminStore) DashboardData(ctx context.Context) (httpapi.DashboardDataDTO, error) {
	runtimeConfig, err := s.GetRuntimeConfig(ctx)
	if err != nil {
		return httpapi.DashboardDataDTO{}, fmt.Errorf("load runtime config: %w", err)
	}
	groups, groupByID, err := s.dashboardGroups(ctx)
	if err != nil {
		return httpapi.DashboardDataDTO{}, fmt.Errorf("load dashboard groups: %w", err)
	}
	channels, providers, costByHistory, err := s.dashboardChannels(ctx, groupByID, core.OAuthPreferenceMode(runtimeConfig.DispatchOAuthPreference))
	if err != nil {
		return httpapi.DashboardDataDTO{}, fmt.Errorf("load dashboard channels: %w", err)
	}
	groups = applyGroupCostMetrics(groups, channels, costByHistory)
	return httpapi.DashboardDataDTO{
		Groups:    groups,
		Providers: providers,
		Channels:  channels,
		Runtime:   runtimeConfig,
		UpdatedAt: time.Now().UTC().Format(time.RFC3339),
	}, nil
}

const dashboardGroupTimelineAccountsQuery = `
WITH params AS (
	SELECT
		$1::text AS group_id_text,
		NULLIF($1::text, '')::bigint AS group_id_bigint
)
SELECT
	a.id::text,
	COALESCE(a.platform, ''),
	COALESCE(cfg.probe_model, ''),
	COALESCE(NULLIF(group_cfg.max_acceptable_ttft_ms, 0), 2500)
FROM account_groups ag
JOIN accounts a ON a.id = ag.account_id
JOIN groups g ON g.id = ag.group_id
CROSS JOIN params
LEFT JOIN subpilot_channel_configs cfg ON cfg.account_id = a.id::text
LEFT JOIN subpilot_group_configs group_cfg ON group_cfg.group_id = params.group_id_text
WHERE ag.group_id = params.group_id_bigint
	AND a.deleted_at IS NULL
	AND g.deleted_at IS NULL
ORDER BY a.name, a.id`

var dashboardGroupTimelineBatchQuery = withSQLTokens(`
WITH params AS MATERIALIZED (
	SELECT
		$1::text AS group_id_text,
		NULLIF($1::text, '')::bigint AS group_id_bigint,
		set_config('max_parallel_workers_per_gather', '0', true) AS disabled_parallel
),
account_params AS MATERIALIZED (
	SELECT
		a.id AS account_id_bigint,
		a.id::text AS account_id_text,
		COALESCE(NULLIF(group_cfg.max_acceptable_ttft_ms, 0), 2500) AS degraded_threshold_ms
	FROM account_groups ag
	JOIN accounts a ON a.id = ag.account_id
	JOIN groups g ON g.id = ag.group_id
	CROSS JOIN params
	LEFT JOIN subpilot_group_configs group_cfg ON group_cfg.group_id = params.group_id_text
	WHERE ag.group_id = params.group_id_bigint
		AND a.deleted_at IS NULL
		AND g.deleted_at IS NULL
)
SELECT
	account_params.account_id_text,
	event.source,
	event.status,
	event.ttft_ms,
	event.ping_ms,
	event.checked_at,
	event.model,
	event.message
FROM account_params
LEFT JOIN LATERAL (
	(
		SELECT
			'usage'::text AS source,
			CASE
				WHEN NULLIF(usage_logs.first_token_ms, 0) >= account_params.degraded_threshold_ms THEN 'degraded'
				ELSE 'healthy'
			END AS status,
			NULLIF(usage_logs.first_token_ms, 0)::int AS ttft_ms,
			NULLIF(usage_logs.duration_ms, 0)::int AS ping_ms,
			usage_logs.created_at AS checked_at,
			NULL::text AS model,
			NULL::text AS message
		FROM usage_logs
		WHERE usage_logs.account_id = account_params.account_id_bigint
			AND usage_logs.created_at >= now() - interval '24 hours'
		ORDER BY usage_logs.created_at DESC
		LIMIT 60
	)
	UNION ALL
	(
		SELECT DISTINCT ON (subpilot_probe_runs.started_at)
			'probe'::text AS source,
			CASE
				WHEN lower(subpilot_probe_runs.status) IN ('success', 'ok', 'healthy')
					AND lower(COALESCE(NULLIF(subpilot_probe_runs.payload->>'model', ''), subpilot_probe_runs.probe_type)) LIKE '%image%' THEN 'healthy'
				WHEN lower(subpilot_probe_runs.status) IN ('success', 'ok', 'healthy')
					AND COALESCE(NULLIF(subpilot_probe_runs.first_token_ms, 0), NULLIF(subpilot_probe_runs.latency_ms, 0), 0) >= account_params.degraded_threshold_ms THEN 'degraded'
				WHEN lower(subpilot_probe_runs.status) IN ('success', 'ok', 'healthy') THEN 'healthy'
				WHEN lower(subpilot_probe_runs.status) IN ('degraded', 'rate_limited', 'overloaded') THEN 'degraded'
				WHEN lower(subpilot_probe_runs.status) = 'cooldown' THEN 'cooldown'
				ELSE 'failed'
			END AS status,
			COALESCE(NULLIF(subpilot_probe_runs.first_token_ms, 0), NULLIF(subpilot_probe_runs.latency_ms, 0))::int AS ttft_ms,
			NULLIF(subpilot_probe_runs.latency_ms, 0)::int AS ping_ms,
			subpilot_probe_runs.started_at AS checked_at,
			COALESCE(NULLIF(subpilot_probe_runs.payload->>'model', ''), subpilot_probe_runs.probe_type) AS model,
			subpilot_probe_runs.error_type AS message
		FROM subpilot_probe_runs
		WHERE subpilot_probe_runs.account_id = account_params.account_id_text
			AND subpilot_probe_runs.started_at >= now() - interval '24 hours'
		ORDER BY subpilot_probe_runs.started_at DESC, subpilot_probe_runs.id DESC
		LIMIT 60
	)
	UNION ALL
	(
		SELECT
			'subpilot'::text AS source,
			'failed'::text AS status,
			NULLIF(subpilot_events.first_token_ms, 0)::int AS ttft_ms,
			NULLIF(subpilot_events.duration_ms, 0)::int AS ping_ms,
			subpilot_events.created_at AS checked_at,
			NULL::text AS model,
			subpilot_events.error_type AS message
		FROM subpilot_events
		WHERE subpilot_events.account_id = account_params.account_id_text
			AND subpilot_events.event_type = 'failure'
			AND subpilot_events.error_type NOT IN ({{non_account_error_types}})
			AND NOT (COALESCE(subpilot_events.status_code, 0) IN (400, 404, 413, 422) AND COALESCE(subpilot_events.error_type, '') IN ('', 'unknown_error'))
			AND NOT EXISTS (
				SELECT 1 FROM ops_error_logs report
				WHERE report.request_id = subpilot_events.request_id
					AND report.account_id = account_params.account_id_bigint
					AND report.created_at >= now() - interval '24 hours'
					AND COALESCE(report.is_business_limited, false)
			)
			AND subpilot_events.created_at >= now() - interval '24 hours'
		ORDER BY subpilot_events.created_at DESC
		LIMIT 60
	)
	UNION ALL
	(
		SELECT
			'ops'::text AS source,
			'failed'::text AS status,
			NULLIF(ops_error_logs.time_to_first_token_ms, 0)::int AS ttft_ms,
			COALESCE(NULLIF(ops_error_logs.upstream_latency_ms, 0), NULLIF(ops_error_logs.duration_ms, 0))::int AS ping_ms,
			ops_error_logs.created_at AS checked_at,
			NULL::text AS model,
			ops_error_logs.error_type AS message
		FROM ops_error_logs
		WHERE ops_error_logs.account_id = account_params.account_id_bigint
			AND NOT COALESCE(ops_error_logs.is_business_limited, false)
			AND ops_error_logs.error_type NOT ILIKE '%model%'
			AND lower(concat_ws(' ', ops_error_logs.error_message, ops_error_logs.upstream_error_message, ops_error_logs.provider_error_code)) NOT LIKE '%model%not supported%'
			AND NOT (lower(concat_ws(' ', ops_error_logs.error_message, ops_error_logs.upstream_error_message, ops_error_logs.provider_error_code)) LIKE '%no auth available%'
				AND lower(concat_ws(' ', ops_error_logs.error_message, ops_error_logs.upstream_error_message, ops_error_logs.provider_error_code)) LIKE '%model=%')
			AND COALESCE(ops_error_logs.status_code, 0) NOT IN (400, 404, 413, 422)
			AND ops_error_logs.error_type NOT ILIKE '%invalid%'
			AND ops_error_logs.error_type NOT ILIKE '%bad_request%'
			AND ops_error_logs.error_type NOT ILIKE '%context%'
			AND lower(concat_ws(' ', ops_error_logs.error_message, ops_error_logs.upstream_error_message, ops_error_logs.provider_error_code)) !~ '(context window|context_length|maximum context|input too long|too many tokens)'
			AND ops_error_logs.error_type NOT ILIKE '%unsupported%'
			AND ops_error_logs.created_at >= now() - interval '24 hours'
		ORDER BY ops_error_logs.created_at DESC
		LIMIT 60
	)
) event ON TRUE
ORDER BY account_params.account_id_bigint, event.checked_at DESC`)

type dashboardTimelineAccount struct {
	accountID           string
	platform            string
	probeModel          string
	degradedThresholdMS int
	cacheVersion        uint64
}

type dashboardTimelineAccumulator struct {
	recent, usageRecent, probeRecent         []httpapi.DashboardTimelinePointDTO
	probeLogs                                []httpapi.DashboardProbeLogDTO
	latestTTFT, latestPing                   *int
	latestUsageTTFT, latestUsagePing         *int
	latestProbeCaptured, latestUsageCaptured bool
}

func (a *dashboardTimelineAccumulator) add(source, status string, firstTokenMS, latencyMS sql.NullInt64, checkedAt time.Time, model, message sql.NullString, probeModel string) {
	ttft := nullableInt(firstTokenMS)
	ping := nullableInt(latencyMS)
	imageProbe := source == "probe" && strings.Contains(strings.ToLower(defaultString(model.String, probeModel)), "image")
	if imageProbe {
		ttft = nil
	} else if source == "probe" && ttft == nil && ping != nil {
		ttft = ping
	}
	point := httpapi.DashboardTimelinePointDTO{
		Status:    status,
		TTFTMS:    ttft,
		PingMS:    ping,
		CheckedAt: checkedAt.UTC().Format(time.RFC3339),
	}
	if len(a.recent) < 60 {
		a.recent = append(a.recent, point)
	}
	if source == "probe" {
		if len(a.probeRecent) < 60 {
			a.probeRecent = append(a.probeRecent, point)
		}
		if len(a.probeLogs) < 3 {
			logMessage := "probe ok"
			if message.Valid && message.String != "" {
				logMessage = message.String
			}
			logLatency := ttft
			if logLatency == nil {
				logLatency = ping
			}
			a.probeLogs = append(a.probeLogs, httpapi.DashboardProbeLogDTO{
				Time:      point.CheckedAt,
				Status:    point.Status,
				Model:     defaultString(model.String, probeModel),
				LatencyMS: logLatency,
				Message:   logMessage,
			})
		}
		if !a.latestProbeCaptured {
			if status == "healthy" || status == "degraded" {
				a.latestTTFT = ttft
				a.latestPing = ping
			}
			a.latestProbeCaptured = true
		}
		return
	}
	if len(a.usageRecent) < 60 {
		a.usageRecent = append(a.usageRecent, point)
	}
	if !a.latestUsageCaptured {
		if status == "healthy" || status == "degraded" {
			a.latestUsageTTFT = ttft
			a.latestUsagePing = ping
		}
		a.latestUsageCaptured = true
	}
}

func reverseDashboardTimeline(points []httpapi.DashboardTimelinePointDTO) []httpapi.DashboardTimelinePointDTO {
	reversed := make([]httpapi.DashboardTimelinePointDTO, 0, len(points))
	for index := len(points) - 1; index >= 0; index-- {
		reversed = append(reversed, points[index])
	}
	return reversed
}

func (a *dashboardTimelineAccumulator) cacheEntry() dashboardTimelineCacheEntry {
	if !a.latestProbeCaptured {
		a.latestTTFT = a.latestUsageTTFT
		a.latestPing = a.latestUsagePing
	}
	return dashboardTimelineCacheEntry{
		timeline:      reverseDashboardTimeline(a.recent),
		usageTimeline: reverseDashboardTimeline(a.usageRecent),
		probeTimeline: reverseDashboardTimeline(a.probeRecent),
		probeLogs:     a.probeLogs,
		latestTTFT:    a.latestTTFT,
		latestPing:    a.latestPing,
		expiresAt:     time.Now().Add(dashboardTimelineCacheTTL),
	}
}

func dashboardTimelineCacheKey(account dashboardTimelineAccount, groupID string) string {
	return account.accountID + "\x00" + groupID + "\x00" + account.probeModel + "\x00" + strconv.Itoa(account.degradedThresholdMS)
}

// InvalidateAccountTimelines drops every group and threshold variant after a
// manual probe commits. Older reads still in flight must not refill the cache.
func (s *AdminStore) InvalidateAccountTimelines(accountID string) {
	s.timelineMu.Lock()
	defer s.timelineMu.Unlock()
	if s.timelineVersion == nil {
		s.timelineVersion = make(map[string]uint64)
	}
	s.timelineVersion[accountID]++
	prefix := accountID + "\x00"
	for key := range s.timelineCache {
		if strings.HasPrefix(key, prefix) {
			delete(s.timelineCache, key)
		}
	}
}

func applyDashboardTimelineEntry(detail *httpapi.DashboardChannelTimelineDTO, entry dashboardTimelineCacheEntry) {
	detail.Loaded = true
	detail.TTFTMS = entry.latestTTFT
	detail.PingMS = entry.latestPing
	detail.ProbeLogs = entry.probeLogs
	detail.Timeline = entry.timeline
	detail.UsageTimeline = entry.usageTimeline
	detail.ProbeTimeline = entry.probeTimeline
}

func (s *AdminStore) DashboardGroupTimelines(ctx context.Context, groupID string) (httpapi.DashboardGroupTimelinesDTO, error) {
	groupID = strings.TrimSpace(groupID)
	result := httpapi.DashboardGroupTimelinesDTO{
		GroupID:   groupID,
		Channels:  []httpapi.DashboardChannelTimelineDTO{},
		UpdatedAt: time.Now().UTC().Format(time.RFC3339),
	}
	if groupID == "" {
		return result, errors.New("group ID is required")
	}

	groupCtx, cancel := context.WithTimeout(ctx, dashboardGroupTimelineTimeout)
	defer cancel()
	rows, err := s.db.QueryContext(groupCtx, dashboardGroupTimelineAccountsQuery, groupID)
	if err != nil {
		return result, err
	}
	accounts := []dashboardTimelineAccount{}
	for rows.Next() {
		var account dashboardTimelineAccount
		if err := rows.Scan(&account.accountID, &account.platform, &account.probeModel, &account.degradedThresholdMS); err != nil {
			_ = rows.Close()
			return result, err
		}
		account.probeModel = defaultString(account.probeModel, defaultProbeModel(account.platform))
		account.degradedThresholdMS = defaultPositive(account.degradedThresholdMS, defaultMaxAcceptableTTFTMS)
		accounts = append(accounts, account)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return result, err
	}
	if err := rows.Close(); err != nil {
		return result, err
	}

	result.Channels = make([]httpapi.DashboardChannelTimelineDTO, len(accounts))
	allCached := len(accounts) > 0
	now := time.Now()
	s.timelineMu.Lock()
	for index, account := range accounts {
		accounts[index].cacheVersion = s.timelineVersion[account.accountID]
		result.Channels[index] = httpapi.DashboardChannelTimelineDTO{
			AccountID:     account.accountID,
			ProbeLogs:     []httpapi.DashboardProbeLogDTO{},
			Timeline:      []httpapi.DashboardTimelinePointDTO{},
			UsageTimeline: []httpapi.DashboardTimelinePointDTO{},
			ProbeTimeline: []httpapi.DashboardTimelinePointDTO{},
		}
		cached, ok := s.timelineCache[dashboardTimelineCacheKey(account, groupID)]
		if !ok || !now.Before(cached.expiresAt) {
			allCached = false
			continue
		}
		applyDashboardTimelineEntry(&result.Channels[index], cached)
	}
	s.timelineMu.Unlock()
	if len(accounts) == 0 || allCached {
		result.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
		return result, nil
	}

	timelineRows, err := s.db.QueryContext(groupCtx, dashboardGroupTimelineBatchQuery, groupID)
	if err != nil {
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		return result, nil
	}
	accumulators := make(map[string]*dashboardTimelineAccumulator, len(accounts))
	accountByID := make(map[string]dashboardTimelineAccount, len(accounts))
	indexByAccountID := make(map[string]int, len(accounts))
	for index, account := range accounts {
		accumulators[account.accountID] = &dashboardTimelineAccumulator{}
		accountByID[account.accountID] = account
		indexByAccountID[account.accountID] = index
	}
	for timelineRows.Next() {
		var accountID string
		var source, status, model, message sql.NullString
		var firstTokenMS, latencyMS sql.NullInt64
		var checkedAt sql.NullTime
		if err := timelineRows.Scan(&accountID, &source, &status, &firstTokenMS, &latencyMS, &checkedAt, &model, &message); err != nil {
			_ = timelineRows.Close()
			return result, err
		}
		account, ok := accountByID[accountID]
		if !ok || !source.Valid || !checkedAt.Valid {
			continue
		}
		accumulators[accountID].add(source.String, status.String, firstTokenMS, latencyMS, checkedAt.Time, model, message, account.probeModel)
	}
	if err := timelineRows.Err(); err != nil {
		_ = timelineRows.Close()
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		return result, nil
	}
	if err := timelineRows.Close(); err != nil {
		return result, err
	}

	s.timelineMu.Lock()
	if s.timelineCache == nil {
		s.timelineCache = make(map[string]dashboardTimelineCacheEntry)
	}
	for _, account := range accounts {
		entry := accumulators[account.accountID].cacheEntry()
		if account.cacheVersion == s.timelineVersion[account.accountID] {
			s.timelineCache[dashboardTimelineCacheKey(account, groupID)] = entry
		}
		index := indexByAccountID[account.accountID]
		applyDashboardTimelineEntry(&result.Channels[index], entry)
	}
	s.timelineMu.Unlock()
	if ctx.Err() != nil {
		return result, ctx.Err()
	}
	result.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	return result, nil
}

func (s *AdminStore) dashboardGroups(ctx context.Context) ([]httpapi.DashboardGroupDTO, map[string]httpapi.DashboardGroupDTO, error) {
	const query = `
SELECT
	g.id::text,
	g.name,
	COALESCE(g.platform, ''),
	COALESCE(g.rate_multiplier, 1),
	COALESCE(g.auto_assign_accounts_by_rate, false),
	g.auto_assign_max_rate,
	COALESCE(cfg.enabled, true),
	COALESCE(cfg.forced_account_id, ''),
		COALESCE(cfg.forced_fallback, 'smart'),
		COALESCE(cfg.preferred_account_id, ''),
		COALESCE(NULLIF(cfg.probe_interval_seconds, 0), 900),
		COALESCE(NULLIF(cfg.max_acceptable_ttft_ms, 0), 2500),
		COALESCE(NULLIF(cfg.sticky_ttl_ms, 0), 86400000),
		COALESCE(cfg.policy->>'dispatch_strategy', 'stable_first'),
		COALESCE((cfg.policy->>'include_non_stream_usage')::boolean, true)
FROM groups g
LEFT JOIN subpilot_group_configs cfg ON cfg.group_id = g.id::text
WHERE g.deleted_at IS NULL
ORDER BY g.name`
	rows, err := s.db.QueryContext(ctx, query)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = rows.Close() }()

	groups := []httpapi.DashboardGroupDTO{}
	groupByID := map[string]httpapi.DashboardGroupDTO{}
	for rows.Next() {
		var id, name, platform, forcedAccountID, forcedFallback, preferredAccountID, dispatchStrategy string
		var enabled, includeNonStreamUsage bool
		var autoAssign bool
		var rateMultiplier float64
		var autoAssignMaxRate sql.NullFloat64
		var probeInterval, maxAcceptableTTFTMS int
		var stickyTTLMS int64
		if err := rows.Scan(&id, &name, &platform, &rateMultiplier, &autoAssign, &autoAssignMaxRate, &enabled, &forcedAccountID, &forcedFallback, &preferredAccountID, &probeInterval, &maxAcceptableTTFTMS, &stickyTTLMS, &dispatchStrategy, &includeNonStreamUsage); err != nil {
			return nil, nil, err
		}
		mode := "smart"
		if forcedAccountID != "" && enabled {
			mode = "forced"
		}
		if forcedFallback == "reject" || forcedFallback == "strict" {
			mode = "forced"
		}
		group := httpapi.DashboardGroupDTO{
			ID:                       id,
			Name:                     defaultString(name, id),
			Platform:                 platform,
			RateMultiplier:           rateMultiplier,
			AutoAssignAccountsByRate: autoAssign,
			Mode:                     mode,
			ForcedChannelID:          forcedAccountID,
			PreferredChannelID:       preferredAccountID,
			ProbeIntervalSec:         probeInterval,
			MaxAcceptableTTFTMS:      maxAcceptableTTFTMS,
			StickyTTLMS:              stickyTTLMS,
			DispatchStrategy:         normalizeDispatchStrategy(dispatchStrategy),
			IncludeNonStreamUsage:    includeNonStreamUsage,
		}
		if autoAssignMaxRate.Valid {
			group.AutoAssignMaxRate = &autoAssignMaxRate.Float64
		}
		groups = append(groups, group)
		groupByID[id] = group
	}
	return groups, groupByID, rows.Err()
}

type dashboardChannelRow struct {
	accountID           string
	name                string
	platform            string
	status              string
	schedulable         bool
	priority            int
	groupPriority       int
	hasGroupPriority    bool
	concurrency         int
	rateMultiplier      float64
	groupID             string
	groupName           string
	channelEnabled      bool
	manualPriority      int
	maxConcurrency      int
	costCNYPerUSD       sql.NullFloat64
	probeInterval       int
	probeModel          sql.NullString
	probePrompt         string
	probeAsClaudeCode   bool
	credentials         string
	accountType         string
	dynamicGroupEnabled bool
	clientType          string
	// suspendedUntilMS：配额耗尽挂起截止时间（Unix 毫秒，NULL = 未挂起）。
	suspendedUntilMS *int64
}

type dashboardEventMetric struct {
	requestsToday          int
	successesToday         int
	failuresToday          int
	officialUSDToday       float64
	requests24h            int
	successes24h           int
	degradedSuccesses24h   int
	severeSlowSuccesses24h int
	failures24h            int
	metrics5m              core.WindowMetrics
	metrics30m             core.WindowMetrics
	metrics1h              core.WindowMetrics
	officialUSD24h         float64
	p50TTFTMS              sql.NullInt64
	p90TTFTMS              sql.NullInt64
	errorTrend             map[string]int
}

// dashboardCacheMetric is kept separate from the health aggregate. Cache
// usage is informational and must never make a dashboard request fail when a
// deployment is running against an older usage_logs schema or a busy database.
type dashboardCacheMetric struct {
	readTokens     int64
	creationTokens int64
}

type dashboardErrorDetailKey = dashboardEventMetricKey

type dashboardEventMetricKey struct {
	groupID   string
	accountID string
}

// dashboardCost24h 是按成本价格历史加权后的 24h 成本统计。
//   - OfficialUSD：Sub2API usage_logs.total_cost 之和（官方美元用量）。
//   - WeightedSpendCNY：Σ(有效官方美元用量 × 当时生效的 cost_cny_per_official_usd)。
//   - WeightedCost：WeightedSpendCNY / OfficialUSD（元/美元，保留 4 位）。
//   - HasWeightedCost：本窗口至少匹配到一个有效成本价；否则调用方应回退当前成本价。
//
// 用历史价格匹配事件发生时间，避免价格变更后被当前价覆盖（见 dev-log）。
type dashboardCost24h struct {
	officialUSD           float64
	weightedSpendCNY      float64
	weightedCost          float64
	hasWeightedCost       bool
	officialUSDToday      float64
	weightedSpendCNYToday float64
	weightedCostToday     float64
	hasWeightedCostToday  bool
}

func shanghaiDayStart(now time.Time) time.Time {
	location, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		location = time.FixedZone("Asia/Shanghai", 8*60*60)
	}
	localNow := now.In(location)
	return time.Date(localNow.Year(), localNow.Month(), localNow.Day(), 0, 0, 0, 0, location)
}

// dashboardCostByHistory 对 24h 内每条 success 事件按 created_at 匹配当时生效的
// cost_cny_per_official_usd，返回每个 (group, account) 的历史加权成本。
//
// 匹配规则：history.effective_from <= event.created_at
//
//	AND (history.effective_to IS NULL OR event.created_at < history.effective_to)。
//
// 兜底：若该账号在事件时间点无有效历史价格记录，依次回退当前
// subpilot_channel_configs.cost_cny_per_official_usd、accounts.rate_multiplier
// （兼容迁移前直接改 DB 或尚未配置成本价的旧数据，见 migration 002 + dev-log 说明）。
//
// 仅统计 usage_logs.total_cost > 0 的真实成功请求；probe 不参与成本。
func (s *AdminStore) dashboardCostByHistory(ctx context.Context) (map[dashboardEventMetricKey]dashboardCost24h, error) {
	const query = `
WITH active_accounts AS (
	SELECT a.id::text AS account_id
	FROM accounts a
	LEFT JOIN subpilot_channel_configs cfg ON cfg.account_id = a.id::text
	WHERE a.deleted_at IS NULL
		AND COALESCE(a.schedulable, true)
		AND LOWER(COALESCE(a.status, '')) IN ('', 'active', 'enabled', 'healthy')
		AND COALESCE(cfg.enabled, true)
),
usage_events AS (
	SELECT
		ul.group_id::text AS group_id,
		ul.account_id::text AS account_id,
		ul.created_at,
		ul.total_cost::float8 AS effective_official_usd
	FROM usage_logs ul
	JOIN active_accounts active ON active.account_id = ul.account_id::text
	CROSS JOIN (SELECT set_config('max_parallel_workers_per_gather', '0', true) AS disabled_parallel) query_settings
	WHERE ul.created_at >= $1::timestamptz
		AND ul.group_id IS NOT NULL
		AND ul.account_id IS NOT NULL
		AND ul.total_cost > 0
),
priced_usage AS (
	SELECT
		u.group_id,
		u.account_id,
		u.created_at,
		u.effective_official_usd,
		COALESCE(
			(SELECT h.cost_cny_per_official_usd::float8
			 FROM subpilot_channel_cost_history h
			 WHERE h.account_id = u.account_id
			   AND h.cost_cny_per_official_usd > 0
			   AND h.effective_from <= u.created_at
			   AND (h.effective_to IS NULL OR u.created_at < h.effective_to)
			 ORDER BY h.effective_from DESC
			 LIMIT 1),
			(SELECT cfg.cost_cny_per_official_usd::float8
			 FROM subpilot_channel_configs cfg
			 WHERE cfg.account_id = u.account_id AND cfg.cost_cny_per_official_usd > 0),
			NULLIF(a.rate_multiplier, 0)
		) AS effective_cost
	FROM usage_events u
	LEFT JOIN accounts a ON a.id::text = u.account_id
)
SELECT
	p.group_id,
	p.account_id,
	COALESCE(SUM(p.effective_official_usd), 0)::float8 AS official_usd,
	COALESCE(SUM(p.effective_official_usd * p.effective_cost), 0)::float8 AS weighted_spend_cny,
	COALESCE(SUM(p.effective_official_usd) FILTER (WHERE p.created_at >= $2::timestamptz), 0)::float8 AS official_usd_today,
	COALESCE(SUM(p.effective_official_usd * p.effective_cost) FILTER (WHERE p.created_at >= $2::timestamptz), 0)::float8 AS weighted_spend_cny_today
FROM priced_usage p
GROUP BY p.group_id, p.account_id`
	now := time.Now()
	rows, err := s.db.QueryContext(ctx, query, now.Add(-24*time.Hour), shanghaiDayStart(now))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[dashboardEventMetricKey]dashboardCost24h{}
	for rows.Next() {
		var groupID, accountID string
		var cost dashboardCost24h
		if err := rows.Scan(&groupID, &accountID, &cost.officialUSD, &cost.weightedSpendCNY, &cost.officialUSDToday, &cost.weightedSpendCNYToday); err != nil {
			return nil, err
		}
		if cost.officialUSD > 0 && cost.weightedSpendCNY > 0 {
			cost.weightedCost = cost.weightedSpendCNY / cost.officialUSD
			cost.hasWeightedCost = true
		}
		if cost.officialUSDToday > 0 && cost.weightedSpendCNYToday > 0 {
			cost.weightedCostToday = cost.weightedSpendCNYToday / cost.officialUSDToday
			cost.hasWeightedCostToday = true
		}
		out[dashboardEventMetricKey{groupID: groupID, accountID: accountID}] = cost
	}
	return out, rows.Err()
}

func (s *AdminStore) dashboardCacheMetrics(ctx context.Context) (map[dashboardEventMetricKey]dashboardCacheMetric, error) {
	const query = `
SELECT
	ul.group_id::text,
	ul.account_id::text,
	COALESCE(SUM(COALESCE(ul.cache_read_tokens, 0)), 0)::bigint,
	COALESCE(SUM(COALESCE(ul.cache_creation_tokens, 0)), 0)::bigint
FROM usage_logs ul
WHERE ul.created_at >= $1::timestamptz
	AND ul.group_id IS NOT NULL
	AND ul.account_id IS NOT NULL
GROUP BY ul.group_id, ul.account_id`
	rows, err := s.db.QueryContext(ctx, query, time.Now().Add(-24*time.Hour))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	metrics := make(map[dashboardEventMetricKey]dashboardCacheMetric)
	for rows.Next() {
		var groupID, accountID string
		var metric dashboardCacheMetric
		if err := rows.Scan(&groupID, &accountID, &metric.readTokens, &metric.creationTokens); err != nil {
			return nil, err
		}
		metrics[dashboardEventMetricKey{groupID: groupID, accountID: accountID}] = metric
	}
	return metrics, rows.Err()
}

func (s *AdminStore) DashboardCacheMetrics(ctx context.Context, accountID, groupID string) (httpapi.DashboardCacheMetricsDTO, error) {
	accountID = strings.TrimSpace(accountID)
	groupID = strings.TrimSpace(groupID)
	if accountID == "" || groupID == "" {
		return httpapi.DashboardCacheMetricsDTO{}, fmt.Errorf("account_id and group_id are required")
	}
	metrics, err := s.dashboardCacheMetrics(ctx)
	if err != nil {
		return httpapi.DashboardCacheMetricsDTO{}, err
	}
	metric := metrics[dashboardEventMetricKey{groupID: groupID, accountID: accountID}]
	total := metric.readTokens + metric.creationTokens
	var hitRate *float64
	if total > 0 {
		rate := round2(float64(metric.readTokens) / float64(total) * 100)
		hitRate = &rate
	}
	return httpapi.DashboardCacheMetricsDTO{
		AccountID:         accountID,
		GroupID:           groupID,
		ReadTokens24h:     metric.readTokens,
		CreationTokens24h: metric.creationTokens,
		TotalTokens24h:    total,
		HitRate24h:        hitRate,
		UpdatedAt:         time.Now().UTC().Format(time.RFC3339),
	}, nil
}

func (s *AdminStore) dashboardChannels(ctx context.Context, groupByID map[string]httpapi.DashboardGroupDTO, oauthPreference core.OAuthPreferenceMode) ([]httpapi.DashboardChannelDTO, []string, map[dashboardEventMetricKey]dashboardCost24h, error) {
	rows, err := s.db.QueryContext(ctx, dashboardAccountsQuery)
	if err != nil {
		return nil, nil, nil, err
	}
	defer func() { _ = rows.Close() }()
	columns, err := rows.Columns()
	if err != nil {
		return nil, nil, nil, err
	}

	accountRows := []dashboardChannelRow{}
	providerSet := map[string]bool{}
	for rows.Next() {
		var row dashboardChannelRow
		row.dynamicGroupEnabled = true
		dest := []any{
			&row.accountID,
			&row.name,
			&row.platform,
			&row.status,
			&row.schedulable,
			&row.priority,
			&row.concurrency,
			&row.rateMultiplier,
			&row.groupID,
			&row.groupName,
			&row.channelEnabled,
			&row.manualPriority,
			&row.maxConcurrency,
			&row.costCNYPerUSD,
			&row.probeInterval,
			&row.probeModel,
			&row.probePrompt,
			&row.probeAsClaudeCode,
			&row.credentials,
		}
		if len(columns) >= 20 {
			dest = append(dest, &row.accountType)
		}
		if len(columns) >= 21 {
			dest = append(dest, &row.groupPriority)
			row.hasGroupPriority = true
		}
		if len(columns) >= 22 {
			dest = append(dest, &row.dynamicGroupEnabled)
		}
		if len(columns) >= 23 {
			dest = append(dest, &row.clientType)
		}
		if len(columns) >= 24 {
			dest = append(dest, &row.suspendedUntilMS)
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, nil, nil, err
		}
		accountRows = append(accountRows, row)
		if row.platform != "" {
			providerSet[row.platform] = true
		}
	}
	if err := rows.Err(); err != nil {
		return nil, nil, nil, err
	}

	metricsCtx, cancelMetrics := independentDashboardQueryContext(ctx, dashboardEventMetricsTimeout)
	metrics, metricsErr := s.dashboardEventMetrics(metricsCtx)
	cancelMetrics()
	if metricsErr != nil {
		log.Printf("dashboard aggregate metrics unavailable: %v", metricsErr)
		fallbackCtx, cancelFallback := independentDashboardQueryContext(ctx, dashboardEventMetricsFallbackTimeout)
		fallbackMetrics, fallbackErr := s.dashboardUsageMetrics(fallbackCtx)
		cancelFallback()
		if fallbackErr != nil {
			log.Printf("dashboard usage metrics fallback unavailable: %v", fallbackErr)
			metrics = map[dashboardEventMetricKey]dashboardEventMetric{}
		} else {
			metrics = fallbackMetrics
			log.Printf("dashboard usage metrics fallback applied after aggregate failure")
		}
	}
	accountMetrics := aggregateDashboardMetricsByAccount(metrics)
	errorDetailsCtx, cancelErrorDetails := independentDashboardQueryContext(ctx, dashboardOptionalQueryTimeout)
	errorDetails, errorDetailsErr := s.dashboardErrorDetails(errorDetailsCtx)
	cancelErrorDetails()
	if errorDetailsErr != nil {
		log.Printf("dashboard error details unavailable: %v", errorDetailsErr)
		errorDetails = map[dashboardErrorDetailKey][]httpapi.DashboardErrorDetailDTO{}
	}
	accountErrorDetails := aggregateDashboardErrorsByAccount(errorDetails)
	dispatchMetrics, dispatchMetricsFresh, dispatchMetricsUpdatedAt := s.dispatchEventMetricsBestEffort(ctx)
	// 按成本价格历史加权的 24h 成本（按事件发生时间匹配当时价格）。
	costCtx, cancelCost := independentDashboardQueryContext(ctx, dashboardOptionalQueryTimeout)
	costByHistory, costErr := s.dashboardCostByHistory(costCtx)
	cancelCost()
	if costErr != nil {
		log.Printf("dashboard cost history unavailable: %v", costErr)
		costByHistory = map[dashboardEventMetricKey]dashboardCost24h{}
	}

	channels := make([]httpapi.DashboardChannelDTO, 0, len(accountRows))
	for _, row := range accountRows {
		group := groupByID[row.groupID]
		if group.ID == "" {
			group = httpapi.DashboardGroupDTO{
				ID:               row.groupID,
				Name:             defaultString(row.groupName, row.groupID),
				Mode:             "smart",
				ProbeIntervalSec: defaultPositive(row.probeInterval, 900),
			}
		}
		metric := accountMetrics[row.accountID]
		ttft := dashboardCardTTFT(nil, false, metric)
		cost := row.rateMultiplier
		if row.costCNYPerUSD.Valid && row.costCNYPerUSD.Float64 > 0 {
			cost = row.costCNYPerUSD.Float64
		}
		// 历史加权成本：按事件发生时间匹配当时生效价格。
		// 有 24h 成本数据时用历史加权；否则回退当前价（CompositeCost24h 与 CostCNYPerUSD 一致）。
		key := dashboardEventMetricKey{groupID: row.groupID, accountID: row.accountID}
		histCost := costByHistory[key]
		compositeCost := cost
		officialUSD := metric.officialUSD24h
		compositeCostToday := cost
		officialUSDToday := metric.officialUSDToday
		if histCost.officialUSD > 0 {
			officialUSD = round4(histCost.officialUSD)
			if histCost.hasWeightedCost {
				compositeCost = round4(histCost.weightedCost)
			}
		}
		if histCost.officialUSDToday > 0 {
			officialUSDToday = round4(histCost.officialUSDToday)
			if histCost.hasWeightedCostToday {
				compositeCostToday = round4(histCost.weightedCostToday)
			}
		}
		dispatchMetric := dashboardMetricAsEventMetric(metric)
		dispatchMetricFound := false
		if groupMetrics := dispatchMetrics[row.groupID]; groupMetrics != nil {
			if realMetric, ok := groupMetrics[row.accountID]; ok {
				dispatchMetricFound = true
				// Use the same recent final-outcome metric as the scheduler. The
				// dashboard aggregate still owns 24h usage/cost totals, but its
				// recent windows must not hide upstream cancellations that have no
				// SubPilot report and are only present in usage/ops logs.
				dispatchMetric.metrics5m = realMetric.metrics5m
				dispatchMetric.metrics30m = realMetric.metrics30m
				dispatchMetric.metrics1h = realMetric.metrics1h
				if realMetric.p50MS.Valid {
					dispatchMetric.p50MS = realMetric.p50MS
				}
				if realMetric.p90MS.Valid {
					dispatchMetric.p90MS = realMetric.p90MS
				}
				dispatchMetric.consecutiveFailures = realMetric.consecutiveFailures
				dispatchMetric.consecutiveSlow = realMetric.consecutiveSlow
				dispatchMetric.lastErrorType = realMetric.lastErrorType
				dispatchMetric.lastFailureAt = realMetric.lastFailureAt
				dispatchMetric.probeRecoveryReady = realMetric.probeRecoveryReady
			}
		}
		dispatchScore := dashboardDispatchScore(row, group, dispatchMetric, cost, oauthPreference)
		dispatchHealth := dashboardDispatchHealth(row, group, dispatchMetric)
		healthDataAvailable := dispatchMetricsFresh && dispatchMetricFound
		if row.channelEnabled && row.schedulable && accountStatusEnabled(row.status) && !healthDataAvailable {
			dispatchHealth = dashboardDispatchHealthUnavailable()
		}
		status := dashboardStatusFromDispatchHealth(row, dispatchHealth.Grade)
		// 配额耗尽挂起：DB 里有 suspended_until_ms 且尚未到期 → 硬禁用中，且到期自动恢复。
		// 除了独立字段，还并入 Enabled/状态文案，保证面板无需改动就能看到原因。
		quotaSuspended := row.suspendedUntilMS != nil && *row.suspendedUntilMS > time.Now().UnixMilli()
		quotaSuspendedUntilText := ""
		if row.suspendedUntilMS != nil {
			quotaSuspendedUntilText = formatOptionalTime(time.UnixMilli(*row.suspendedUntilMS))
		}
		dispatchHealthText := dispatchHealth.Text
		if quotaSuspended {
			note := "配额耗尽，挂起至 " + quotaSuspendedUntilText
			if dispatchHealthText == "" {
				dispatchHealthText = note
			} else {
				dispatchHealthText = dispatchHealthText + "；" + note
			}
		}
		statusTextValue := statusText(status)
		if quotaSuspended {
			note := "配额耗尽（挂起至 " + quotaSuspendedUntilText + "）"
			if statusTextValue == "" {
				statusTextValue = note
			} else {
				statusTextValue = statusTextValue + " · " + note
			}
		}
		compositeAvailability := availabilityFromEventMetric(dispatchMetric)
		channel := httpapi.DashboardChannelDTO{
			ID:                    row.accountID,
			Name:                  defaultString(row.name, row.accountID),
			Provider:              row.platform,
			ProviderLabel:         providerLabel(row.platform),
			Model:                 defaultModel(row.platform),
			ProbeModel:            defaultString(row.probeModel.String, defaultProbeModel(row.platform)),
			ProbePrompt:           row.probePrompt,
			ProbeAsClaudeCode:     row.probeAsClaudeCode,
			ClientType:            row.clientType,
			AvailableModels:       dashboardAvailableModels(row.credentials),
			Group:                 group,
			Enabled:               row.channelEnabled && row.schedulable && accountStatusEnabled(row.status) && !quotaSuspended,
			Schedulable:           row.schedulable,
			AccountStatus:         row.status,
			Status:                status,
			StatusText:            statusTextValue,
			DispatchHealthGrade:   dispatchHealth.Grade,
			DispatchHealthText:    dispatchHealthText,
			QuotaSuspendedUntilMs: row.suspendedUntilMS,
			DispatchHealthReasons: dispatchHealth.Reasons,
			HealthDataAvailable:   healthDataAvailable,
			HealthDataUpdatedAt:   formatOptionalTime(dispatchMetricsUpdatedAt),
			TTFTMS:                ttft,
			PingMS:                nil,
			Availability7d:        compositeAvailability,
			CostCNYPerUSD:         cost,
			ManualPriority:        row.manualPriority,
			DynamicGroupEnabled:   row.dynamicGroupEnabled,
			Forced:                group.ForcedChannelID == row.accountID,
			Preferred:             group.PreferredChannelID == row.accountID,
			RequestToday:          metric.requestsToday,
			OfficialUSDToday:      officialUSDToday,
			AvailabilityToday:     availabilityToday(metric),
			CompositeCostToday:    compositeCostToday,
			Request24h:            metric.requests24h,
			OfficialUSD24h:        officialUSD,
			CompositeCost24h:      compositeCost,
			Score:                 score(status, metric, row.manualPriority),
			ScoreParts:            scoreParts(status, metric, row.manualPriority, cost),
			DispatchScore:         dispatchScore,
			HealthWindows:         healthWindows(dispatchMetric),
			ErrorTrend:            metric.errorTrend,
			ErrorDetails:          accountErrorDetails[row.accountID],
			RequestTrend:          requestTrend(metric),
			ProbeLogs:             []httpapi.DashboardProbeLogDTO{},
			Timeline:              []httpapi.DashboardTimelinePointDTO{},
			UsageTimeline:         []httpapi.DashboardTimelinePointDTO{},
			ProbeTimeline:         []httpapi.DashboardTimelinePointDTO{},
		}
		channels = append(channels, channel)
	}

	providers := make([]string, 0, len(providerSet))
	for provider := range providerSet {
		providers = append(providers, provider)
	}
	sort.Strings(providers)
	return channels, providers, costByHistory, nil
}

func aggregateDashboardMetricsByAccount(metrics map[dashboardEventMetricKey]dashboardEventMetric) map[string]dashboardEventMetric {
	aggregated := map[string]dashboardEventMetric{}
	for key, metric := range metrics {
		current := aggregated[key.accountID]
		current.requestsToday += metric.requestsToday
		current.successesToday += metric.successesToday
		current.failuresToday += metric.failuresToday
		current.officialUSDToday += metric.officialUSDToday
		current.requests24h += metric.requests24h
		current.successes24h += metric.successes24h
		current.degradedSuccesses24h += metric.degradedSuccesses24h
		current.severeSlowSuccesses24h += metric.severeSlowSuccesses24h
		current.failures24h += metric.failures24h
		current.metrics5m = addWindowMetrics(current.metrics5m, metric.metrics5m)
		current.metrics30m = addWindowMetrics(current.metrics30m, metric.metrics30m)
		current.metrics1h = addWindowMetrics(current.metrics1h, metric.metrics1h)
		current.officialUSD24h += metric.officialUSD24h
		current.p50TTFTMS = minimumNullInt64(current.p50TTFTMS, metric.p50TTFTMS)
		current.p90TTFTMS = maximumNullInt64(current.p90TTFTMS, metric.p90TTFTMS)
		if current.errorTrend == nil {
			current.errorTrend = emptyErrorTrend()
		}
		for errorType, count := range metric.errorTrend {
			current.errorTrend[errorType] += count
		}
		aggregated[key.accountID] = current
	}
	return aggregated
}

func addWindowMetrics(left, right core.WindowMetrics) core.WindowMetrics {
	left.Requests += right.Requests
	left.Successes += right.Successes
	left.Failures += right.Failures
	left.DegradedSuccesses += right.DegradedSuccesses
	left.SevereSlowSuccesses += right.SevereSlowSuccesses
	return left
}

func minimumNullInt64(left, right sql.NullInt64) sql.NullInt64 {
	if !left.Valid {
		return right
	}
	if !right.Valid || left.Int64 <= right.Int64 {
		return left
	}
	return right
}

func maximumNullInt64(left, right sql.NullInt64) sql.NullInt64 {
	if !left.Valid {
		return right
	}
	if !right.Valid || left.Int64 >= right.Int64 {
		return left
	}
	return right
}

func aggregateDashboardErrorsByAccount(details map[dashboardErrorDetailKey][]httpapi.DashboardErrorDetailDTO) map[string][]httpapi.DashboardErrorDetailDTO {
	aggregated := map[string][]httpapi.DashboardErrorDetailDTO{}
	for key, items := range details {
		aggregated[key.accountID] = append(aggregated[key.accountID], items...)
	}
	for accountID := range aggregated {
		sort.SliceStable(aggregated[accountID], func(i, j int) bool {
			return aggregated[accountID][i].LastSeenAt > aggregated[accountID][j].LastSeenAt
		})
		if len(aggregated[accountID]) > 20 {
			aggregated[accountID] = aggregated[accountID][:20]
		}
	}
	return aggregated
}

func (s *AdminStore) dispatchEventMetrics(ctx context.Context) (map[string]map[string]eventMetric, error) {
	provider := NewSnapshotProvider(s.db, time.Now)
	// Keep dashboard health on the same final-outcome + usage/ops fallback
	// query as the scheduler. A subpilot_events-only query reports 100% when an
	// upstream cancels before SubPilot can persist its final event.
	return provider.loadRecentEventMetricsAll(ctx)
}

func (s *AdminStore) dispatchEventMetricsBestEffort(ctx context.Context) (map[string]map[string]eventMetric, bool, time.Time) {
	metricsCtx, cancel := independentDashboardQueryContext(ctx, dashboardHealthQueryTimeout)
	defer cancel()
	metrics, err := s.dispatchEventMetrics(metricsCtx)
	if err != nil {
		log.Printf("dashboard dispatch health unavailable: %v", err)
		return map[string]map[string]eventMetric{}, false, time.Time{}
	}
	return metrics, true, time.Now().UTC()
}

func dashboardDispatchHealthUnavailable() dashboardDispatchHealthDTO {
	return dashboardDispatchHealthDTO{
		Grade:   dashboardHealthUnknownGrade,
		Text:    "健康未知",
		Reasons: []string{"调度健康数据暂不可用或已过期"},
	}
}

func formatOptionalTime(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.UTC().Format(time.RFC3339)
}

const dashboardAccountsQuery = `
SELECT
	a.id::text,
	COALESCE(a.name, a.id::text),
	COALESCE(a.platform, ''),
	COALESCE(a.status, ''),
	COALESCE(a.schedulable, true),
	COALESCE(a.priority, 0),
	COALESCE(a.concurrency, 0),
	COALESCE(a.rate_multiplier, 0),
	COALESCE(ag.group_id::text, ''),
	COALESCE(g.name, ag.group_id::text, ''),
	COALESCE(cfg.enabled, true),
	COALESCE(cfg.manual_priority, 0),
	COALESCE(NULLIF(cfg.max_concurrency, 0), a.concurrency, 0),
	cfg.cost_cny_per_official_usd,
	COALESCE(NULLIF(cfg.probe_interval_seconds, 0), 900),
	cfg.probe_model,
	COALESCE(cfg.probe_prompt, ''),
	COALESCE(cfg.probe_as_claude_code, false),
	COALESCE(a.credentials::text, ''),
	COALESCE(a.type, ''),
	COALESCE(ag.priority, 0),
	COALESCE(cfg.dynamic_group_enabled, true),
	COALESCE(cfg.client_type, ''),
       cfg.suspended_until_ms
FROM accounts a
LEFT JOIN account_groups ag ON ag.account_id = a.id
LEFT JOIN groups g ON g.id = ag.group_id
LEFT JOIN subpilot_channel_configs cfg ON cfg.account_id = a.id::text
WHERE ag.group_id IS NOT NULL
	AND a.deleted_at IS NULL
	AND g.deleted_at IS NULL
ORDER BY g.name, a.name`

func (s *AdminStore) dashboardEventMetrics(ctx context.Context) (map[dashboardEventMetricKey]dashboardEventMetric, error) {
	query := withSQLTokens(`
WITH active_accounts AS NOT MATERIALIZED (
	SELECT a.id::text AS account_id
	FROM accounts a
	LEFT JOIN subpilot_channel_configs cfg ON cfg.account_id = a.id::text
	WHERE a.deleted_at IS NULL
		AND COALESCE(a.schedulable, true)
		AND LOWER(COALESCE(a.status, '')) IN ('', 'active', 'enabled', 'healthy')
		AND COALESCE(cfg.enabled, true)
),
usage_metrics AS (
	SELECT
		ul.group_id::text AS group_id,
		ul.account_id::text AS account_id,
		COUNT(*)::int AS successes_24h,
		COUNT(*) FILTER (WHERE ul.created_at >= $2::timestamptz)::int AS successes_today,
		COUNT(*) FILTER (
			WHERE NULLIF(ul.first_token_ms, 0) >= 6000
		)::int AS degraded_successes_24h,
		COUNT(*) FILTER (
			WHERE NULLIF(ul.first_token_ms, 0) >= {{client_timeout_ms}}
		)::int AS severe_slow_successes_24h,
		COUNT(*) FILTER (WHERE ul.created_at >= $1::timestamptz + interval '23 hours 55 minutes')::int AS successes_5m,
		COUNT(*) FILTER (
			WHERE ul.created_at >= $1::timestamptz + interval '23 hours 55 minutes'
				AND NULLIF(ul.first_token_ms, 0) >= 6000
		)::int AS degraded_successes_5m,
		COUNT(*) FILTER (
			WHERE ul.created_at >= $1::timestamptz + interval '23 hours 55 minutes'
				AND NULLIF(ul.first_token_ms, 0) >= {{client_timeout_ms}}
		)::int AS severe_slow_successes_5m,
		COUNT(*) FILTER (WHERE ul.created_at >= $1::timestamptz + interval '23 hours 30 minutes')::int AS successes_30m,
		COUNT(*) FILTER (
			WHERE ul.created_at >= $1::timestamptz + interval '23 hours 30 minutes'
				AND NULLIF(ul.first_token_ms, 0) >= 6000
		)::int AS degraded_successes_30m,
		COUNT(*) FILTER (
			WHERE ul.created_at >= $1::timestamptz + interval '23 hours 30 minutes'
				AND NULLIF(ul.first_token_ms, 0) >= {{client_timeout_ms}}
		)::int AS severe_slow_successes_30m,
		COALESCE(SUM(ul.total_cost), 0)::float8 AS official_usd_24h,
		COALESCE(SUM(ul.total_cost) FILTER (WHERE ul.created_at >= $2::timestamptz), 0)::float8 AS official_usd_today,
		percentile_cont(0.5) WITHIN GROUP (ORDER BY NULLIF(ul.first_token_ms, 0))::int AS p50_ttft_ms,
		percentile_cont(0.9) WITHIN GROUP (ORDER BY NULLIF(ul.first_token_ms, 0))::int AS p90_ttft_ms
	FROM usage_logs ul
	JOIN active_accounts active ON active.account_id = ul.account_id::text
	LEFT JOIN subpilot_group_configs cfg ON cfg.group_id = ul.group_id::text
	WHERE ul.created_at >= $1::timestamptz
		AND ul.group_id IS NOT NULL
		AND ul.account_id IS NOT NULL
		AND (COALESCE((cfg.policy->>'include_non_stream_usage')::boolean, true) OR COALESCE(NULLIF(ul.request_type, 0), CASE WHEN ul.stream THEN 2 ELSE 1 END) <> 1)
	GROUP BY ul.group_id, ul.account_id
),
failure_raw AS (
	SELECT
		e.group_id,
		e.account_id,
		COALESCE(NULLIF(e.request_id, ''), 'subpilot:' || e.id::text) AS event_key,
		e.error_type,
		e.created_at,
		1 AS source_priority
	FROM subpilot_events e
	JOIN active_accounts active ON active.account_id = e.account_id
	WHERE e.created_at >= $1::timestamptz
		AND e.account_id IS NOT NULL
		AND e.event_type = 'failure'
		AND e.error_type NOT IN ({{non_account_error_types}})
		AND NOT (COALESCE(e.status_code, 0) IN (400, 404, 413, 422) AND COALESCE(e.error_type, '') IN ('', 'unknown_error'))
		AND NOT EXISTS (
			SELECT 1 FROM ops_error_logs report
			WHERE report.request_id = e.request_id
				AND report.account_id::text = e.account_id
				AND COALESCE(report.is_business_limited, false)
		)
	UNION ALL
	SELECT
		o.group_id::text AS group_id,
		o.account_id::text AS account_id,
		COALESCE(NULLIF(o.request_id, ''), 'ops:' || o.id::text) AS event_key,
		CASE
			WHEN o.error_type ILIKE '%model%'
				OR lower(concat_ws(' ', o.error_message, o.upstream_error_message, o.provider_error_code)) LIKE '%model%not supported%'
				OR (lower(concat_ws(' ', o.error_message, o.upstream_error_message, o.provider_error_code)) LIKE '%no auth available%'
					AND lower(concat_ws(' ', o.error_message, o.upstream_error_message, o.provider_error_code)) LIKE '%model=%') THEN 'model_error'
			WHEN o.status_code = 429 OR o.error_type ILIKE '%rate%' THEN 'rate_limited'
			WHEN o.error_type ILIKE '%quota%' OR o.error_type ILIKE '%billing%' THEN 'quota_exhausted'
			WHEN o.status_code IN (401, 403) OR o.error_type ILIKE '%auth%' THEN 'auth_error'
			WHEN o.status_code IN (400, 404, 413, 422)
				OR o.error_type ILIKE '%invalid%'
				OR o.error_type ILIKE '%bad_request%'
				OR o.error_type ILIKE '%context%'
				OR lower(concat_ws(' ', o.error_message, o.upstream_error_message, o.provider_error_code)) ~ '(context window|context_length|maximum context|input too long|too many tokens)'
				OR o.error_type ILIKE '%unsupported%' THEN 'client_error'
			WHEN o.error_type ILIKE '%timeout%' THEN 'timeout'
			WHEN o.error_type ILIKE '%network%' THEN 'network_error'
			WHEN o.status_code >= 500 OR o.error_type ILIKE '%upstream%' THEN 'server_error'
			ELSE 'unknown_error'
		END AS error_type,
		o.created_at,
		2 AS source_priority
	FROM ops_error_logs o
	JOIN active_accounts active ON active.account_id = o.account_id::text
	WHERE o.created_at >= $1::timestamptz
		AND o.account_id IS NOT NULL
		AND o.group_id IS NOT NULL
		AND NOT COALESCE(o.is_business_limited, false)
		AND o.error_type NOT ILIKE '%model%'
		AND lower(concat_ws(' ', o.error_message, o.upstream_error_message, o.provider_error_code)) NOT LIKE '%model%not supported%'
		AND NOT (lower(concat_ws(' ', o.error_message, o.upstream_error_message, o.provider_error_code)) LIKE '%no auth available%'
			AND lower(concat_ws(' ', o.error_message, o.upstream_error_message, o.provider_error_code)) LIKE '%model=%')
		AND COALESCE(o.status_code, 0) NOT IN (400, 404, 413, 422)
		AND o.error_type NOT ILIKE '%invalid%'
		AND o.error_type NOT ILIKE '%bad_request%'
		AND o.error_type NOT ILIKE '%context%'
		AND lower(concat_ws(' ', o.error_message, o.upstream_error_message, o.provider_error_code)) !~ '(context window|context_length|maximum context|input too long|too many tokens)'
		AND o.error_type NOT ILIKE '%unsupported%'
),
failure_dedup AS (
	SELECT DISTINCT ON (group_id, account_id, event_key)
		group_id, account_id, error_type, created_at
	FROM failure_raw
	-- Keep one failure for a retried request. A SubPilot final failure is
	-- authoritative; otherwise keep the newest upstream error so an older
	-- cancellation cannot be replaced by a stale duplicate.
	ORDER BY group_id, account_id, event_key,
		CASE WHEN source_priority = 1 THEN 0 ELSE 1 END,
		created_at DESC,
		source_priority
),
failure_metrics AS (
	SELECT
		group_id,
		account_id,
		COUNT(*)::int AS failures_24h,
		COUNT(*) FILTER (WHERE created_at >= $2::timestamptz)::int AS failures_today,
		COUNT(*) FILTER (WHERE created_at >= $1::timestamptz + interval '23 hours 55 minutes')::int AS failures_5m,
		COUNT(*) FILTER (WHERE created_at >= $1::timestamptz + interval '23 hours 30 minutes')::int AS failures_30m,
		COUNT(*) FILTER (WHERE error_type = 'auth_error')::int AS auth_error,
		COUNT(*) FILTER (WHERE error_type = 'quota_exhausted')::int AS quota_exhausted,
		COUNT(*) FILTER (WHERE error_type = 'rate_limited')::int AS rate_limited,
		COUNT(*) FILTER (WHERE error_type = 'overloaded')::int AS overloaded,
		COUNT(*) FILTER (WHERE error_type = 'timeout')::int AS timeout,
		COUNT(*) FILTER (WHERE error_type = 'network_error')::int AS network_error
	FROM failure_dedup
	GROUP BY group_id, account_id
)
SELECT
	COALESCE(u.group_id, f.group_id) AS group_id,
	COALESCE(u.account_id, f.account_id) AS account_id,
	(COALESCE(u.successes_24h, 0) + COALESCE(f.failures_24h, 0))::int AS requests_24h,
	COALESCE(u.successes_24h, 0)::int AS successes_24h,
	COALESCE(u.degraded_successes_24h, 0)::int AS degraded_successes_24h,
	COALESCE(u.severe_slow_successes_24h, 0)::int AS severe_slow_successes_24h,
	COALESCE(f.failures_24h, 0)::int AS failures_24h,
	(COALESCE(u.successes_today, 0) + COALESCE(f.failures_today, 0))::int AS requests_today,
	COALESCE(u.successes_today, 0)::int AS successes_today,
	COALESCE(f.failures_today, 0)::int AS failures_today,
	(COALESCE(u.successes_5m, 0) + COALESCE(f.failures_5m, 0))::int AS requests_5m,
	COALESCE(u.successes_5m, 0)::int AS successes_5m,
	COALESCE(f.failures_5m, 0)::int AS failures_5m,
	COALESCE(u.degraded_successes_5m, 0)::int AS degraded_successes_5m,
	COALESCE(u.severe_slow_successes_5m, 0)::int AS severe_slow_successes_5m,
	(COALESCE(u.successes_30m, 0) + COALESCE(f.failures_30m, 0))::int AS requests_30m,
	COALESCE(u.successes_30m, 0)::int AS successes_30m,
	COALESCE(f.failures_30m, 0)::int AS failures_30m,
	COALESCE(u.degraded_successes_30m, 0)::int AS degraded_successes_30m,
	COALESCE(u.severe_slow_successes_30m, 0)::int AS severe_slow_successes_30m,
	COALESCE(u.official_usd_24h, 0)::float8 AS official_usd_24h,
	COALESCE(u.official_usd_today, 0)::float8 AS official_usd_today,
	u.p50_ttft_ms,
	u.p90_ttft_ms,
	COALESCE(f.auth_error, 0)::int AS auth_error,
	COALESCE(f.quota_exhausted, 0)::int AS quota_exhausted,
	COALESCE(f.rate_limited, 0)::int AS rate_limited,
	COALESCE(f.overloaded, 0)::int AS overloaded,
	COALESCE(f.timeout, 0)::int AS timeout,
	COALESCE(f.network_error, 0)::int AS network_error
FROM usage_metrics u
FULL OUTER JOIN failure_metrics f ON f.group_id = u.group_id AND f.account_id = u.account_id`)
	now := time.Now()
	rows, err := s.db.QueryContext(ctx, query, now.Add(-24*time.Hour), shanghaiDayStart(now))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	metrics := map[dashboardEventMetricKey]dashboardEventMetric{}
	for rows.Next() {
		var groupID, accountID string
		var authError, quotaExhausted, rateLimited, overloaded, timeoutCount, networkError int
		metric := dashboardEventMetric{errorTrend: emptyErrorTrend()}
		if err := rows.Scan(
			&groupID,
			&accountID,
			&metric.requests24h,
			&metric.successes24h,
			&metric.degradedSuccesses24h,
			&metric.severeSlowSuccesses24h,
			&metric.failures24h,
			&metric.requestsToday,
			&metric.successesToday,
			&metric.failuresToday,
			&metric.metrics5m.Requests,
			&metric.metrics5m.Successes,
			&metric.metrics5m.Failures,
			&metric.metrics5m.DegradedSuccesses,
			&metric.metrics5m.SevereSlowSuccesses,
			&metric.metrics30m.Requests,
			&metric.metrics30m.Successes,
			&metric.metrics30m.Failures,
			&metric.metrics30m.DegradedSuccesses,
			&metric.metrics30m.SevereSlowSuccesses,
			&metric.officialUSD24h,
			&metric.officialUSDToday,
			&metric.p50TTFTMS,
			&metric.p90TTFTMS,
			&authError,
			&quotaExhausted,
			&rateLimited,
			&overloaded,
			&timeoutCount,
			&networkError,
		); err != nil {
			return nil, err
		}
		metric.errorTrend["auth_error"] = authError
		metric.errorTrend["quota_exhausted"] = quotaExhausted
		metric.errorTrend["rate_limited"] = rateLimited
		metric.errorTrend["overloaded"] = overloaded
		metric.errorTrend["timeout"] = timeoutCount
		metric.errorTrend["network_error"] = networkError
		metrics[dashboardEventMetricKey{groupID: groupID, accountID: accountID}] = metric
	}
	return metrics, rows.Err()
}

// dashboardUsageMetrics is intentionally limited to usage_logs. The combined
// dashboardEventMetrics query also classifies historical failure records from
// several tables; that classification is useful but must not hide successful
// requests when it exceeds its optional dashboard budget.
func (s *AdminStore) dashboardUsageMetrics(ctx context.Context) (map[dashboardEventMetricKey]dashboardEventMetric, error) {
	query := withSQLTokens(`
WITH active_accounts AS NOT MATERIALIZED (
	SELECT a.id::text AS account_id
	FROM accounts a
	LEFT JOIN subpilot_channel_configs cfg ON cfg.account_id = a.id::text
	WHERE a.deleted_at IS NULL
		AND COALESCE(a.schedulable, true)
		AND LOWER(COALESCE(a.status, '')) IN ('', 'active', 'enabled', 'healthy')
		AND COALESCE(cfg.enabled, true)
)
SELECT
	ul.group_id::text AS group_id,
	ul.account_id::text AS account_id,
	COUNT(*)::int AS requests_24h,
	COUNT(*)::int AS successes_24h,
	COUNT(*) FILTER (WHERE NULLIF(ul.first_token_ms, 0) >= 6000)::int AS degraded_successes_24h,
	COUNT(*) FILTER (WHERE NULLIF(ul.first_token_ms, 0) >= {{client_timeout_ms}})::int AS severe_slow_successes_24h,
	COUNT(*) FILTER (WHERE ul.created_at >= $2::timestamptz)::int AS requests_today,
	COUNT(*) FILTER (WHERE ul.created_at >= $2::timestamptz)::int AS successes_today,
	COUNT(*) FILTER (WHERE ul.created_at >= $1::timestamptz + interval '23 hours 55 minutes')::int AS requests_5m,
	COUNT(*) FILTER (WHERE ul.created_at >= $1::timestamptz + interval '23 hours 55 minutes')::int AS successes_5m,
	COUNT(*) FILTER (WHERE ul.created_at >= $1::timestamptz + interval '23 hours 30 minutes')::int AS requests_30m,
	COUNT(*) FILTER (WHERE ul.created_at >= $1::timestamptz + interval '23 hours 30 minutes')::int AS successes_30m,
	COUNT(*) FILTER (
		WHERE ul.created_at >= $1::timestamptz + interval '23 hours 55 minutes'
			AND NULLIF(ul.first_token_ms, 0) >= 6000
	)::int AS degraded_successes_5m,
	COUNT(*) FILTER (
		WHERE ul.created_at >= $1::timestamptz + interval '23 hours 55 minutes'
			AND NULLIF(ul.first_token_ms, 0) >= {{client_timeout_ms}}
	)::int AS severe_slow_successes_5m,
	COUNT(*) FILTER (
		WHERE ul.created_at >= $1::timestamptz + interval '23 hours 30 minutes'
			AND NULLIF(ul.first_token_ms, 0) >= 6000
	)::int AS degraded_successes_30m,
	COUNT(*) FILTER (
		WHERE ul.created_at >= $1::timestamptz + interval '23 hours 30 minutes'
			AND NULLIF(ul.first_token_ms, 0) >= {{client_timeout_ms}}
	)::int AS severe_slow_successes_30m,
	COALESCE(SUM(ul.total_cost), 0)::float8 AS official_usd_24h,
	COALESCE(SUM(ul.total_cost) FILTER (WHERE ul.created_at >= $2::timestamptz), 0)::float8 AS official_usd_today,
	percentile_cont(0.5) WITHIN GROUP (ORDER BY NULLIF(ul.first_token_ms, 0))::int AS p50_ttft_ms,
	percentile_cont(0.9) WITHIN GROUP (ORDER BY NULLIF(ul.first_token_ms, 0))::int AS p90_ttft_ms
FROM usage_logs ul
JOIN active_accounts active ON active.account_id = ul.account_id::text
LEFT JOIN subpilot_group_configs cfg ON cfg.group_id = ul.group_id::text
WHERE ul.created_at >= $1::timestamptz
	AND ul.group_id IS NOT NULL
	AND ul.account_id IS NOT NULL
	AND (
		COALESCE((cfg.policy->>'include_non_stream_usage')::boolean, true)
		OR COALESCE(NULLIF(ul.request_type, 0), CASE WHEN ul.stream THEN 2 ELSE 1 END) <> 1
	)
GROUP BY ul.group_id, ul.account_id`)
	now := time.Now()
	rows, err := s.db.QueryContext(ctx, query, now.Add(-24*time.Hour), shanghaiDayStart(now))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	metrics := map[dashboardEventMetricKey]dashboardEventMetric{}
	for rows.Next() {
		var groupID, accountID string
		metric := dashboardEventMetric{errorTrend: emptyErrorTrend()}
		if err := rows.Scan(
			&groupID,
			&accountID,
			&metric.requests24h,
			&metric.successes24h,
			&metric.degradedSuccesses24h,
			&metric.severeSlowSuccesses24h,
			&metric.requestsToday,
			&metric.successesToday,
			&metric.metrics5m.Requests,
			&metric.metrics5m.Successes,
			&metric.metrics30m.Requests,
			&metric.metrics30m.Successes,
			&metric.metrics5m.DegradedSuccesses,
			&metric.metrics5m.SevereSlowSuccesses,
			&metric.metrics30m.DegradedSuccesses,
			&metric.metrics30m.SevereSlowSuccesses,
			&metric.officialUSD24h,
			&metric.officialUSDToday,
			&metric.p50TTFTMS,
			&metric.p90TTFTMS,
		); err != nil {
			return nil, err
		}
		metrics[dashboardEventMetricKey{groupID: groupID, accountID: accountID}] = metric
	}
	return metrics, rows.Err()
}

var dashboardErrorDetailsQuery = withSQLTokens(`
WITH active_accounts AS NOT MATERIALIZED (
	SELECT a.id::text AS account_id
	FROM accounts a
	LEFT JOIN subpilot_channel_configs cfg ON cfg.account_id = a.id::text
	WHERE a.deleted_at IS NULL
		AND COALESCE(a.schedulable, true)
		AND LOWER(COALESCE(a.status, '')) IN ('', 'active', 'enabled', 'healthy')
		AND COALESCE(cfg.enabled, true)
),
raw_errors AS (
	SELECT
		o.group_id::text AS group_id,
		o.account_id::text AS account_id,
		COALESCE(NULLIF(o.upstream_status_code, 0), NULLIF(o.status_code, 0), 0)::int AS status_code,
		CASE
			WHEN o.error_type ILIKE '%model%'
				OR lower(concat_ws(' ', o.error_message, o.upstream_error_message, o.provider_error_code)) LIKE '%model%not supported%'
				OR (lower(concat_ws(' ', o.error_message, o.upstream_error_message, o.provider_error_code)) LIKE '%no auth available%'
					AND lower(concat_ws(' ', o.error_message, o.upstream_error_message, o.provider_error_code)) LIKE '%model=%') THEN 'model_error'
			WHEN o.status_code = 429 OR o.error_type ILIKE '%rate%' THEN 'rate_limited'
			WHEN o.error_type ILIKE '%quota%' OR o.error_type ILIKE '%billing%' THEN 'quota_exhausted'
			WHEN o.status_code IN (401, 403) OR o.error_type ILIKE '%auth%' THEN 'auth_error'
			WHEN o.status_code IN (400, 404, 413, 422)
				OR o.upstream_status_code IN (400, 404, 413, 422)
				OR o.error_type ILIKE '%invalid%'
				OR o.error_type ILIKE '%bad_request%'
				OR o.error_type ILIKE '%context%'
				OR lower(concat_ws(' ', o.error_message, o.upstream_error_message, o.provider_error_code)) ~ '(context window|context_length|maximum context|input too long|too many tokens)'
				OR o.error_type ILIKE '%unsupported%' THEN 'client_error'
			WHEN o.error_type ILIKE '%timeout%' THEN 'timeout'
			WHEN o.error_type ILIKE '%network%' THEN 'network_error'
			WHEN o.status_code >= 500 OR o.upstream_status_code >= 500 OR o.error_type ILIKE '%upstream%' THEN 'server_error'
			ELSE COALESCE(NULLIF(o.error_type, ''), 'unknown_error')
		END AS error_type,
		COALESCE(NULLIF(o.error_message, ''), NULLIF(o.upstream_error_message, ''), NULLIF(o.provider_error_code, ''), NULLIF(o.error_type, ''), 'unknown error') AS error_message,
		o.created_at
	FROM ops_error_logs o
	JOIN active_accounts active ON active.account_id = o.account_id::text
	WHERE o.created_at >= $1::timestamptz
		AND o.account_id IS NOT NULL
		AND o.group_id IS NOT NULL
		AND NOT COALESCE(o.is_business_limited, false)
		AND o.error_type NOT ILIKE '%model%'
		AND lower(concat_ws(' ', o.error_message, o.upstream_error_message, o.provider_error_code)) NOT LIKE '%model%not supported%'
		AND NOT (lower(concat_ws(' ', o.error_message, o.upstream_error_message, o.provider_error_code)) LIKE '%no auth available%'
			AND lower(concat_ws(' ', o.error_message, o.upstream_error_message, o.provider_error_code)) LIKE '%model=%')
		AND COALESCE(NULLIF(o.upstream_status_code, 0), NULLIF(o.status_code, 0), 0) NOT IN (400, 404, 413, 422)
		AND o.error_type NOT ILIKE '%invalid%'
		AND o.error_type NOT ILIKE '%bad_request%'
		AND o.error_type NOT ILIKE '%context%'
		AND lower(concat_ws(' ', o.error_message, o.upstream_error_message, o.provider_error_code)) !~ '(context window|context_length|maximum context|input too long|too many tokens)'
		AND o.error_type NOT ILIKE '%unsupported%'
	UNION ALL
	SELECT
		e.group_id,
		e.account_id,
		COALESCE(e.status_code, 0)::int AS status_code,
		COALESCE(NULLIF(e.error_type, ''), 'unknown_error') AS error_type,
		COALESCE(NULLIF(e.payload->>'error_message', ''), NULLIF(e.payload->>'message', ''), NULLIF(e.error_type, ''), 'unknown error') AS error_message,
		e.created_at
	FROM subpilot_events e
	JOIN active_accounts active ON active.account_id = e.account_id
	WHERE e.created_at >= $1::timestamptz
		AND e.account_id IS NOT NULL
		AND e.group_id IS NOT NULL
		AND e.event_type = 'failure'
		AND e.error_type NOT IN ({{non_account_error_types}})
		AND NOT (COALESCE(e.status_code, 0) IN (400, 404, 413, 422) AND COALESCE(e.error_type, '') IN ('', 'unknown_error'))
		AND NOT EXISTS (
			SELECT 1 FROM ops_error_logs report
			WHERE report.request_id = e.request_id
				AND report.account_id::text = e.account_id
				AND COALESCE(report.is_business_limited, false)
		)
	UNION ALL
	SELECT
		p.group_id,
		p.account_id,
		COALESCE(p.status_code, 0)::int AS status_code,
		COALESCE(NULLIF(p.error_type, ''), 'unknown_error') AS error_type,
		COALESCE(NULLIF(p.payload->>'error_message', ''), NULLIF(p.error_type, ''), 'unknown error') AS error_message,
		p.started_at AS created_at
	FROM subpilot_probe_runs p
	JOIN active_accounts active ON active.account_id = p.account_id
	WHERE p.started_at >= $1::timestamptz
		AND p.account_id IS NOT NULL
		AND COALESCE(p.group_id, '') <> ''
		AND lower(p.status) NOT IN ('success', 'ok', 'healthy', 'degraded')
		AND COALESCE(p.error_type, '') NOT IN ({{non_account_error_types}})
),
ranked AS (
	SELECT
		group_id,
		account_id,
		status_code,
		error_type,
		error_message,
		created_at,
		COUNT(*) FILTER (WHERE created_at >= now() - interval '30 minutes') OVER (PARTITION BY group_id, account_id, status_code) AS count_30m,
		ROW_NUMBER() OVER (PARTITION BY group_id, account_id, status_code, error_type ORDER BY created_at DESC) AS rn
	FROM raw_errors
)
SELECT group_id, account_id, status_code, error_type, error_message, count_30m::int, created_at AS last_seen_at
FROM ranked
WHERE rn = 1
ORDER BY created_at DESC
LIMIT 500`)

func (s *AdminStore) dashboardErrorDetails(ctx context.Context) (map[dashboardErrorDetailKey][]httpapi.DashboardErrorDetailDTO, error) {
	rows, err := s.db.QueryContext(ctx, dashboardErrorDetailsQuery, time.Now().Add(-24*time.Hour))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	details := map[dashboardErrorDetailKey][]httpapi.DashboardErrorDetailDTO{}
	for rows.Next() {
		var groupID, accountID, errorType, errorMessage string
		var statusCode, count30m int
		var lastSeenAt time.Time
		if err := rows.Scan(&groupID, &accountID, &statusCode, &errorType, &errorMessage, &count30m, &lastSeenAt); err != nil {
			return nil, err
		}
		key := dashboardErrorDetailKey{groupID: groupID, accountID: accountID}
		details[key] = append(details[key], httpapi.DashboardErrorDetailDTO{
			StatusCode:   statusCode,
			ErrorType:    errorType,
			ErrorMessage: errorMessage,
			Count30m:     count30m,
			LastSeenAt:   lastSeenAt.UTC().Format(time.RFC3339),
		})
	}
	return details, rows.Err()
}

var dashboardTimelineQuery = withSQLTokens(`
WITH params AS (
	SELECT
		$1::text AS account_id_text,
		$2::text AS group_id_text,
		NULLIF($1::text, '')::bigint AS account_id_bigint,
		NULLIF($2::text, '')::bigint AS group_id_bigint,
		$3::int AS degraded_threshold_ms,
		set_config('max_parallel_workers_per_gather', '0', true) AS disabled_parallel
),
usage_recent AS (
	SELECT
		'usage' AS source,
		CASE
			WHEN NULLIF(usage_logs.first_token_ms, 0) >= params.degraded_threshold_ms THEN 'degraded'
			ELSE 'healthy'
		END AS status,
		NULLIF(usage_logs.first_token_ms, 0)::int AS ttft_ms,
		NULLIF(usage_logs.duration_ms, 0)::int AS ping_ms,
		usage_logs.created_at AS checked_at,
		NULL::text AS model,
		NULL::text AS message
	FROM usage_logs, params
	WHERE usage_logs.account_id = params.account_id_bigint
		AND usage_logs.created_at >= now() - interval '24 hours'
	ORDER BY usage_logs.created_at DESC
	LIMIT 60
),
probe_recent AS (
	SELECT DISTINCT ON (subpilot_probe_runs.started_at)
		'probe' AS source,
		CASE
			WHEN lower(subpilot_probe_runs.status) IN ('success', 'ok', 'healthy')
				AND lower(COALESCE(NULLIF(subpilot_probe_runs.payload->>'model', ''), subpilot_probe_runs.probe_type)) LIKE '%image%' THEN 'healthy'
			WHEN lower(subpilot_probe_runs.status) IN ('success', 'ok', 'healthy')
				AND COALESCE(NULLIF(subpilot_probe_runs.first_token_ms, 0), NULLIF(subpilot_probe_runs.latency_ms, 0), 0) >= params.degraded_threshold_ms THEN 'degraded'
			WHEN lower(subpilot_probe_runs.status) IN ('success', 'ok', 'healthy') THEN 'healthy'
			WHEN lower(subpilot_probe_runs.status) IN ('degraded', 'rate_limited', 'overloaded') THEN 'degraded'
			WHEN lower(subpilot_probe_runs.status) = 'cooldown' THEN 'cooldown'
			ELSE 'failed'
		END AS status,
		COALESCE(NULLIF(subpilot_probe_runs.first_token_ms, 0), NULLIF(subpilot_probe_runs.latency_ms, 0))::int AS ttft_ms,
		NULLIF(subpilot_probe_runs.latency_ms, 0)::int AS ping_ms,
		subpilot_probe_runs.started_at AS checked_at,
		COALESCE(NULLIF(subpilot_probe_runs.payload->>'model', ''), subpilot_probe_runs.probe_type) AS model,
		subpilot_probe_runs.error_type AS message
	FROM subpilot_probe_runs, params
	WHERE subpilot_probe_runs.account_id = params.account_id_text
		AND subpilot_probe_runs.started_at >= now() - interval '24 hours'
	ORDER BY subpilot_probe_runs.started_at DESC, subpilot_probe_runs.id DESC
	LIMIT 60
),
subpilot_recent AS (
	SELECT
		'subpilot' AS source,
		'failed' AS status,
		NULLIF(subpilot_events.first_token_ms, 0)::int AS ttft_ms,
		NULLIF(subpilot_events.duration_ms, 0)::int AS ping_ms,
		subpilot_events.created_at AS checked_at,
		NULL::text AS model,
		subpilot_events.error_type AS message
	FROM subpilot_events, params
		WHERE subpilot_events.account_id = params.account_id_text
		AND subpilot_events.event_type = 'failure'
		AND subpilot_events.error_type NOT IN ({{non_account_error_types}})
		AND NOT (COALESCE(subpilot_events.status_code, 0) IN (400, 404, 413, 422) AND COALESCE(subpilot_events.error_type, '') IN ('', 'unknown_error'))
		AND NOT EXISTS (
			SELECT 1 FROM ops_error_logs report
			WHERE report.request_id = subpilot_events.request_id
				AND report.account_id::text = subpilot_events.account_id
				AND COALESCE(report.is_business_limited, false)
		)
		AND subpilot_events.created_at >= now() - interval '24 hours'
	ORDER BY subpilot_events.created_at DESC
	LIMIT 60
),
ops_recent AS (
	SELECT
		'ops' AS source,
		'failed' AS status,
		NULLIF(ops_error_logs.time_to_first_token_ms, 0)::int AS ttft_ms,
		COALESCE(NULLIF(ops_error_logs.upstream_latency_ms, 0), NULLIF(ops_error_logs.duration_ms, 0))::int AS ping_ms,
		ops_error_logs.created_at AS checked_at,
		NULL::text AS model,
		ops_error_logs.error_type AS message
	FROM ops_error_logs, params
	WHERE ops_error_logs.account_id = params.account_id_bigint
		AND NOT COALESCE(ops_error_logs.is_business_limited, false)
		AND ops_error_logs.error_type NOT ILIKE '%model%'
		AND lower(concat_ws(' ', ops_error_logs.error_message, ops_error_logs.upstream_error_message, ops_error_logs.provider_error_code)) NOT LIKE '%model%not supported%'
		AND NOT (lower(concat_ws(' ', ops_error_logs.error_message, ops_error_logs.upstream_error_message, ops_error_logs.provider_error_code)) LIKE '%no auth available%'
			AND lower(concat_ws(' ', ops_error_logs.error_message, ops_error_logs.upstream_error_message, ops_error_logs.provider_error_code)) LIKE '%model=%')
		AND COALESCE(ops_error_logs.status_code, 0) NOT IN (400, 404, 413, 422)
		AND ops_error_logs.error_type NOT ILIKE '%invalid%'
		AND ops_error_logs.error_type NOT ILIKE '%bad_request%'
		AND ops_error_logs.error_type NOT ILIKE '%context%'
		AND lower(concat_ws(' ', ops_error_logs.error_message, ops_error_logs.upstream_error_message, ops_error_logs.provider_error_code)) !~ '(context window|context_length|maximum context|input too long|too many tokens)'
		AND ops_error_logs.error_type NOT ILIKE '%unsupported%'
		AND ops_error_logs.created_at >= now() - interval '24 hours'
	ORDER BY ops_error_logs.created_at DESC
	LIMIT 60
),
account_events AS (
	SELECT * FROM usage_recent
	UNION ALL
	SELECT * FROM probe_recent
	UNION ALL
	SELECT * FROM subpilot_recent
	UNION ALL
	SELECT * FROM ops_recent
),
ranked AS (
	SELECT
		source,
		status,
		ttft_ms,
		ping_ms,
		checked_at,
		model,
		message,
		ROW_NUMBER() OVER (ORDER BY checked_at DESC) AS combined_rn,
		ROW_NUMBER() OVER (
			PARTITION BY CASE WHEN source = 'probe' THEN 'probe' ELSE 'usage' END
			ORDER BY checked_at DESC
		) AS source_rn
	FROM account_events
)
SELECT source, status, ttft_ms, ping_ms, checked_at, model, message
FROM ranked
	WHERE combined_rn <= 60 OR source_rn <= 60
ORDER BY checked_at DESC`)

const dashboardTimelineQueryTimeout = 5 * time.Second

func (s *AdminStore) dashboardTimelineCached(ctx context.Context, accountID, groupID, probeModel string, degradedThresholdMS int) ([]httpapi.DashboardTimelinePointDTO, []httpapi.DashboardTimelinePointDTO, []httpapi.DashboardTimelinePointDTO, []httpapi.DashboardProbeLogDTO, *int, *int, error) {
	cacheKey := accountID + "\x00" + groupID + "\x00" + probeModel + "\x00" + strconv.Itoa(degradedThresholdMS)
	s.timelineMu.Lock()
	version := s.timelineVersion[accountID]
	if cached, ok := s.timelineCache[cacheKey]; ok && time.Now().Before(cached.expiresAt) {
		s.timelineMu.Unlock()
		return cached.timeline, cached.usageTimeline, cached.probeTimeline, cached.probeLogs, cached.latestTTFT, cached.latestPing, nil
	}
	s.timelineMu.Unlock()

	timeline, usageTimeline, probeTimeline, probeLogs, latestTTFT, latestPing, err := s.dashboardTimeline(ctx, accountID, groupID, probeModel, degradedThresholdMS)
	if err != nil {
		return nil, nil, nil, nil, nil, nil, err
	}
	s.timelineMu.Lock()
	defer s.timelineMu.Unlock()
	if version != s.timelineVersion[accountID] {
		return timeline, usageTimeline, probeTimeline, probeLogs, latestTTFT, latestPing, nil
	}
	if s.timelineCache == nil {
		s.timelineCache = make(map[string]dashboardTimelineCacheEntry)
	}
	s.timelineCache[cacheKey] = dashboardTimelineCacheEntry{
		timeline: timeline, usageTimeline: usageTimeline, probeTimeline: probeTimeline,
		probeLogs: probeLogs, latestTTFT: latestTTFT, latestPing: latestPing,
		expiresAt: time.Now().Add(dashboardTimelineCacheTTL),
	}
	return timeline, usageTimeline, probeTimeline, probeLogs, latestTTFT, latestPing, nil
}

func (s *AdminStore) dashboardTimelineBestEffort(ctx context.Context, accountID, groupID, probeModel string, degradedThresholdMS int) ([]httpapi.DashboardTimelinePointDTO, []httpapi.DashboardTimelinePointDTO, []httpapi.DashboardTimelinePointDTO, []httpapi.DashboardProbeLogDTO, *int, *int, bool, error) {
	timelineCtx, cancel := context.WithTimeout(ctx, dashboardTimelineQueryTimeout)
	defer cancel()

	timeline, usageTimeline, probeTimeline, probeLogs, latestTTFT, latestPing, err := s.dashboardTimelineCached(timelineCtx, accountID, groupID, probeModel, degradedThresholdMS)
	if err == nil {
		return timeline, usageTimeline, probeTimeline, probeLogs, latestTTFT, latestPing, true, nil
	}
	if ctx.Err() != nil {
		return nil, nil, nil, nil, nil, nil, false, ctx.Err()
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(timelineCtx.Err(), context.DeadlineExceeded) {
		return nil, nil, nil, nil, nil, nil, false, nil
	}
	return nil, nil, nil, nil, nil, nil, false, err
}

func (s *AdminStore) dashboardTimeline(ctx context.Context, accountID, groupID, probeModel string, degradedThresholdMS int) ([]httpapi.DashboardTimelinePointDTO, []httpapi.DashboardTimelinePointDTO, []httpapi.DashboardTimelinePointDTO, []httpapi.DashboardProbeLogDTO, *int, *int, error) {
	degradedThresholdMS = defaultPositive(degradedThresholdMS, defaultMaxAcceptableTTFTMS)
	rows, err := s.db.QueryContext(ctx, dashboardTimelineQuery, accountID, groupID, degradedThresholdMS)
	if err != nil {
		return nil, nil, nil, nil, nil, nil, err
	}
	defer func() { _ = rows.Close() }()

	recent := []httpapi.DashboardTimelinePointDTO{}
	usageRecent := []httpapi.DashboardTimelinePointDTO{}
	probeRecent := []httpapi.DashboardTimelinePointDTO{}
	logs := []httpapi.DashboardProbeLogDTO{}
	var latestTTFT *int
	var latestPing *int
	var latestUsageTTFT *int
	var latestUsagePing *int
	latestProbeCaptured := false
	latestUsageCaptured := false
	for rows.Next() {
		var source, status string
		var model, message sql.NullString
		var firstTokenMS, latencyMS sql.NullInt64
		var checkedAt time.Time
		if err := rows.Scan(&source, &status, &firstTokenMS, &latencyMS, &checkedAt, &model, &message); err != nil {
			return nil, nil, nil, nil, nil, nil, err
		}
		ttft := nullableInt(firstTokenMS)
		ping := nullableInt(latencyMS)
		imageProbe := source == "probe" && strings.Contains(strings.ToLower(defaultString(model.String, probeModel)), "image")
		if imageProbe {
			ttft = nil
		} else if source == "probe" && ttft == nil && ping != nil {
			ttft = ping
		}
		point := httpapi.DashboardTimelinePointDTO{
			Status:    status,
			TTFTMS:    ttft,
			PingMS:    ping,
			CheckedAt: checkedAt.UTC().Format(time.RFC3339),
		}
		if len(recent) < 60 {
			recent = append(recent, point)
		}
		if source != "probe" {
			if len(usageRecent) < 60 {
				usageRecent = append(usageRecent, point)
			}
		}
		if source == "probe" {
			if len(probeRecent) < 60 {
				probeRecent = append(probeRecent, point)
			}
		}
		if source == "probe" && len(logs) < 3 {
			logMessage := "probe ok"
			if message.Valid && message.String != "" {
				logMessage = message.String
			}
			logLatency := ttft
			if logLatency == nil {
				logLatency = ping
			}
			logs = append(logs, httpapi.DashboardProbeLogDTO{
				Time:      point.CheckedAt,
				Status:    point.Status,
				Model:     defaultString(model.String, probeModel),
				LatencyMS: logLatency,
				Message:   logMessage,
			})
		}
		if source == "probe" && !latestProbeCaptured {
			if status == "healthy" || status == "degraded" {
				latestTTFT = ttft
				latestPing = ping
			}
			latestProbeCaptured = true
		}
		if source != "probe" && !latestUsageCaptured {
			if status == "healthy" || status == "degraded" {
				latestUsageTTFT = ttft
				latestUsagePing = ping
			}
			latestUsageCaptured = true
		}
	}
	if err := rows.Err(); err != nil {
		return nil, nil, nil, nil, nil, nil, err
	}

	timeline := make([]httpapi.DashboardTimelinePointDTO, 0, 60)
	for i := len(recent) - 1; i >= 0; i-- {
		timeline = append(timeline, recent[i])
	}
	usageTimeline := make([]httpapi.DashboardTimelinePointDTO, 0, len(usageRecent))
	for i := len(usageRecent) - 1; i >= 0; i-- {
		usageTimeline = append(usageTimeline, usageRecent[i])
	}
	probeTimeline := make([]httpapi.DashboardTimelinePointDTO, 0, len(probeRecent))
	for i := len(probeRecent) - 1; i >= 0; i-- {
		probeTimeline = append(probeTimeline, probeRecent[i])
	}
	if !latestProbeCaptured {
		latestTTFT = latestUsageTTFT
		latestPing = latestUsagePing
	}
	return timeline, usageTimeline, probeTimeline, logs, latestTTFT, latestPing, nil
}

func emptyErrorTrend() map[string]int {
	return map[string]int{
		"auth_error":      0,
		"quota_exhausted": 0,
		"rate_limited":    0,
		"overloaded":      0,
		"timeout":         0,
		"network_error":   0,
	}
}

type dashboardGroupCostMetric struct {
	officialUSD      float64
	spendCNY         float64
	officialUSDToday float64
	spendCNYToday    float64
}

func applyGroupCostMetrics(groups []httpapi.DashboardGroupDTO, channels []httpapi.DashboardChannelDTO, rawCosts map[dashboardEventMetricKey]dashboardCost24h) []httpapi.DashboardGroupDTO {
	metrics := map[string]dashboardGroupCostMetric{}
	for _, channel := range channels {
		if channel.Group.ID == "" || channel.OfficialUSD24h <= 0 {
			continue
		}
		metric := metrics[channel.Group.ID]
		key := dashboardEventMetricKey{groupID: channel.Group.ID, accountID: channel.ID}
		if rawCost, ok := rawCosts[key]; ok && rawCost.officialUSD > 0 {
			metric.officialUSD += rawCost.officialUSD
			if rawCost.hasWeightedCost {
				// 使用未四舍五入的历史加权人民币花费，避免分组汇总被卡片展示精度污染。
				metric.spendCNY += rawCost.weightedSpendCNY
			} else {
				// 有用量但没有有效历史价时，回退卡片当前有效成本价（当前配置价或 rate_multiplier）。
				metric.spendCNY += rawCost.officialUSD * channel.CompositeCost24h
			}
		} else {
			metric.officialUSD += channel.OfficialUSD24h
			metric.spendCNY += channel.OfficialUSD24h * channel.CompositeCost24h
		}
		if rawCost, ok := rawCosts[key]; ok && rawCost.officialUSDToday > 0 {
			metric.officialUSDToday += rawCost.officialUSDToday
			if rawCost.hasWeightedCostToday {
				metric.spendCNYToday += rawCost.weightedSpendCNYToday
			} else {
				metric.spendCNYToday += rawCost.officialUSDToday * channel.CompositeCostToday
			}
		} else if channel.OfficialUSDToday > 0 {
			metric.officialUSDToday += channel.OfficialUSDToday
			metric.spendCNYToday += channel.OfficialUSDToday * channel.CompositeCostToday
		}
		metrics[channel.Group.ID] = metric
	}

	for i := range groups {
		metric := metrics[groups[i].ID]
		if metric.officialUSD <= 0 {
			if metric.officialUSDToday <= 0 {
				continue
			}
		} else {
			groups[i].OfficialUSD24h = round4(metric.officialUSD)
			groups[i].SpendCNY24h = round4(metric.spendCNY)
			groups[i].CompositeCost24h = round4(metric.spendCNY / metric.officialUSD)
		}
		if metric.officialUSDToday > 0 {
			groups[i].OfficialUSDToday = round4(metric.officialUSDToday)
			groups[i].SpendCNYToday = round4(metric.spendCNYToday)
			groups[i].CompositeCostToday = round4(metric.spendCNYToday / metric.officialUSDToday)
		}
	}
	return groups
}

func dashboardStatus(row dashboardChannelRow, metric dashboardEventMetric) string {
	if !row.schedulable || !row.channelEnabled || !accountStatusEnabled(row.status) {
		return "cooldown"
	}
	if metric.requests24h > 0 {
		failureRate := float64(metric.failures24h) / float64(metric.requests24h)
		degradedRate := float64(metric.degradedSuccesses24h) / float64(metric.requests24h)
		if failureRate >= 0.5 {
			return "failed"
		}
		if metric.p90TTFTMS.Valid && metric.p90TTFTMS.Int64 >= dashboardDegradedThresholdMS {
			return "degraded"
		}
		if failureRate > 0.05 || degradedRate > 0.12 {
			return "degraded"
		}
	}
	return "healthy"
}

func dashboardStatusFromDispatchHealth(row dashboardChannelRow, grade string) string {
	if !row.schedulable || !row.channelEnabled || !accountStatusEnabled(row.status) {
		return "cooldown"
	}
	switch grade {
	case string(core.CandidateHealthHealthy):
		return "healthy"
	case string(core.CandidateHealthDegraded):
		return "degraded"
	case dashboardHealthUnknownGrade:
		return "degraded"
	default:
		return "failed"
	}
}

func statusText(status string) string {
	switch status {
	case "healthy":
		return "正常"
	case "degraded":
		return "降级"
	case "cooldown":
		return "冷却"
	default:
		return "异常"
	}
}

func providerLabel(provider string) string {
	switch provider {
	case "openai":
		return "OpenAI"
	case "anthropic":
		return "Anthropic"
	case "gemini":
		return "Gemini"
	case "openrouter":
		return "OpenRouter"
	default:
		return defaultString(provider, "Unknown")
	}
}

func defaultModel(provider string) string {
	switch provider {
	case "anthropic":
		return "claude-3-haiku-20240307"
	case "gemini":
		return "gemini-2.0-flash"
	default:
		return "gpt-5.4-mini"
	}
}

func defaultProbeModel(provider string) string {
	return defaultModel(provider)
}

func availability(metric dashboardEventMetric) float64 {
	if metric.requests24h == 0 {
		return 0
	}
	return float64(metric.successes24h) / float64(metric.requests24h) * 100
}

func availabilityToday(metric dashboardEventMetric) float64 {
	if metric.requestsToday == 0 {
		return 0
	}
	return float64(metric.successesToday) / float64(metric.requestsToday) * 100
}

func availabilityFromEventMetric(metric eventMetric) float64 {
	if metric.requests24h == 0 {
		return 0
	}
	return float64(metric.successes24h) / float64(metric.requests24h) * 100
}

func score(status string, metric dashboardEventMetric, priority int) int {
	base := 900
	switch status {
	case "failed":
		base = 350
	case "degraded":
		base = 650
	case "cooldown":
		base = 500
	}
	value := base + priority
	if metric.requests24h > 0 {
		value -= int(float64(metric.failures24h) / float64(metric.requests24h) * 200)
		value -= int(float64(metric.degradedSuccesses24h) / float64(metric.requests24h) * 120)
	}
	if value < 0 {
		return 0
	}
	if value > 1000 {
		return 1000
	}
	return value
}

func scoreParts(status string, metric dashboardEventMetric, priority int, cost float64) []httpapi.DashboardScorePartDTO {
	stability := int(availability(metric) * 10)
	if metric.requests24h == 0 && status != "healthy" {
		stability = 500
	}
	if metric.requests24h > 0 && metric.degradedSuccesses24h > 0 {
		degradedRate := float64(metric.degradedSuccesses24h) / float64(metric.requests24h)
		stability -= int(degradedRate * 300)
	}
	if stability < 0 {
		stability = 0
	}
	return []httpapi.DashboardScorePartDTO{
		{Label: "稳定性", Value: stability, Max: 1000, Tone: toneForStatus(status)},
		{Label: "手动优先级", Value: priority, Max: 200, Tone: "neutral"},
		{Label: "成本扣分", Value: -int(cost * 80), Max: 180, Tone: "warn"},
	}
}

func dashboardDispatchScore(row dashboardChannelRow, group httpapi.DashboardGroupDTO, metric eventMetric, cost float64, oauthPreference core.OAuthPreferenceMode) *httpapi.DashboardDispatchScoreDTO {
	candidate := dashboardDispatchCandidate(row, metric, cost)
	req := dashboardDispatchRequest(row, group)
	req.Policy.OAuthPreference = oauthPreference
	score := core.ScoreChannel(req, candidate, core.NowMS())
	return &httpapi.DashboardDispatchScoreDTO{
		Total: round2(score.Total),
		Components: httpapi.DashboardDispatchScoreComponentsDTO{
			Stability:        round2(score.Components.Stability),
			Latency:          round2(score.Components.Latency),
			CacheAffinity:    round2(score.Components.CacheAffinity),
			NativePriority:   round2(score.Components.NativePriority),
			ManualPriority:   round2(score.Components.ManualPriority),
			OAuthBonus:       round2(score.Components.OAuthBonus),
			CostPenalty:      round2(score.Components.CostPenalty),
			SwitchingPenalty: round2(score.Components.SwitchingPenalty),
			InflightPenalty:  round2(score.Components.InflightPenalty),
			HealthPenalty:    round2(score.Components.HealthPenalty),
		},
	}
}

type dashboardDispatchHealthDTO struct {
	Grade   string
	Text    string
	Reasons []string
}

func dashboardDispatchHealth(row dashboardChannelRow, group httpapi.DashboardGroupDTO, metric eventMetric) dashboardDispatchHealthDTO {
	candidate := dashboardDispatchCandidate(row, metric, dashboardCandidateCost(row))
	req := dashboardDispatchRequest(row, group)
	nowMS := core.NowMS()
	reasons := dispatchHealthReasons(req, candidate, nowMS)
	if !candidate.Enabled || candidate.HealthStatus == core.HealthDisabled {
		text := "已停用"
		if strings.EqualFold(strings.TrimSpace(row.status), "error") {
			text = "等待恢复"
		}
		return dashboardDispatchHealthDTO{
			Grade:   string(core.CandidateHealthUnhealthy),
			Text:    text,
			Reasons: reasons,
		}
	}
	if candidate.HealthStatus == core.HealthProbing {
		return dashboardDispatchHealthDTO{Grade: string(core.CandidateHealthUnhealthy), Text: "探测中", Reasons: reasons}
	}
	grade := core.GradeCandidateHealth(req, candidate)
	if grade == core.CandidateHealthUnhealthy {
		return dashboardDispatchHealthDTO{Grade: string(grade), Text: "等待探测恢复", Reasons: reasons}
	}
	return dashboardDispatchHealthDTO{
		Grade:   string(grade),
		Text:    dispatchHealthText(grade),
		Reasons: reasons,
	}
}

func dashboardDispatchCandidate(row dashboardChannelRow, metric eventMetric, cost float64) core.ChannelCandidate {
	groupPriority := row.groupPriority
	if !row.hasGroupPriority {
		// Legacy dashboard fixtures did not project account_groups.priority.
		groupPriority = row.priority
	}
	account := storage.Sub2APIAccount{
		ID:              row.accountID,
		Name:            row.name,
		Platform:        row.platform,
		Type:            row.accountType,
		Status:          row.status,
		Schedulable:     row.schedulable,
		GroupPriority:   groupPriority,
		AccountPriority: row.priority,
		Concurrency:     row.concurrency,
	}
	config := channelConfig{
		present:               true,
		enabled:               row.channelEnabled,
		manualPriority:        row.manualPriority,
		maxConcurrency:        row.maxConcurrency,
		costCNYPerOfficialUSD: sql.NullFloat64{Float64: cost, Valid: cost > 0},
	}
	return channelCandidate(row.groupID, account, config, metric)
}

func dashboardDispatchRequest(row dashboardChannelRow, group httpapi.DashboardGroupDTO) core.SelectRequest {
	return core.SelectRequest{
		Platform:            row.platform,
		GroupID:             row.groupID,
		Model:               defaultModel(row.platform),
		MaxAcceptableTTFTMS: defaultPositive(group.MaxAcceptableTTFTMS, 2500),
		Policy: core.SelectPolicy{
			StickyTTLMS:      defaultPositiveInt64(group.StickyTTLMS, 86400000),
			DispatchStrategy: core.DispatchStrategy(group.DispatchStrategy),
		},
	}
}

func dashboardCandidateCost(row dashboardChannelRow) float64 {
	if row.costCNYPerUSD.Valid && row.costCNYPerUSD.Float64 > 0 {
		return row.costCNYPerUSD.Float64
	}
	return row.rateMultiplier
}

func dispatchHealthText(grade core.CandidateHealthGrade) string {
	switch grade {
	case core.CandidateHealthHealthy:
		return "健康正常"
	case core.CandidateHealthDegraded:
		return "健康降级"
	default:
		return "健康异常"
	}
}

func dispatchHealthReasons(req core.SelectRequest, candidate core.ChannelCandidate, nowMS int64) []string {
	reasons := []string{}
	if !candidate.Enabled || candidate.HealthStatus == core.HealthDisabled {
		reasons = append(reasons, "账号或渠道当前未启用调度")
	}
	if candidate.HealthStatus == core.HealthProbing {
		reasons = append(reasons, "账号探测中")
	}
	if candidate.HealthStatus == core.HealthSuspect {
		reasons = append(reasons, "健康状态为 suspect")
	}
	if candidate.ProbeRecoveryReady {
		if candidate.Metrics5m.Requests > 0 || candidate.Metrics30m.Requests > 0 || candidate.Metrics1h.Requests > 0 || candidate.Requests24h > 0 {
			reasons = append(reasons, "自动探测已恢复，仍以真实请求健康窗口为准")
		} else {
			reasons = append(reasons, "自动探测已恢复，等待真实请求试调度确认")
		}
	}
	if core.RequiresRealRequestProof(candidate) {
		reasons = append(reasons, "真实请求窗口只有失败、没有成功，只按约 1/32 金丝雀流量验证，直到出现一次真实成功")
	}
	if candidate.ConsecutiveFailures >= 3 {
		reasons = append(reasons, "连续失败达到 3 次")
	}
	if candidate.Metrics5m.SevereSlowSuccesses > 1 {
		reasons = append(reasons, "5m 严重慢请求超过 1 次")
	}
	if candidate.Metrics30m.SevereSlowSuccesses > 2 {
		reasons = append(reasons, "30m 严重慢请求超过 2 次")
	}
	failureRate5m := dashboardWindowFailureRate(candidate.Metrics5m)
	failureRate30m := dashboardWindowFailureRate(candidate.Metrics30m)
	// 5m 失败率展示与 GradeCandidateHealth 一致：请求数不足 8 的窗口不据此显示，
	// 否则低流量分组里一次抖动就会显示"5m 失败率超过 X%"，与真实档位不符造成闪烁。
	if candidate.Metrics5m.Requests >= 8 {
		if failureRate5m > 0.4 {
			reasons = append(reasons, "5m 失败率超过 40%")
		} else if failureRate5m > 0.1 {
			reasons = append(reasons, "5m 失败率超过 10%")
		} else if failureRate5m > 0.05 {
			reasons = append(reasons, "5m 失败率超过 5%")
		}
	}
	if failureRate30m > 0.4 {
		reasons = append(reasons, "30m 失败率超过 40%")
	} else if failureRate30m > 0.2 {
		reasons = append(reasons, "30m 失败率超过 20%")
	}
	if dashboardWindowSlowRate(candidate.Metrics5m) > 0.4 {
		reasons = append(reasons, "5m 慢请求率超过 40%")
	} else if dashboardWindowSlowRate(candidate.Metrics5m) > 0.2 {
		reasons = append(reasons, "5m 慢请求率超过 20%")
	}
	if dashboardWindowSlowRate(candidate.Metrics30m) > 0.4 {
		reasons = append(reasons, "30m 慢请求率超过 40%")
	}
	if candidate.ConsecutiveSlow >= 3 {
		reasons = append(reasons, "连续慢请求达到 3 次")
	} else if candidate.ConsecutiveSlow >= 2 {
		reasons = append(reasons, "连续慢请求达到 2 次")
	}
	if dashboardCandidateP90Exceeds(req, candidate, 1.5) {
		reasons = append(reasons, "P90 TTFT 超过极端慢请求阈值 1.5 倍")
	} else if dashboardCandidateP90Exceeds(req, candidate, 1.25) {
		reasons = append(reasons, "P90 TTFT 超过降级阈值 1.25 倍")
	}
	if core.GradeCandidateHealth(req, candidate) == core.CandidateHealthUnhealthy && !candidate.ProbeRecoveryReady {
		reasons = append(reasons, "等待自动探测成功后试调度")
	}
	if len(reasons) == 0 {
		reasons = append(reasons, "符合调度健康阈值")
	}
	return reasons
}

func dashboardWindowFailureRate(metric core.WindowMetrics) float64 {
	if metric.Requests <= 0 {
		return 0
	}
	return float64(metric.Failures) / float64(metric.Requests)
}

func dashboardWindowSlowRate(metric core.WindowMetrics) float64 {
	if metric.Successes <= 0 {
		return 0
	}
	return float64(metric.DegradedSuccesses) / float64(metric.Successes)
}

func dashboardCandidateP90Exceeds(req core.SelectRequest, candidate core.ChannelCandidate, multiplier float64) bool {
	return req.MaxAcceptableTTFTMS > 0 && candidate.TTFTP90MS != nil && *candidate.TTFTP90MS > 0 &&
		float64(*candidate.TTFTP90MS) > float64(req.MaxAcceptableTTFTMS)*multiplier
}

func dashboardMetricAsEventMetric(metric dashboardEventMetric) eventMetric {
	return eventMetric{
		requests24h:            metric.requests24h,
		successes24h:           metric.successes24h,
		failures24h:            metric.failures24h,
		degradedSuccesses24h:   metric.degradedSuccesses24h,
		severeSlowSuccesses24h: metric.severeSlowSuccesses24h,
		metrics5m:              metric.metrics5m,
		metrics30m:             metric.metrics30m,
		metrics1h:              metric.metrics1h,
		p50MS:                  metric.p50TTFTMS,
		p90MS:                  metric.p90TTFTMS,
	}
}

func dashboardCardTTFT(latestTTFT *int, hasTimeline bool, metric dashboardEventMetric) *int {
	if latestTTFT != nil {
		return latestTTFT
	}
	if hasTimeline || !metric.p50TTFTMS.Valid {
		return nil
	}
	value := int(metric.p50TTFTMS.Int64)
	return &value
}

func healthWindows(metric eventMetric) []httpapi.DashboardHealthWindowDTO {
	return []httpapi.DashboardHealthWindowDTO{
		healthWindow("5m", metric.metrics5m),
		healthWindow("30m", metric.metrics30m),
		healthWindow("1h", metric.metrics1h),
		healthWindow("24h", core.WindowMetrics{
			Requests:            metric.requests24h,
			Successes:           metric.successes24h,
			Failures:            metric.failures24h,
			DegradedSuccesses:   metric.degradedSuccesses24h,
			SevereSlowSuccesses: metric.severeSlowSuccesses24h,
		}),
	}
}

func healthWindow(window string, metric core.WindowMetrics) httpapi.DashboardHealthWindowDTO {
	successRate := 0.0
	slowRate := 0.0
	if metric.Requests > 0 {
		successRate = round2(float64(metric.Successes) / float64(metric.Requests) * 100)
		slowRate = round2(float64(metric.DegradedSuccesses) / float64(metric.Requests) * 100)
	}
	return httpapi.DashboardHealthWindowDTO{
		Window:          window,
		Requests:        metric.Requests,
		Failures:        metric.Failures,
		SuccessRate:     successRate,
		SlowRate:        slowRate,
		SevereSlowCount: metric.SevereSlowSuccesses,
	}
}

func toneForStatus(status string) string {
	switch status {
	case "healthy":
		return "good"
	case "degraded", "cooldown":
		return "warn"
	default:
		return "bad"
	}
}

func requestTrend(metric dashboardEventMetric) []httpapi.DashboardTrendPointDTO {
	return []httpapi.DashboardTrendPointDTO{{
		Label:   "24h",
		Success: metric.successes24h,
		Failed:  metric.failures24h,
	}}
}

func nullableInt(value sql.NullInt64) *int {
	if !value.Valid {
		return nil
	}
	result := int(value.Int64)
	return &result
}

func defaultString(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

func dashboardAvailableModels(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var data map[string]any
	if err := json.Unmarshal([]byte(raw), &data); err != nil {
		return nil
	}
	if models := dashboardStringList(data, "models", "available_models", "model"); len(models) > 0 {
		return models
	}
	return modelMappingPatterns(data)
}

func accountModelPatterns(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var data map[string]any
	if err := json.Unmarshal([]byte(raw), &data); err != nil {
		return nil
	}
	if patterns := modelMappingPatterns(data); len(patterns) > 0 {
		return patterns
	}
	return dashboardStringList(data, "models", "available_models", "model")
}

func modelMappingPatterns(data map[string]any) []string {
	raw, ok := data["model_mapping"]
	if !ok {
		return nil
	}
	mapping, ok := raw.(map[string]any)
	if !ok || len(mapping) == 0 {
		return nil
	}
	patterns := make([]string, 0, len(mapping))
	for pattern := range mapping {
		patterns = append(patterns, pattern)
	}
	patterns = compactStrings(patterns)
	sort.Strings(patterns)
	return patterns
}

func dashboardStringList(data map[string]any, keys ...string) []string {
	for _, key := range keys {
		value, ok := data[key]
		if !ok {
			continue
		}
		var values []string
		switch typed := value.(type) {
		case []any:
			values = make([]string, 0, len(typed))
			for _, entry := range typed {
				if text, ok := entry.(string); ok {
					values = append(values, text)
				}
			}
		case []string:
			values = typed
		case string:
			values = strings.Split(typed, ",")
		}
		return compactStrings(values)
	}
	return nil
}

func compactStrings(values []string) []string {
	out := make([]string, 0, len(values))
	seen := map[string]bool{}
	for _, value := range values {
		text := strings.TrimSpace(value)
		if text == "" || seen[text] {
			continue
		}
		seen[text] = true
		out = append(out, text)
	}
	return out
}

func defaultPositive(value, fallback int) int {
	if value <= 0 {
		return fallback
	}
	return value
}

func defaultPositiveInt64(value, fallback int64) int64 {
	if value <= 0 {
		return fallback
	}
	return value
}

func normalizeDispatchStrategy(strategy string) string {
	switch core.DispatchStrategy(strings.TrimSpace(strategy)) {
	case core.DispatchStrategyCostFirst:
		return string(core.DispatchStrategyCostFirst)
	case core.DispatchStrategyBalanced:
		return string(core.DispatchStrategyBalanced)
	default:
		return string(core.DispatchStrategyStableFirst)
	}
}

func normalizeOAuthPreference(preference string) string {
	switch core.OAuthPreferenceMode(strings.TrimSpace(preference)) {
	case core.OAuthPreferenceOff:
		return string(core.OAuthPreferenceOff)
	case core.OAuthPreferenceHealthyTiebreak:
		return string(core.OAuthPreferenceHealthyTiebreak)
	default:
		return string(core.OAuthPreferencePreferHealthy)
	}
}

func round2(value float64) float64 {
	return math.Round(value*100) / 100
}

func round4(value float64) float64 {
	return math.Round(value*10000) / 10000
}

type EventSink struct {
	db *sql.DB
}

func NewEventSink(db *sql.DB) *EventSink {
	return &EventSink{db: db}
}

func (s *EventSink) Publish(ctx context.Context, event httpapi.DispatchEvent) error {
	occurredAt := event.OccurredAt
	if occurredAt.IsZero() {
		occurredAt = time.Now()
	}
	officialUSDUsed := event.OfficialUSDUsed
	if officialUSDUsed <= 0 {
		officialUSDUsed = s.lookupUsageLogOfficialUSDUsed(ctx, event.RequestID, event.AccountID)
	}
	const query = `
INSERT INTO subpilot_events (
	request_id, group_id, api_key_id, account_id, event_type, status_code, error_type, duration_ms, first_token_ms, official_usd_used, request_type, stream, created_at
) VALUES ($1, $2, NULLIF($3, ''), NULLIF($4, ''), $5, NULLIF($6, 0), NULLIF($7, ''), NULLIF($8, 0), NULLIF($9, 0), NULLIF($10::numeric, 0), $11, $12, $13)`
	_, err := s.db.ExecContext(ctx, query,
		event.RequestID,
		event.GroupID,
		event.APIKeyID,
		event.AccountID,
		string(event.Type),
		event.StatusCode,
		string(event.ErrorType),
		event.LatencyMS,
		event.FirstTokenMS,
		officialUSDUsed,
		event.RequestType,
		event.Stream,
		occurredAt,
	)
	return err
}

func (s *AdminStore) ChannelBalanceOverview(ctx context.Context) (httpapi.ChannelBalanceOverviewDTO, error) {
	settings, err := s.channelBalanceSettings(ctx)
	if err != nil {
		return httpapi.ChannelBalanceOverviewDTO{}, err
	}
	// Keep unsupported records for historical accounting without scheduling
	// balance lookups or offering their stored credentials for editing.
	const query = `
SELECT ` + channelBalanceAccountSelectColumns + `
FROM subpilot_channel_balance_accounts
WHERE type IN ('newapi', 'sub2api')
ORDER BY id DESC`
	rows, err := s.db.QueryContext(ctx, query)
	if err != nil {
		return httpapi.ChannelBalanceOverviewDTO{}, err
	}
	defer func() { _ = rows.Close() }()

	items := []httpapi.ChannelBalanceAccountDTO{}
	summary := httpapi.ChannelBalanceSummaryDTO{}
	for rows.Next() {
		account, err := scanChannelBalanceAccount(rows)
		if err != nil {
			return httpapi.ChannelBalanceOverviewDTO{}, err
		}
		account = sanitizeBalanceAccount(account)
		items = append(items, account)
		summary.Total++
		if account.Enabled {
			summary.Monitored++
		}
		if account.LowBalance {
			summary.LowBalance++
		}
		if account.AlertEnabled {
			summary.AlertEnabled++
		}
		if account.BalanceUpdatedTime > summary.LastRefreshTime {
			summary.LastRefreshTime = account.BalanceUpdatedTime
		}
	}
	if err := rows.Err(); err != nil {
		return httpapi.ChannelBalanceOverviewDTO{}, err
	}
	return httpapi.ChannelBalanceOverviewDTO{Summary: summary, Settings: settings, Items: items}, nil
}

func (s *AdminStore) SaveChannelBalanceSettings(ctx context.Context, settings httpapi.ChannelBalanceSettingsDTO) error {
	const query = `
INSERT INTO subpilot_runtime_settings (key, value, updated_at)
VALUES ($1, $2, now())
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now()`
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, query, "channel_balance_auto_refresh_minutes", strconv.Itoa(settings.AutoRefreshMinutes)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, query, "upstream_cost_sync_interval_minutes", strconv.Itoa(settings.CostSyncIntervalMinutes)); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *AdminStore) CreateChannelBalanceAccount(ctx context.Context, account httpapi.ChannelBalanceAccountDTO) (httpapi.ChannelBalanceAccountDTO, error) {
	account = normalizeBalanceAccountForStore(account)
	const query = `
INSERT INTO subpilot_channel_balance_accounts (
	name, type, base_url, recharge_url, key, upstream_user_id, enabled, threshold, alert_enabled,
	alert_cooldown_hours, contact_channel, contact_info, remark, billing_identity, sub2api_email, sub2api_password,
	recharge_multiplier, balance_exchange_rate, cost_sync_enabled, cost_sync_locked, created_at, updated_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, now(), now())
RETURNING ` + channelBalanceAccountSelectColumns
	created, err := queryChannelBalanceAccount(ctx, s.db, query,
		account.Name, account.Type, account.BaseURL, account.RechargeURL, account.Key, account.UpstreamUserID,
		account.Enabled, account.Threshold, account.AlertEnabled, account.AlertCooldownHours,
		account.ContactChannel, account.ContactInfo, account.Remark, account.BillingIdentity, account.Sub2APIEmail, account.Sub2APIPassword,
		account.RechargeMultiplier, account.BalanceExchangeRate, account.CostSyncEnabled, account.CostSyncLocked,
	)
	if err != nil {
		return httpapi.ChannelBalanceAccountDTO{}, err
	}
	return sanitizeBalanceAccount(created), nil
}

func (s *AdminStore) GetChannelBalanceAccount(ctx context.Context, id int64) (httpapi.ChannelBalanceAccountDTO, error) {
	const query = `
SELECT ` + channelBalanceAccountSelectColumns + `
FROM subpilot_channel_balance_accounts
WHERE id = $1`
	return queryChannelBalanceAccount(ctx, s.db, query, id)
}

func (s *AdminStore) UpdateChannelBalanceAccount(ctx context.Context, id int64, account httpapi.ChannelBalanceAccountDTO) (httpapi.ChannelBalanceAccountDTO, error) {
	account = normalizeBalanceAccountForStore(account)
	const query = `
UPDATE subpilot_channel_balance_accounts SET
	name = $1,
	type = $2,
	base_url = $3,
	recharge_url = $4,
	key = $5,
	upstream_user_id = $6,
	enabled = $7,
	threshold = $8,
	alert_enabled = $9,
	alert_cooldown_hours = $10,
	contact_channel = $11,
	contact_info = $12,
	remark = $13,
	billing_identity = $14,
	sub2api_email = $15,
	sub2api_password = $16,
	recharge_multiplier = $17,
	balance_exchange_rate = $18,
	cost_sync_enabled = $19,
	cost_sync_locked = $20,
	updated_at = now()
WHERE id = $21
RETURNING ` + channelBalanceAccountSelectColumns
	updated, err := queryChannelBalanceAccount(ctx, s.db, query,
		account.Name, account.Type, account.BaseURL, account.RechargeURL, account.Key, account.UpstreamUserID,
		account.Enabled, account.Threshold, account.AlertEnabled, account.AlertCooldownHours,
		account.ContactChannel, account.ContactInfo, account.Remark, account.BillingIdentity, account.Sub2APIEmail, account.Sub2APIPassword,
		account.RechargeMultiplier, account.BalanceExchangeRate, account.CostSyncEnabled, account.CostSyncLocked, id,
	)
	if err != nil {
		return httpapi.ChannelBalanceAccountDTO{}, err
	}
	return sanitizeBalanceAccount(updated), nil
}

func (s *AdminStore) DeleteChannelBalanceAccount(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM subpilot_channel_balance_accounts WHERE id = $1`, id)
	return err
}

func (s *AdminStore) UpdateChannelBalance(ctx context.Context, id int64, balance float64, unit string, updatedAt int64) (httpapi.ChannelBalanceAccountDTO, error) {
	unit = strings.TrimSpace(unit)
	if unit == "" {
		unit = "USD"
	}
	const query = `
UPDATE subpilot_channel_balance_accounts SET
	balance = $1,
	unit = $2,
	balance_updated_time = $3,
	updated_at = now()
WHERE id = $4
RETURNING ` + channelBalanceAccountSelectColumns
	updated, err := queryChannelBalanceAccount(ctx, s.db, query, balance, unit, updatedAt, id)
	if err != nil {
		return httpapi.ChannelBalanceAccountDTO{}, err
	}
	return sanitizeBalanceAccount(updated), nil
}

func (s *AdminStore) channelBalanceSettings(ctx context.Context) (httpapi.ChannelBalanceSettingsDTO, error) {
	const query = `
SELECT
	COALESCE((SELECT value FROM subpilot_runtime_settings WHERE key = 'channel_balance_auto_refresh_minutes'), '0') AS auto_refresh_minutes,
	COALESCE((SELECT value FROM subpilot_runtime_settings WHERE key = 'upstream_cost_sync_interval_minutes'), '0') AS cost_sync_interval_minutes`
	var rawRefresh, rawCostSync string
	if err := s.db.QueryRowContext(ctx, query).Scan(&rawRefresh, &rawCostSync); err != nil {
		return httpapi.ChannelBalanceSettingsDTO{}, err
	}
	minutes, err := strconv.Atoi(strings.TrimSpace(rawRefresh))
	if err != nil || minutes < 0 {
		minutes = 0
	}
	if minutes > 10080 {
		minutes = 10080
	}
	costSyncMinutes, err := strconv.Atoi(strings.TrimSpace(rawCostSync))
	if err != nil || costSyncMinutes < 0 {
		costSyncMinutes = 0
	}
	if costSyncMinutes > 10080 {
		costSyncMinutes = 10080
	}
	return httpapi.ChannelBalanceSettingsDTO{AutoRefreshMinutes: minutes, CostSyncIntervalMinutes: costSyncMinutes}, nil
}

func (s *AdminStore) costManagementSettings(ctx context.Context) (httpapi.CostManagementSettingsDTO, error) {
	const query = `
SELECT
	COALESCE((SELECT value FROM subpilot_runtime_settings WHERE key = 'upstream_cost_sync_interval_minutes'), '0') AS interval_minutes,
	COALESCE((SELECT value FROM subpilot_runtime_settings WHERE key = 'cost_management_alert_enabled'), 'true') AS alert_enabled,
	COALESCE((SELECT value FROM subpilot_runtime_settings WHERE key = 'cost_management_alert_threshold_percent'), '20') AS alert_threshold_percent`
	var rawInterval, rawAlertEnabled, rawThreshold string
	if err := s.db.QueryRowContext(ctx, query).Scan(&rawInterval, &rawAlertEnabled, &rawThreshold); err != nil {
		return httpapi.CostManagementSettingsDTO{}, err
	}
	interval, err := strconv.Atoi(strings.TrimSpace(rawInterval))
	if err != nil || interval < 0 {
		interval = 0
	}
	if interval > 10080 {
		interval = 10080
	}
	threshold, err := strconv.Atoi(strings.TrimSpace(rawThreshold))
	if err != nil || threshold <= 0 {
		threshold = 20
	}
	if threshold > 1000 {
		threshold = 1000
	}
	return httpapi.CostManagementSettingsDTO{
		IntervalMinutes:       interval,
		AlertEnabled:          boolSetting(defaultString(rawAlertEnabled, "true")),
		AlertThresholdPercent: threshold,
	}, nil
}

func (s *AdminStore) SaveUpstreamCostSyncSettings(ctx context.Context, settings httpapi.UpstreamCostSyncSettingsDTO) error {
	const query = `
INSERT INTO subpilot_runtime_settings (key, value, updated_at)
VALUES ('upstream_cost_sync_interval_minutes', $1, now())
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now()`
	_, err := s.db.ExecContext(ctx, query, strconv.Itoa(settings.IntervalMinutes))
	return err
}

func (s *AdminStore) RecordUpstreamCostSyncResult(ctx context.Context, id int64, success bool, message string, syncedAt int64) error {
	_, err := s.db.ExecContext(ctx, `
UPDATE subpilot_channel_balance_accounts SET
	cost_sync_last_time = $1,
	cost_sync_last_success = $2,
	cost_sync_last_message = $3,
	updated_at = now()
WHERE id = $4`, syncedAt, success, strings.TrimSpace(message), id)
	return err
}

func (s *AdminStore) ListCostSyncSourceAccounts(ctx context.Context) ([]httpapi.CostSyncSourceAccountDTO, error) {
	const query = `
SELECT
	a.id::text,
	COALESCE(a.name, ''),
	COALESCE(a.platform, ''),
	COALESCE(a.credentials->>'base_url', a.credentials->>'baseURL', a.credentials->>'url', a.credentials->>'endpoint', ''),
	COALESCE(a.credentials->>'api_key', a.credentials->>'key', ''),
	COALESCE(cfg.probe_model, ''),
	cfg.cost_cny_per_official_usd
FROM accounts a
LEFT JOIN subpilot_channel_configs cfg ON cfg.account_id = a.id::text
WHERE a.deleted_at IS NULL
	AND COALESCE(a.credentials->>'api_key', a.credentials->>'key', '') <> ''
	AND NOT EXISTS (
		SELECT 1
		FROM account_groups image_membership
		JOIN groups image_group ON image_group.id = image_membership.group_id
		WHERE image_membership.account_id = a.id
			AND image_group.deleted_at IS NULL
			AND image_group.name ~* '(image|生图)'
	)`
	rows, err := s.db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []httpapi.CostSyncSourceAccountDTO
	for rows.Next() {
		var item httpapi.CostSyncSourceAccountDTO
		var cost sql.NullFloat64
		if err := rows.Scan(&item.AccountID, &item.AccountName, &item.Platform, &item.BaseURL, &item.APIKey, &item.ProbeModel, &cost); err != nil {
			return nil, err
		}
		item.BaseURL = strings.TrimRight(strings.TrimSpace(item.BaseURL), "/")
		if cost.Valid {
			item.CostCNYPerOfficialUSD = &cost.Float64
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *AdminStore) GetNotificationConfig(ctx context.Context) (httpapi.NotificationConfigDTO, error) {
	const query = `
SELECT key, value FROM subpilot_runtime_settings
WHERE key IN (
	'notification_bark_enabled',
	'notification_bark_server_url',
	'notification_bark_device_key',
	'notification_bark_group',
	'notification_dingtalk_enabled',
	'notification_dingtalk_webhook',
	'notification_dingtalk_secret',
	'notification_email_enabled',
	'notification_smtp_host',
	'notification_smtp_port',
	'notification_smtp_tls_mode',
	'notification_smtp_username',
	'notification_smtp_password',
	'notification_email_from',
	'notification_email_recipients',
	'notification_last_test_time',
	'notification_last_test_succeeded',
	'notification_last_test_message'
)`
	rows, err := s.db.QueryContext(ctx, query)
	if err != nil {
		return httpapi.NotificationConfigDTO{}, err
	}
	defer func() { _ = rows.Close() }()
	values := map[string]string{}
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return httpapi.NotificationConfigDTO{}, err
		}
		values[key] = value
	}
	if err := rows.Err(); err != nil {
		return httpapi.NotificationConfigDTO{}, err
	}
	return notificationConfigFromSettings(values), nil
}

func (s *AdminStore) SaveNotificationConfig(ctx context.Context, config httpapi.NotificationConfigDTO) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	const query = `
INSERT INTO subpilot_runtime_settings (key, value, updated_at)
VALUES ($1, $2, now())
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now()`
	for _, item := range notificationConfigSettings(config) {
		key, value := item[0], item[1]
		if _, err := tx.ExecContext(ctx, query, key, value); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *AdminStore) GetVideoPriceMonitorSettings(ctx context.Context) (httpapi.VideoPriceMonitorSettingsDTO, error) {
	const query = `
SELECT key, value
FROM subpilot_runtime_settings
WHERE key IN ('video_price_monitor_enabled', 'video_price_monitor_alert_enabled')`
	rows, err := s.db.QueryContext(ctx, query)
	if err != nil {
		return httpapi.VideoPriceMonitorSettingsDTO{}, err
	}
	defer func() { _ = rows.Close() }()
	values := map[string]string{}
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return httpapi.VideoPriceMonitorSettingsDTO{}, err
		}
		values[key] = value
	}
	if err := rows.Err(); err != nil {
		return httpapi.VideoPriceMonitorSettingsDTO{}, err
	}
	return httpapi.VideoPriceMonitorSettingsDTO{
		Enabled:         boolSetting(defaultString(values["video_price_monitor_enabled"], "true")),
		IntervalMinutes: 5,
		AlertEnabled:    boolSetting(defaultString(values["video_price_monitor_alert_enabled"], "true")),
	}, nil
}

func (s *AdminStore) SaveVideoPriceMonitorSettings(ctx context.Context, settings httpapi.VideoPriceMonitorSettingsDTO) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	const query = `
INSERT INTO subpilot_runtime_settings (key, value, updated_at)
VALUES ($1, $2, now())
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now()`
	values := [][2]string{
		{"video_price_monitor_enabled", strconv.FormatBool(settings.Enabled)},
		{"video_price_monitor_alert_enabled", strconv.FormatBool(settings.AlertEnabled)},
	}
	for _, item := range values {
		if _, err := tx.ExecContext(ctx, query, item[0], item[1]); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *AdminStore) ListVideoPriceMonitorSources(ctx context.Context) ([]httpapi.VideoPriceMonitorSourceDTO, error) {
	const query = `
SELECT
	a.id::text,
	COALESCE(a.name, ''),
	COALESCE(a.platform, ''),
	COALESCE(a.credentials->>'base_url', ''),
	COALESCE(a.credentials->>'api_key', ''),
	COALESCE(a.credentials->>'video_protocol', 'native'),
	COALESCE(a.credentials->'video_pricing', '[]'::jsonb),
	COALESCE(a.credentials->'model_mapping', '{}'::jsonb),
	COALESCE(group_config.group_id, ''),
	COALESCE(group_config.group_name, ''),
	COALESCE(
		CASE WHEN a.credentials->>'video_markup_multiplier' ~ '^[0-9]+([.][0-9]+)?$'
			THEN (a.credentials->>'video_markup_multiplier')::double precision END,
		group_config.markup_multiplier, 1),
	CASE WHEN a.credentials->>'video_markup_multiplier' ~ '^[0-9]+([.][0-9]+)?$'
		THEN 'video_markup_multiplier'
		WHEN group_config.multiplier_source IS NOT NULL THEN group_config.multiplier_source
		ELSE 'default' END
FROM accounts a
LEFT JOIN LATERAL (
	SELECT
		g.id::text AS group_id,
		COALESCE(g.name, '') AS group_name,
		CASE
			WHEN g.video_rate_independent THEN COALESCE(g.video_rate_multiplier, 1)
			ELSE COALESCE(g.rate_multiplier, 1)
		END AS markup_multiplier,
		CASE WHEN g.video_rate_independent THEN 'video_rate_multiplier' ELSE 'rate_multiplier' END AS multiplier_source
	FROM account_groups ag
	JOIN groups g ON g.id = ag.group_id AND g.deleted_at IS NULL
	WHERE ag.account_id = a.id
	ORDER BY g.id
	LIMIT 1
) group_config ON true
WHERE a.deleted_at IS NULL
	AND LOWER(COALESCE(a.platform, '')) = 'xiaoapi'
	AND jsonb_typeof(COALESCE(a.credentials->'video_pricing', '[]'::jsonb)) = 'array'
	AND (
		jsonb_array_length(COALESCE(a.credentials->'video_pricing', '[]'::jsonb)) > 0
		OR a.credentials ? 'video_protocol'
	)
ORDER BY a.name, a.id`
	rows, err := s.db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	sources := []httpapi.VideoPriceMonitorSourceDTO{}
	for rows.Next() {
		var accountID, accountName, platform, endpoint, token, protocol, groupID, groupName, multiplierSource string
		var markupMultiplier float64
		var pricingRaw, mappingRaw []byte
		if err := rows.Scan(
			&accountID, &accountName, &platform, &endpoint, &token, &protocol, &pricingRaw, &mappingRaw,
			&groupID, &groupName, &markupMultiplier, &multiplierSource,
		); err != nil {
			return nil, err
		}
		var rules []map[string]any
		if err := json.Unmarshal(pricingRaw, &rules); err != nil {
			continue
		}
		mapping := map[string]string{}
		_ = json.Unmarshal(mappingRaw, &mapping)
		configuredModels := map[string]struct{}{}
		emitted := 0
		for _, rule := range rules {
			model := strings.TrimSpace(videoRuleString(rule["model"]))
			resolution := strings.TrimSpace(videoRuleString(rule["resolution"]))
			price := videoRuleFloat(rule["price_per_second"])
			if model == "" || resolution == "" || price < 0 {
				continue
			}
			upstreamModel := strings.TrimSpace(mapping[model])
			if upstreamModel == "" {
				upstreamModel = model
			}
			billingUnit := strings.TrimSpace(videoRuleString(rule["billing_unit"]))
			// 本地定价币种：优先取定价规则里的 currency，缺省人民币。
			// video_pricing 是「上游成本 × 倍率」后的售价，上游（xiaoapi/ctmoai 等）均以 CNY 计价。
			// 此处原先写死 "USD"，造成一因两果：
			//   1) 价格监控页把 ¥0.1725 渲染成 $0.1725（前端直接读 local_currency）；
			//   2) video_price_monitor.go:816 的 currenciesMatch（上游 CNY vs 本地 USD）为 false，
			//      差额百分比计算被跳过，页面恒显示 0.00%。
			localCurrency := strings.ToUpper(strings.TrimSpace(videoRuleString(rule["currency"])))
			if localCurrency == "" {
				localCurrency = videoLocalCurrencyDefault
			}
			configuredModels[strings.ToLower(model)] = struct{}{}
			sourceID := strings.Join([]string{"xiaoapi", accountID, model, resolution}, ":")
			sources = append(sources, httpapi.VideoPriceMonitorSourceDTO{
				ID: sourceID, Name: accountName + " / " + model + " / " + resolution,
				AccountID: accountID, AccountName: accountName, Platform: platform,
				Endpoint: endpoint, Token: token, Protocol: protocol,
				Model: model, UpstreamModel: upstreamModel, Resolution: resolution,
				BillingUnit: billingUnit, LocalPrice: price, LocalCurrency: localCurrency, LocalConfigured: true,
				MarkupMultiplier: markupMultiplier, MultiplierSource: multiplierSource,
				GroupID: groupID, GroupName: groupName, ModelMapping: mapping,
			})
			emitted++
		}
		for model, upstreamModel := range mapping {
			model = strings.TrimSpace(model)
			upstreamModel = strings.TrimSpace(upstreamModel)
			if model == "" {
				continue
			}
			if _, configured := configuredModels[strings.ToLower(model)]; configured {
				continue
			}
			if upstreamModel == "" {
				upstreamModel = model
			}
			sources = append(sources, httpapi.VideoPriceMonitorSourceDTO{
				ID:   strings.Join([]string{"xiaoapi", accountID, model, "unconfigured"}, ":"),
				Name: accountName + " / " + model, AccountID: accountID, AccountName: accountName, Platform: platform,
				Endpoint: endpoint, Token: token, Protocol: protocol, Model: model, UpstreamModel: upstreamModel,
				LocalCurrency: videoLocalCurrencyDefault, MarkupMultiplier: markupMultiplier, MultiplierSource: multiplierSource,
				GroupID: groupID, GroupName: groupName, ModelMapping: mapping,
			})
			emitted++
		}
		if emitted == 0 {
			// Keep an account with only video_protocol visible to the monitor so
			// an empty local configuration can be populated from its catalog.
			sources = append(sources, httpapi.VideoPriceMonitorSourceDTO{
				ID:   strings.Join([]string{"xiaoapi", accountID, "__catalog__"}, ":"),
				Name: accountName + " / 上游视频目录", AccountID: accountID, AccountName: accountName, Platform: platform,
				Endpoint: endpoint, Token: token, Protocol: protocol, LocalCurrency: videoLocalCurrencyDefault,
				MarkupMultiplier: markupMultiplier, MultiplierSource: multiplierSource,
				GroupID: groupID, GroupName: groupName, ModelMapping: mapping,
			})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return sources, nil
}

func (s *AdminStore) GetVideoPriceMonitorState(ctx context.Context) ([]httpapi.VideoPriceMonitorItemDTO, error) {
	var raw string
	err := s.db.QueryRowContext(ctx, `
SELECT COALESCE(
	(SELECT value FROM subpilot_runtime_settings WHERE key = 'video_price_monitor_state'),
	'[]'
)`).Scan(&raw)
	if err != nil {
		return nil, err
	}
	items := []httpapi.VideoPriceMonitorItemDTO{}
	if strings.TrimSpace(raw) == "" {
		return items, nil
	}
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		return []httpapi.VideoPriceMonitorItemDTO{}, nil
	}
	return items, nil
}

func (s *AdminStore) SaveVideoPriceMonitorState(ctx context.Context, items []httpapi.VideoPriceMonitorItemDTO) error {
	encoded, err := json.Marshal(items)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `
INSERT INTO subpilot_runtime_settings (key, value, updated_at)
VALUES ('video_price_monitor_state', $1, now())
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now()`, string(encoded))
	return err
}

func (s *AdminStore) ApplyVideoPriceMonitorMutations(ctx context.Context, mutations []httpapi.VideoPriceMonitorMutationDTO) error {
	if len(mutations) == 0 {
		return nil
	}
	byAccount := map[string][]httpapi.VideoPriceMonitorMutationDTO{}
	accountIDs := []string{}
	for _, mutation := range mutations {
		if _, exists := byAccount[mutation.AccountID]; !exists {
			accountIDs = append(accountIDs, mutation.AccountID)
		}
		byAccount[mutation.AccountID] = append(byAccount[mutation.AccountID], mutation)
	}
	sort.Strings(accountIDs)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, accountID := range accountIDs {
		var raw []byte
		if err := tx.QueryRowContext(ctx, `
SELECT credentials
FROM accounts
WHERE id::text = $1 AND deleted_at IS NULL
FOR UPDATE`, accountID).Scan(&raw); err != nil {
			return err
		}
		credentials := map[string]any{}
		if err := json.Unmarshal(raw, &credentials); err != nil {
			return fmt.Errorf("parse video credentials for account %s: %w", accountID, err)
		}
		changed := false
		for _, mutation := range byAccount[accountID] {
			mutationChanged, err := applyVideoCredentialMutation(credentials, mutation)
			if err != nil {
				return err
			}
			changed = changed || mutationChanged
		}
		if !changed {
			continue
		}
		encoded, err := json.Marshal(credentials)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE accounts SET credentials = $2::jsonb, updated_at = now() WHERE id::text = $1`, accountID, string(encoded)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func applyVideoCredentialMutation(credentials map[string]any, mutation httpapi.VideoPriceMonitorMutationDTO) (bool, error) {
	rawRules, _ := credentials["video_pricing"].([]any)
	rules := make([]any, 0, len(rawRules))
	changed := false
	if mutation.Type == "add_rule" {
		model := strings.TrimSpace(mutation.Model)
		resolution := strings.TrimSpace(mutation.Resolution)
		if model == "" || resolution == "" {
			return false, errors.New("自动添加视频价格规则缺少模型或分辨率")
		}
		if mutation.LocalPrice < 0 || math.IsNaN(mutation.LocalPrice) || math.IsInf(mutation.LocalPrice, 0) {
			return false, errors.New("自动添加视频价格规则的价格无效")
		}
		for _, rawRule := range rawRules {
			rule, ok := rawRule.(map[string]any)
			if !ok {
				continue
			}
			if strings.EqualFold(strings.TrimSpace(videoRuleString(rule["model"])), model) &&
				strings.EqualFold(strings.TrimSpace(videoRuleString(rule["resolution"])), resolution) {
				return false, nil
			}
		}
		rule := map[string]any{
			"model": model, "resolution": resolution, "price_per_second": mutation.LocalPrice,
		}
		if unit := strings.TrimSpace(mutation.BillingUnit); unit != "" {
			rule["billing_unit"] = unit
		}
		rules = append(rules, rawRules...)
		rules = append(rules, rule)
		credentials["video_pricing"] = rules
		if upstream := strings.TrimSpace(mutation.UpstreamModel); upstream != "" && !strings.EqualFold(upstream, model) {
			mapping, _ := credentials["model_mapping"].(map[string]any)
			if mapping == nil {
				mapping = map[string]any{}
			}
			if current := strings.TrimSpace(videoRuleString(mapping[model])); !strings.EqualFold(current, upstream) {
				mapping[model] = upstream
				credentials["model_mapping"] = mapping
			}
		}
		return true, nil
	}
	for _, rawRule := range rawRules {
		rule, ok := rawRule.(map[string]any)
		if !ok {
			rules = append(rules, rawRule)
			continue
		}
		modelMatches := strings.EqualFold(strings.TrimSpace(videoRuleString(rule["model"])), strings.TrimSpace(mutation.Model))
		resolutionMatches := strings.EqualFold(strings.TrimSpace(videoRuleString(rule["resolution"])), strings.TrimSpace(mutation.Resolution))
		switch mutation.Type {
		case "update_price":
			if modelMatches && resolutionMatches {
				if current := videoRuleFloat(rule["price_per_second"]); math.Abs(current-mutation.LocalPrice) > 1e-9 {
					rule["price_per_second"] = mutation.LocalPrice
					changed = true
				}
			}
			rules = append(rules, rule)
		case "remove_rule":
			if modelMatches && resolutionMatches {
				changed = true
				continue
			}
			rules = append(rules, rule)
		case "remove_model":
			if modelMatches {
				changed = true
				continue
			}
			rules = append(rules, rule)
		default:
			return false, fmt.Errorf("unsupported video price mutation %q", mutation.Type)
		}
	}
	credentials["video_pricing"] = rules
	if mutation.Type == "remove_model" || (mutation.Type == "remove_rule" && !videoPricingContainsModel(rules, mutation.Model)) {
		changed = removeVideoCredentialModels(credentials, mutation.Model, mutation.UpstreamModel) || changed
	}
	return changed, nil
}

func videoPricingContainsModel(rules []any, model string) bool {
	for _, rawRule := range rules {
		rule, _ := rawRule.(map[string]any)
		if strings.EqualFold(strings.TrimSpace(videoRuleString(rule["model"])), strings.TrimSpace(model)) {
			return true
		}
	}
	return false
}

func removeVideoCredentialModels(credentials map[string]any, models ...string) bool {
	changed := false
	for _, field := range []string{"model_mapping", "video_capabilities"} {
		values, ok := credentials[field].(map[string]any)
		if !ok {
			continue
		}
		for key := range values {
			for _, model := range models {
				if strings.EqualFold(strings.TrimSpace(key), strings.TrimSpace(model)) {
					delete(values, key)
					changed = true
					break
				}
			}
		}
	}
	for _, field := range []string{"models", "available_models"} {
		values, ok := credentials[field].([]any)
		if !ok {
			continue
		}
		kept := make([]any, 0, len(values))
		for _, value := range values {
			remove := false
			for _, model := range models {
				if strings.EqualFold(strings.TrimSpace(videoRuleString(value)), strings.TrimSpace(model)) {
					remove = true
					break
				}
			}
			if remove {
				changed = true
				continue
			}
			kept = append(kept, value)
		}
		credentials[field] = kept
	}
	return changed
}

func (s *AdminStore) GetVideoPriceMonitorHistory(ctx context.Context) ([]httpapi.VideoPriceMonitorHistoryDTO, error) {
	var raw string
	err := s.db.QueryRowContext(ctx, `
SELECT COALESCE(
	(SELECT value FROM subpilot_runtime_settings WHERE key = 'video_price_monitor_history'),
	'[]'
)`).Scan(&raw)
	if err != nil {
		return nil, err
	}
	history := []httpapi.VideoPriceMonitorHistoryDTO{}
	if strings.TrimSpace(raw) == "" {
		return history, nil
	}
	if err := json.Unmarshal([]byte(raw), &history); err != nil {
		return []httpapi.VideoPriceMonitorHistoryDTO{}, nil
	}
	return history, nil
}

func (s *AdminStore) SaveVideoPriceMonitorHistory(ctx context.Context, history []httpapi.VideoPriceMonitorHistoryDTO) error {
	encoded, err := json.Marshal(history)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `
INSERT INTO subpilot_runtime_settings (key, value, updated_at)
VALUES ('video_price_monitor_history', $1, now())
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now()`, string(encoded))
	return err
}

// videoLocalCurrencyDefault 是本地视频定价的币种。
// 注意：这是「我们卖给客户的价格」的币种，不是上游成本的币种。
//   - sub2api 的用户余额以 USD 计，video_pricing.price_per_second 直接按 USD/秒 扣费
//     （实测 video_jobs：768p × 4 秒 = 0.46 USD = 0.115 × 4）。
//   - 上游 ctmoai 另有一套真实计费：GET /api/pricing 的 model_price，quota_type=1 表示按次，
//     单位 USD/请求（768p=0.15 / 1080p=0.25 / cf-2k=0.35）。
//
// ⚠️ 上游 /v1/models 返回的 pricing.mode=per_second、currency=CNY 与实际扣费不符（疑似展示字段），
// 不能作为成本口径引用——这正是价格监控页此前读错数据源的根源。
//
// 若某天出现以 CNY 或其它币种定价的账号，在 video_pricing 条目里加 "currency" 覆盖即可。
const videoLocalCurrencyDefault = "USD"

func videoRuleString(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return ""
}

func videoRuleFloat(value any) float64 {
	switch typed := value.(type) {
	case float64:
		return typed
	case json.Number:
		parsed, _ := typed.Float64()
		return parsed
	case string:
		parsed, _ := strconv.ParseFloat(strings.TrimSpace(typed), 64)
		return parsed
	default:
		return -1
	}
}

func (s *AdminStore) MarkChannelBalanceAlertSent(ctx context.Context, id int64, sentAt int64) error {
	_, err := s.db.ExecContext(ctx, `
UPDATE subpilot_channel_balance_accounts SET last_alert_time = $1, updated_at = now()
WHERE id = $2`, sentAt, id)
	return err
}

func (s *AdminStore) CostManagementOverview(ctx context.Context) (httpapi.CostManagementOverviewDTO, error) {
	settings, err := s.costManagementSettings(ctx)
	if err != nil {
		return httpapi.CostManagementOverviewDTO{}, err
	}
	history, err := s.ListRecentCostSyncHistory(ctx, httpapi.CostManagementHistoryQueryDTO{Limit: 20})
	if err != nil {
		return httpapi.CostManagementOverviewDTO{}, err
	}

	const query = `
SELECT
	b.id, b.name, b.type, b.base_url, a.id::text, COALESCE(a.name, ''), COALESCE(s.api_key_fingerprint, ''),
	COALESCE(s.group_id, ''), COALESCE(s.group_name, ''), s.normal_multiplier, s.dedicated_multiplier,
	COALESCE(s.effective_multiplier, 0), COALESCE(s.multiplier_source, 'unknown'),
	COALESCE(NULLIF(s.recharge_multiplier, 0), NULLIF(b.recharge_multiplier, 0), 1),
	COALESCE(s.calculated_cost, 0), COALESCE(s.previous_cost, cfg.cost_cny_per_official_usd, 0),
	COALESCE(s.current_config_cost, cfg.cost_cny_per_official_usd, 0), COALESCE(s.change_percent, 0),
	CASE
		WHEN b.cost_sync_last_time > COALESCE(s.last_sync_time, 0) AND NOT b.cost_sync_last_success THEN 'failed'
		WHEN s.account_id IS NOT NULL THEN s.status
		ELSE 'unknown'
	END,
	CASE
		WHEN b.cost_sync_last_time > COALESCE(s.last_sync_time, 0) AND NOT b.cost_sync_last_success
			THEN COALESCE(NULLIF(b.cost_sync_last_message, ''), '上游成本同步失败')
		WHEN s.account_id IS NOT NULL THEN s.message
		WHEN NOT b.cost_sync_enabled THEN '成本同步未开启'
		ELSE '等待首次同步'
	END,
	COALESCE(s.locked, b.cost_sync_locked, false),
	GREATEST(COALESCE(s.last_sync_time, 0), CASE WHEN NOT b.cost_sync_last_success THEN b.cost_sync_last_time ELSE 0 END)
FROM accounts a
JOIN subpilot_channel_balance_accounts b
	ON lower(regexp_replace(b.base_url, '/+$', '')) = lower(regexp_replace(COALESCE(a.credentials->>'base_url', a.credentials->>'baseURL', a.credentials->>'url', a.credentials->>'endpoint', ''), '/+$', ''))
	AND b.enabled
LEFT JOIN subpilot_channel_configs cfg ON cfg.account_id = a.id::text
LEFT JOIN subpilot_cost_sync_snapshots s ON s.balance_account_id = b.id AND s.account_id = a.id::text
WHERE a.deleted_at IS NULL
	AND COALESCE(a.credentials->>'api_key', a.credentials->>'key', '') <> ''
ORDER BY b.base_url, b.name, a.name, a.id::text`
	rows, err := s.db.QueryContext(ctx, query)
	if err != nil {
		return httpapi.CostManagementOverviewDTO{}, err
	}
	defer func() { _ = rows.Close() }()

	upstreams := []httpapi.CostManagementUpstreamDTO{}
	index := map[string]int{}
	for rows.Next() {
		account, err := scanCostManagementAccount(rows)
		if err != nil {
			return httpapi.CostManagementOverviewDTO{}, err
		}
		key := fmt.Sprintf("%d\x00%s", account.BalanceAccountID, normalizeStoredBaseURL(account.BaseURL))
		pos, ok := index[key]
		if !ok {
			upstreams = append(upstreams, httpapi.CostManagementUpstreamDTO{
				BalanceAccountID:   account.BalanceAccountID,
				BalanceAccountName: account.BalanceAccountName,
				UpstreamType:       account.UpstreamType,
				BaseURL:            account.BaseURL,
				RechargeMultiplier: account.RechargeMultiplier,
				Accounts:           []httpapi.CostManagementAccountDTO{},
			})
			pos = len(upstreams) - 1
			index[key] = pos
		}
		upstreams[pos].Accounts = append(upstreams[pos].Accounts, account)
		if account.LastSyncTime > 0 && account.LastSyncTime > latestCostManagementSync(upstreams[pos].Accounts[:len(upstreams[pos].Accounts)-1]) {
			upstreams[pos].RechargeMultiplier = account.RechargeMultiplier
		}
	}
	if err := rows.Err(); err != nil {
		return httpapi.CostManagementOverviewDTO{}, err
	}
	cacheCtx, cancelCache := independentDashboardQueryContext(ctx, dashboardOptionalQueryTimeout)
	cacheGroups, cacheErr := s.costManagementCacheGroups(cacheCtx)
	cancelCache()
	if cacheErr != nil {
		// Cache analytics is supplementary. A slow or older usage_logs schema
		// must never make the main cost ledger unavailable.
		log.Printf("cost management cache analytics unavailable: %v", cacheErr)
		cacheGroups = []httpapi.CostManagementCacheGroupDTO{}
	}
	return httpapi.CostManagementOverviewDTO{
		Settings:      settings,
		Upstreams:     upstreams,
		RecentChanges: history,
		CacheGroups:   cacheGroups,
		UpdatedAt:     time.Now().UTC().Format(time.RFC3339),
	}, nil
}

type costCacheAccumulator struct {
	groupID, groupName                     string
	requests24h, requestsToday             int
	cacheHits24h, cacheHitsToday           int
	inputTokens24h, inputTokensToday       int64
	outputTokens24h, outputTokensToday     int64
	creationTokens24h, creationTokensToday int64
	readTokens24h, readTokensToday         int64
	maxRate24h, minRate24h                 float64
	maxRateToday, minRateToday             float64
	rateSamples24h, rateSamplesToday       int
	max24h, maxToday                       int64
	min24h, minToday                       int64
	sumPositive24h, sumPositiveToday       int64
	positiveCount24h, positiveCountToday   int64
	// A rolling day normally spans two partial hours and 23 whole hours.
	hourly [25]httpapi.CostManagementCachePointDTO
}

// cacheHitRate follows Sub2API's prompt-token definition. Output tokens are
// generated tokens and are intentionally excluded from the denominator.
func cacheHitRate(readTokens, inputTokens, creationTokens int64) float64 {
	totalPromptTokens := inputTokens + creationTokens + readTokens
	if totalPromptTokens <= 0 || readTokens <= 0 {
		return 0
	}
	return float64(readTokens) / float64(totalPromptTokens) * 100
}

// costManagementCacheGroups derives the 24-hour and today's cache analytics
// from usage_logs, grouped by project and hour before data reaches the UI.
func (s *AdminStore) costManagementCacheGroups(ctx context.Context) ([]httpapi.CostManagementCacheGroupDTO, error) {
	return s.costManagementCacheGroupsAt(ctx, time.Now())
}

func (s *AdminStore) costManagementCacheGroupsAt(ctx context.Context, now time.Time) ([]httpapi.CostManagementCacheGroupDTO, error) {
	const query = `
SELECT ul.group_id::text, COALESCE(g.name, ul.group_id::text),
       date_trunc('hour', ul.created_at, 'Asia/Shanghai') AS bucket_at,
       COUNT(*)::int,
       COUNT(*) FILTER (WHERE COALESCE(ul.cache_read_tokens, 0) > 0)::int,
       COALESCE(SUM(GREATEST(COALESCE(ul.input_tokens, 0), 0)), 0)::bigint,
       COALESCE(SUM(GREATEST(COALESCE(ul.output_tokens, 0), 0)), 0)::bigint,
       COALESCE(SUM(GREATEST(COALESCE(ul.cache_creation_tokens, 0), 0)), 0)::bigint,
       COALESCE(SUM(GREATEST(COALESCE(ul.cache_read_tokens, 0), 0)), 0)::bigint,
       MAX(NULLIF(GREATEST(COALESCE(ul.cache_read_tokens, 0), 0), 0))::bigint,
       MIN(NULLIF(GREATEST(COALESCE(ul.cache_read_tokens, 0), 0), 0))::bigint
FROM usage_logs ul
LEFT JOIN groups g ON g.id = ul.group_id
WHERE ul.created_at >= $1::timestamptz
  AND ul.created_at < $2::timestamptz
  AND ul.group_id IS NOT NULL
  AND COALESCE(ul.request_type, 0) <> 4
GROUP BY 1, 2, 3
ORDER BY 1, 3`

	location, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		location = time.FixedZone("Asia/Shanghai", 8*60*60)
	}
	nowLocal := now.In(location)
	dayStart := time.Date(nowLocal.Year(), nowLocal.Month(), nowLocal.Day(), 0, 0, 0, 0, location)
	windowStart := nowLocal.Add(-24 * time.Hour)
	firstHour := windowStart.Truncate(time.Hour)
	accumulators := map[string]*costCacheAccumulator{}

	rows, err := s.db.QueryContext(ctx, query, windowStart, now)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var groupID, groupName string
		var bucketAt time.Time
		var requests, cacheHits int
		var inputTokens, outputTokens, creationTokens, readTokens int64
		var maxReadTokens, minReadTokens sql.NullInt64
		if err := rows.Scan(&groupID, &groupName, &bucketAt, &requests, &cacheHits, &inputTokens, &outputTokens, &creationTokens, &readTokens, &maxReadTokens, &minReadTokens); err != nil {
			return nil, err
		}
		acc := accumulators[groupID]
		if acc == nil {
			acc = &costCacheAccumulator{groupID: groupID, groupName: defaultString(groupName, groupID)}
			for i := range acc.hourly {
				acc.hourly[i].At = firstHour.Add(time.Duration(i) * time.Hour).Format(time.RFC3339)
			}
			acc.hourly[0].At = windowStart.Format(time.RFC3339)
			accumulators[groupID] = acc
		}
		localBucket := bucketAt.In(location)
		isToday := !localBucket.Before(dayStart)
		acc.requests24h += requests
		acc.cacheHits24h += cacheHits
		acc.inputTokens24h += inputTokens
		acc.outputTokens24h += outputTokens
		acc.creationTokens24h += creationTokens
		acc.readTokens24h += readTokens
		if isToday {
			acc.requestsToday += requests
			acc.cacheHitsToday += cacheHits
			acc.inputTokensToday += inputTokens
			acc.outputTokensToday += outputTokens
			acc.creationTokensToday += creationTokens
			acc.readTokensToday += readTokens
		}
		promptTokens := inputTokens + creationTokens + readTokens
		rate := cacheHitRate(readTokens, inputTokens, creationTokens)
		if promptTokens > 0 {
			if acc.rateSamples24h == 0 || rate < acc.minRate24h {
				acc.minRate24h = rate
			}
			if acc.rateSamples24h == 0 || rate > acc.maxRate24h {
				acc.maxRate24h = rate
			}
			acc.rateSamples24h++
			if isToday {
				if acc.rateSamplesToday == 0 || rate < acc.minRateToday {
					acc.minRateToday = rate
				}
				if acc.rateSamplesToday == 0 || rate > acc.maxRateToday {
					acc.maxRateToday = rate
				}
				acc.rateSamplesToday++
			}
		}
		if cacheHits > 0 {
			if acc.positiveCount24h == 0 || minReadTokens.Int64 < acc.min24h {
				acc.min24h = minReadTokens.Int64
			}
			if maxReadTokens.Int64 > acc.max24h {
				acc.max24h = maxReadTokens.Int64
			}
			acc.sumPositive24h += readTokens
			acc.positiveCount24h += int64(cacheHits)
			if isToday {
				if acc.positiveCountToday == 0 || minReadTokens.Int64 < acc.minToday {
					acc.minToday = minReadTokens.Int64
				}
				if maxReadTokens.Int64 > acc.maxToday {
					acc.maxToday = maxReadTokens.Int64
				}
				acc.sumPositiveToday += readTokens
				acc.positiveCountToday += int64(cacheHits)
			}
		}
		hourIndex := int(localBucket.Truncate(time.Hour).Sub(firstHour) / time.Hour)
		if hourIndex >= 0 && hourIndex < len(acc.hourly) {
			point := &acc.hourly[hourIndex]
			point.Requests, point.CacheHits = requests, cacheHits
			point.InputTokens, point.OutputTokens = inputTokens, outputTokens
			point.CacheCreationTokens, point.ReadTokens = creationTokens, readTokens
			point.CacheHitRate = rate
			if cacheHits > 0 {
				point.MaxReadTokens, point.MinReadTokens = maxReadTokens.Int64, minReadTokens.Int64
				point.AvgReadTokens = float64(readTokens) / float64(cacheHits)
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	result := make([]httpapi.CostManagementCacheGroupDTO, 0, len(accumulators))
	for _, acc := range accumulators {
		item := httpapi.CostManagementCacheGroupDTO{
			GroupID: acc.groupID, GroupName: acc.groupName,
			Requests24h: acc.requests24h, RequestsToday: acc.requestsToday,
			CacheHits24h: acc.cacheHits24h, CacheHitsToday: acc.cacheHitsToday,
			InputTokens24h: acc.inputTokens24h, InputTokensToday: acc.inputTokensToday,
			OutputTokens24h: acc.outputTokens24h, OutputTokensToday: acc.outputTokensToday,
			CacheCreationTokens24h: acc.creationTokens24h, CacheCreationTokensToday: acc.creationTokensToday,
			ReadTokens24h: acc.readTokens24h, ReadTokensToday: acc.readTokensToday,
			MaxCacheHitRate24h: acc.maxRate24h, MinCacheHitRate24h: acc.minRate24h,
			MaxCacheHitRateToday: acc.maxRateToday, MinCacheHitRateToday: acc.minRateToday,
			MaxReadTokens24h: acc.max24h, MinReadTokens24h: acc.min24h,
			MaxReadTokensToday: acc.maxToday, MinReadTokensToday: acc.minToday,
			Hourly: acc.hourly[:],
		}
		item.CacheHitRate24h = cacheHitRate(acc.readTokens24h, acc.inputTokens24h, acc.creationTokens24h)
		item.CacheHitRateToday = cacheHitRate(acc.readTokensToday, acc.inputTokensToday, acc.creationTokensToday)
		if acc.positiveCount24h > 0 {
			item.AvgReadTokens24h = float64(acc.sumPositive24h) / float64(acc.positiveCount24h)
		}
		if acc.positiveCountToday > 0 {
			item.AvgReadTokensToday = float64(acc.sumPositiveToday) / float64(acc.positiveCountToday)
		}
		result = append(result, item)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].GroupName < result[j].GroupName })
	return result, nil
}

func (s *AdminStore) SaveCostManagementSettings(ctx context.Context, settings httpapi.CostManagementSettingsDTO) error {
	if settings.IntervalMinutes < 0 {
		settings.IntervalMinutes = 0
	}
	if settings.IntervalMinutes > 10080 {
		settings.IntervalMinutes = 10080
	}
	if settings.AlertThresholdPercent <= 0 {
		settings.AlertThresholdPercent = 20
	}
	if settings.AlertThresholdPercent > 1000 {
		settings.AlertThresholdPercent = 1000
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	const query = `
INSERT INTO subpilot_runtime_settings (key, value, updated_at)
VALUES ($1, $2, now())
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now()`
	for _, item := range [][2]string{
		{"upstream_cost_sync_interval_minutes", strconv.Itoa(settings.IntervalMinutes)},
		{"cost_management_alert_enabled", strconv.FormatBool(settings.AlertEnabled)},
		{"cost_management_alert_threshold_percent", strconv.Itoa(settings.AlertThresholdPercent)},
	} {
		if _, err := tx.ExecContext(ctx, query, item[0], item[1]); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *AdminStore) RecordCostSyncSnapshot(ctx context.Context, account httpapi.CostManagementAccountDTO, success bool, notified bool) error {
	account = normalizeCostManagementAccount(account)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	const upsertSnapshot = `
INSERT INTO subpilot_cost_sync_snapshots (
	balance_account_id, balance_account_name, upstream_type, base_url, account_id, account_name, api_key_fingerprint,
	group_id, group_name, normal_multiplier, dedicated_multiplier, effective_multiplier, multiplier_source,
	recharge_multiplier, calculated_cost, previous_cost, current_config_cost, change_percent, status, message,
	locked, last_sync_time, created_at, updated_at
) VALUES (
	$1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22, now(), now()
)
ON CONFLICT (balance_account_id, account_id) DO UPDATE SET
	balance_account_name = EXCLUDED.balance_account_name,
	upstream_type = EXCLUDED.upstream_type,
	base_url = EXCLUDED.base_url,
	account_name = EXCLUDED.account_name,
	api_key_fingerprint = EXCLUDED.api_key_fingerprint,
	group_id = EXCLUDED.group_id,
	group_name = EXCLUDED.group_name,
	normal_multiplier = EXCLUDED.normal_multiplier,
	dedicated_multiplier = EXCLUDED.dedicated_multiplier,
	effective_multiplier = EXCLUDED.effective_multiplier,
	multiplier_source = EXCLUDED.multiplier_source,
	recharge_multiplier = EXCLUDED.recharge_multiplier,
	calculated_cost = EXCLUDED.calculated_cost,
	previous_cost = EXCLUDED.previous_cost,
	current_config_cost = EXCLUDED.current_config_cost,
	change_percent = EXCLUDED.change_percent,
	status = EXCLUDED.status,
	message = EXCLUDED.message,
	locked = EXCLUDED.locked,
	last_sync_time = EXCLUDED.last_sync_time,
	updated_at = now()`
	if _, err := tx.ExecContext(ctx, upsertSnapshot, costManagementAccountArgs(account)...); err != nil {
		return err
	}

	const insertHistory = `
INSERT INTO subpilot_cost_sync_history (
	balance_account_id, balance_account_name, upstream_type, base_url, account_id, account_name, api_key_fingerprint,
	group_id, group_name, normal_multiplier, dedicated_multiplier, effective_multiplier, multiplier_source,
	recharge_multiplier, calculated_cost, previous_cost, current_config_cost, change_percent, status, message,
	locked, success, notified, sync_time, created_at
) VALUES (
	$1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22, $23, $24, now()
)`
	args := append(costManagementHistoryAccountArgs(account), success, notified, account.LastSyncTime)
	if _, err := tx.ExecContext(ctx, insertHistory, args...); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *AdminStore) DeleteCostSyncSnapshot(ctx context.Context, balanceAccountID int64, accountID string) error {
	_, err := s.db.ExecContext(ctx, `
DELETE FROM subpilot_cost_sync_snapshots
WHERE balance_account_id = $1 AND account_id = $2`, balanceAccountID, strings.TrimSpace(accountID))
	return err
}

func (s *AdminStore) ListRecentCostSyncHistory(ctx context.Context, queryDTO httpapi.CostManagementHistoryQueryDTO) ([]httpapi.CostManagementHistoryDTO, error) {
	limit := queryDTO.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	where := []string{"1=1"}
	args := []any{}
	if queryDTO.BalanceAccountID > 0 {
		args = append(args, queryDTO.BalanceAccountID)
		where = append(where, fmt.Sprintf("balance_account_id = $%d", len(args)))
	}
	if strings.TrimSpace(queryDTO.AccountID) != "" {
		args = append(args, strings.TrimSpace(queryDTO.AccountID))
		where = append(where, fmt.Sprintf("account_id = $%d", len(args)))
	}
	args = append(args, limit)
	query := fmt.Sprintf(`
SELECT id, balance_account_id, balance_account_name, upstream_type, base_url, account_id, account_name, api_key_fingerprint,
	group_id, group_name, normal_multiplier, dedicated_multiplier, effective_multiplier, multiplier_source,
	recharge_multiplier, calculated_cost, previous_cost, current_config_cost, change_percent, status, message,
	locked, last_sync_time, success, notified, created_at
FROM (
	SELECT id, balance_account_id, balance_account_name, upstream_type, base_url, account_id, account_name, api_key_fingerprint,
		group_id, group_name, normal_multiplier, dedicated_multiplier, effective_multiplier, multiplier_source,
		recharge_multiplier, calculated_cost, previous_cost, current_config_cost, change_percent, status, message,
		locked, sync_time AS last_sync_time, success, notified, sync_time, created_at
	FROM subpilot_cost_sync_history
	WHERE %s
	ORDER BY created_at DESC, id DESC
	LIMIT $%d
) recent
ORDER BY created_at DESC, id DESC`, strings.Join(where, " AND "), len(args))

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []httpapi.CostManagementHistoryDTO{}
	for rows.Next() {
		item, err := scanCostManagementHistory(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *AdminStore) DailyProfitIncome(ctx context.Context, query httpapi.DailyProfitQueryDTO) (httpapi.DailyProfitIncomeDTO, error) {
	start, end, err := dailyProfitBounds(query)
	if err != nil {
		return httpapi.DailyProfitIncomeDTO{}, err
	}
	income := httpapi.DailyProfitIncomeDTO{
		NewAPI:        httpapi.DailyProfitIncomeSourceDTO{Name: "NewAPI", Status: "unconfigured", Message: "NewAPI 数据库未配置"},
		Sub2APIDirect: httpapi.DailyProfitIncomeSourceDTO{Name: "Sub2API 直连下游"},
	}
	sub2api, err := s.dailyProfitSub2APIIncome(ctx, start, end)
	if err != nil {
		income.Sub2APIDirect = httpapi.DailyProfitIncomeSourceDTO{Name: "Sub2API 直连下游", Status: "error", Message: err.Error()}
	} else {
		income.Sub2APIDirect = sub2api
	}
	if s.newAPIDB != nil {
		newapi, err := s.dailyProfitNewAPIIncome(ctx, start, end)
		if err != nil {
			income.NewAPI = httpapi.DailyProfitIncomeSourceDTO{Name: "NewAPI", Status: "error", Message: err.Error()}
		} else {
			income.NewAPI = newapi
		}
	}
	return income, nil
}

func (s *AdminStore) dailyProfitSub2APIIncome(ctx context.Context, start, end time.Time) (httpapi.DailyProfitIncomeSourceDTO, error) {
	const query = `
SELECT
	COUNT(*),
	COALESCE(SUM(ul.actual_cost), 0),
	COALESCE(SUM(
		COALESCE(ul.input_tokens, 0) +
		COALESCE(ul.output_tokens, 0) +
		COALESCE(ul.cache_creation_tokens, 0) +
		COALESCE(ul.cache_read_tokens, 0) +
		COALESCE(ul.cache_creation_5m_tokens, 0) +
		COALESCE(ul.cache_creation_1h_tokens, 0) +
		COALESCE(ul.image_output_tokens, 0)
	), 0)
FROM usage_logs ul
JOIN users u ON u.id = ul.user_id
WHERE ul.created_at >= $1
	AND ul.created_at < $2
	AND COALESCE(u.email, '') <> 'admin@sub2api.local'`
	source := httpapi.DailyProfitIncomeSourceDTO{Name: "Sub2API 直连下游", Status: "ok"}
	if err := s.db.QueryRowContext(ctx, query, start, end).Scan(&source.Requests, &source.Amount, &source.Tokens); err != nil {
		return httpapi.DailyProfitIncomeSourceDTO{}, err
	}
	source.Amount = round4(source.Amount)
	return source, nil
}

func (s *AdminStore) dailyProfitNewAPIIncome(ctx context.Context, start, end time.Time) (httpapi.DailyProfitIncomeSourceDTO, error) {
	const query = `
SELECT
	COUNT(*),
	COALESCE(SUM(quota), 0),
	COALESCE(SUM(COALESCE(prompt_tokens, 0) + COALESCE(completion_tokens, 0)), 0)
FROM logs
WHERE type = 2
	AND created_at >= $1
	AND created_at < $2`
	source := httpapi.DailyProfitIncomeSourceDTO{Name: "NewAPI", Status: "ok"}
	var quota float64
	if err := s.newAPIDB.QueryRowContext(ctx, query, start.Unix(), end.Unix()).Scan(&source.Requests, &quota, &source.Tokens); err != nil {
		return httpapi.DailyProfitIncomeSourceDTO{}, err
	}
	source.Amount = round4(quota / s.newAPIQuotaPerUnit)
	return source, nil
}

func dailyProfitBounds(query httpapi.DailyProfitQueryDTO) (time.Time, time.Time, error) {
	timezone := strings.TrimSpace(query.Timezone)
	if timezone == "" {
		timezone = "Asia/Shanghai"
	}
	location, err := time.LoadLocation(timezone)
	if err != nil {
		if timezone != "Asia/Shanghai" {
			return time.Time{}, time.Time{}, err
		}
		location = time.FixedZone(timezone, 8*60*60)
	}
	date := strings.TrimSpace(query.Date)
	if date == "" {
		date = time.Now().In(location).Format(time.DateOnly)
	}
	day, err := time.ParseInLocation(time.DateOnly, date, location)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	start := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, location)
	return start, start.AddDate(0, 0, 1), nil
}

func notificationConfigSettings(config httpapi.NotificationConfigDTO) [][2]string {
	config.BarkServerURL = strings.TrimRight(strings.TrimSpace(config.BarkServerURL), "/")
	config.BarkDeviceKey = strings.TrimSpace(config.BarkDeviceKey)
	config.BarkGroup = strings.TrimSpace(config.BarkGroup)
	config.DingTalkWebhook = strings.TrimSpace(config.DingTalkWebhook)
	config.DingTalkSecret = strings.TrimSpace(config.DingTalkSecret)
	config.SMTPHost = strings.TrimSpace(config.SMTPHost)
	config.SMTPUsername = strings.TrimSpace(config.SMTPUsername)
	config.SMTPPassword = strings.TrimSpace(config.SMTPPassword)
	config.EmailFrom = strings.TrimSpace(config.EmailFrom)
	config.EmailRecipients = strings.TrimSpace(config.EmailRecipients)
	return [][2]string{
		{"notification_bark_enabled", strconv.FormatBool(config.BarkEnabled)},
		{"notification_bark_server_url", config.BarkServerURL},
		{"notification_bark_device_key", config.BarkDeviceKey},
		{"notification_bark_group", config.BarkGroup},
		{"notification_dingtalk_enabled", strconv.FormatBool(config.DingTalkEnabled)},
		{"notification_dingtalk_webhook", config.DingTalkWebhook},
		{"notification_dingtalk_secret", config.DingTalkSecret},
		{"notification_email_enabled", strconv.FormatBool(config.EmailEnabled)},
		{"notification_smtp_host", config.SMTPHost},
		{"notification_smtp_port", strconv.Itoa(config.SMTPPort)},
		{"notification_smtp_tls_mode", config.SMTPTLSMode},
		{"notification_smtp_username", config.SMTPUsername},
		{"notification_smtp_password", config.SMTPPassword},
		{"notification_email_from", config.EmailFrom},
		{"notification_email_recipients", config.EmailRecipients},
		{"notification_last_test_time", strconv.FormatInt(config.LastTestTime, 10)},
		{"notification_last_test_succeeded", strconv.FormatBool(config.LastTestSucceeded)},
		{"notification_last_test_message", strings.TrimSpace(config.LastTestMessage)},
	}
}

func notificationConfigFromSettings(values map[string]string) httpapi.NotificationConfigDTO {
	return httpapi.NotificationConfigDTO{
		BarkEnabled:       boolSetting(values["notification_bark_enabled"]),
		BarkServerURL:     strings.TrimRight(strings.TrimSpace(defaultString(values["notification_bark_server_url"], "https://api.day.app")), "/"),
		BarkDeviceKey:     strings.TrimSpace(values["notification_bark_device_key"]),
		BarkGroup:         strings.TrimSpace(defaultString(values["notification_bark_group"], "SubPilot")),
		DingTalkEnabled:   boolSetting(values["notification_dingtalk_enabled"]),
		DingTalkWebhook:   strings.TrimSpace(values["notification_dingtalk_webhook"]),
		DingTalkSecret:    strings.TrimSpace(values["notification_dingtalk_secret"]),
		EmailEnabled:      boolSetting(values["notification_email_enabled"]),
		SMTPHost:          strings.TrimSpace(values["notification_smtp_host"]),
		SMTPPort:          defaultPositive(int(int64Setting(values["notification_smtp_port"])), 587),
		SMTPTLSMode:       strings.TrimSpace(defaultString(values["notification_smtp_tls_mode"], "starttls")),
		SMTPUsername:      strings.TrimSpace(values["notification_smtp_username"]),
		SMTPPassword:      strings.TrimSpace(values["notification_smtp_password"]),
		EmailFrom:         strings.TrimSpace(values["notification_email_from"]),
		EmailRecipients:   strings.TrimSpace(values["notification_email_recipients"]),
		LastTestTime:      int64Setting(values["notification_last_test_time"]),
		LastTestSucceeded: boolSetting(values["notification_last_test_succeeded"]),
		LastTestMessage:   strings.TrimSpace(values["notification_last_test_message"]),
	}
}

func boolSetting(value string) bool {
	parsed, err := strconv.ParseBool(strings.TrimSpace(value))
	return err == nil && parsed
}

func int64Setting(value string) int64 {
	parsed, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
	if err != nil || parsed < 0 {
		return 0
	}
	return parsed
}

type channelBalanceScanner interface {
	Scan(dest ...any) error
}

type costManagementScanner interface {
	Scan(dest ...any) error
}

func scanCostManagementAccount(row costManagementScanner) (httpapi.CostManagementAccountDTO, error) {
	var account httpapi.CostManagementAccountDTO
	var normal sql.NullFloat64
	var dedicated sql.NullFloat64
	if err := row.Scan(
		&account.BalanceAccountID,
		&account.BalanceAccountName,
		&account.UpstreamType,
		&account.BaseURL,
		&account.AccountID,
		&account.AccountName,
		&account.APIKeyFingerprint,
		&account.GroupID,
		&account.GroupName,
		&normal,
		&dedicated,
		&account.EffectiveMultiplier,
		&account.MultiplierSource,
		&account.RechargeMultiplier,
		&account.CalculatedCost,
		&account.PreviousCost,
		&account.CurrentConfigCost,
		&account.ChangePercent,
		&account.Status,
		&account.Message,
		&account.Locked,
		&account.LastSyncTime,
	); err != nil {
		return httpapi.CostManagementAccountDTO{}, err
	}
	if normal.Valid {
		account.NormalMultiplier = &normal.Float64
	}
	if dedicated.Valid {
		account.DedicatedMultiplier = &dedicated.Float64
	}
	return normalizeCostManagementAccount(account), nil
}

func scanCostManagementHistory(row costManagementScanner) (httpapi.CostManagementHistoryDTO, error) {
	var item httpapi.CostManagementHistoryDTO
	var normal sql.NullFloat64
	var dedicated sql.NullFloat64
	var createdAt time.Time
	if err := row.Scan(
		&item.ID,
		&item.BalanceAccountID,
		&item.BalanceAccountName,
		&item.UpstreamType,
		&item.BaseURL,
		&item.AccountID,
		&item.AccountName,
		&item.APIKeyFingerprint,
		&item.GroupID,
		&item.GroupName,
		&normal,
		&dedicated,
		&item.EffectiveMultiplier,
		&item.MultiplierSource,
		&item.RechargeMultiplier,
		&item.CalculatedCost,
		&item.PreviousCost,
		&item.CurrentConfigCost,
		&item.ChangePercent,
		&item.Status,
		&item.Message,
		&item.Locked,
		&item.SyncTime,
		&item.Success,
		&item.Notified,
		&createdAt,
	); err != nil {
		return httpapi.CostManagementHistoryDTO{}, err
	}
	if normal.Valid {
		item.NormalMultiplier = &normal.Float64
	}
	if dedicated.Valid {
		item.DedicatedMultiplier = &dedicated.Float64
	}
	item.CreatedAt = createdAt.UTC().Format(time.RFC3339)
	item = normalizeCostManagementHistory(item)
	return item, nil
}

func normalizeCostManagementAccount(account httpapi.CostManagementAccountDTO) httpapi.CostManagementAccountDTO {
	account.BalanceAccountName = strings.TrimSpace(account.BalanceAccountName)
	account.UpstreamType = strings.TrimSpace(strings.ToLower(account.UpstreamType))
	account.BaseURL = strings.TrimRight(strings.TrimSpace(account.BaseURL), "/")
	account.AccountID = strings.TrimSpace(account.AccountID)
	account.AccountName = strings.TrimSpace(account.AccountName)
	account.APIKeyFingerprint = strings.TrimSpace(account.APIKeyFingerprint)
	account.GroupID = strings.TrimSpace(account.GroupID)
	account.GroupName = strings.TrimSpace(account.GroupName)
	account.MultiplierSource = strings.TrimSpace(strings.ToLower(account.MultiplierSource))
	if account.MultiplierSource == "" {
		account.MultiplierSource = "unknown"
	}
	account.Status = strings.TrimSpace(strings.ToLower(account.Status))
	if account.Status == "" {
		account.Status = "unknown"
	}
	account.Message = strings.TrimSpace(account.Message)
	if account.RechargeMultiplier <= 0 {
		account.RechargeMultiplier = 1
	}
	return account
}

func normalizeCostManagementHistory(item httpapi.CostManagementHistoryDTO) httpapi.CostManagementHistoryDTO {
	account := normalizeCostManagementAccount(httpapi.CostManagementAccountDTO{
		BalanceAccountID:    item.BalanceAccountID,
		BalanceAccountName:  item.BalanceAccountName,
		UpstreamType:        item.UpstreamType,
		BaseURL:             item.BaseURL,
		AccountID:           item.AccountID,
		AccountName:         item.AccountName,
		APIKeyFingerprint:   item.APIKeyFingerprint,
		GroupID:             item.GroupID,
		GroupName:           item.GroupName,
		NormalMultiplier:    item.NormalMultiplier,
		DedicatedMultiplier: item.DedicatedMultiplier,
		EffectiveMultiplier: item.EffectiveMultiplier,
		MultiplierSource:    item.MultiplierSource,
		RechargeMultiplier:  item.RechargeMultiplier,
		CalculatedCost:      item.CalculatedCost,
		PreviousCost:        item.PreviousCost,
		CurrentConfigCost:   item.CurrentConfigCost,
		ChangePercent:       item.ChangePercent,
		Status:              item.Status,
		Message:             item.Message,
		Locked:              item.Locked,
		LastSyncTime:        item.SyncTime,
	})
	item.BalanceAccountName = account.BalanceAccountName
	item.UpstreamType = account.UpstreamType
	item.BaseURL = account.BaseURL
	item.AccountID = account.AccountID
	item.AccountName = account.AccountName
	item.APIKeyFingerprint = account.APIKeyFingerprint
	item.GroupID = account.GroupID
	item.GroupName = account.GroupName
	item.NormalMultiplier = account.NormalMultiplier
	item.DedicatedMultiplier = account.DedicatedMultiplier
	item.MultiplierSource = account.MultiplierSource
	item.Status = account.Status
	item.Message = account.Message
	item.RechargeMultiplier = account.RechargeMultiplier
	return item
}

func costManagementAccountArgs(account httpapi.CostManagementAccountDTO) []any {
	account = normalizeCostManagementAccount(account)
	return []any{
		account.BalanceAccountID,
		account.BalanceAccountName,
		account.UpstreamType,
		account.BaseURL,
		account.AccountID,
		account.AccountName,
		account.APIKeyFingerprint,
		account.GroupID,
		account.GroupName,
		nullableFloat(account.NormalMultiplier),
		nullableFloat(account.DedicatedMultiplier),
		account.EffectiveMultiplier,
		account.MultiplierSource,
		account.RechargeMultiplier,
		account.CalculatedCost,
		account.PreviousCost,
		account.CurrentConfigCost,
		account.ChangePercent,
		account.Status,
		account.Message,
		account.Locked,
		account.LastSyncTime,
	}
}

func costManagementHistoryAccountArgs(account httpapi.CostManagementAccountDTO) []any {
	args := costManagementAccountArgs(account)
	return args[:len(args)-1]
}

func nullableFloat(value *float64) any {
	if value == nil {
		return nil
	}
	return *value
}

func normalizeStoredBaseURL(value string) string {
	return strings.TrimRight(strings.TrimSpace(strings.ToLower(value)), "/")
}

func latestCostManagementSync(accounts []httpapi.CostManagementAccountDTO) int64 {
	var latest int64
	for _, account := range accounts {
		if account.LastSyncTime > latest {
			latest = account.LastSyncTime
		}
	}
	return latest
}

const channelBalanceAccountSelectColumns = `
id, name, type, base_url, recharge_url, key, upstream_user_id, enabled, balance, unit, balance_updated_time,
threshold, alert_enabled, alert_cooldown_hours, last_alert_time, contact_channel, contact_info, remark,
billing_identity, sub2api_email, sub2api_password, recharge_multiplier, cost_sync_enabled, cost_sync_locked,
cost_sync_last_time, cost_sync_last_success, cost_sync_last_message, balance_exchange_rate, created_at, updated_at`

func queryChannelBalanceAccount(ctx context.Context, db *sql.DB, query string, args ...any) (httpapi.ChannelBalanceAccountDTO, error) {
	return scanChannelBalanceAccount(db.QueryRowContext(ctx, query, args...))
}

func scanChannelBalanceAccount(row channelBalanceScanner) (httpapi.ChannelBalanceAccountDTO, error) {
	var account httpapi.ChannelBalanceAccountDTO
	var createdAt time.Time
	var updatedAt time.Time
	if err := row.Scan(
		&account.ID,
		&account.Name,
		&account.Type,
		&account.BaseURL,
		&account.RechargeURL,
		&account.Key,
		&account.UpstreamUserID,
		&account.Enabled,
		&account.Balance,
		&account.Unit,
		&account.BalanceUpdatedTime,
		&account.Threshold,
		&account.AlertEnabled,
		&account.AlertCooldownHours,
		&account.LastAlertTime,
		&account.ContactChannel,
		&account.ContactInfo,
		&account.Remark,
		&account.BillingIdentity,
		&account.Sub2APIEmail,
		&account.Sub2APIPassword,
		&account.RechargeMultiplier,
		&account.CostSyncEnabled,
		&account.CostSyncLocked,
		&account.CostSyncLastTime,
		&account.CostSyncLastSuccess,
		&account.CostSyncLastMessage,
		&account.BalanceExchangeRate,
		&createdAt,
		&updatedAt,
	); err != nil {
		return httpapi.ChannelBalanceAccountDTO{}, err
	}
	account.CreatedAt = createdAt.UTC().Format(time.RFC3339)
	account.UpdatedAt = updatedAt.UTC().Format(time.RFC3339)
	return account, nil
}

func sanitizeBalanceAccount(account httpapi.ChannelBalanceAccountDTO) httpapi.ChannelBalanceAccountDTO {
	account.HasKey = strings.TrimSpace(account.Key) != ""
	account.Key = ""
	account.HasSub2APIPassword = strings.TrimSpace(account.Sub2APIPassword) != ""
	account.Sub2APIPassword = ""
	if account.Unit == "" {
		account.Unit = "USD"
	}
	if account.RechargeMultiplier <= 0 {
		account.RechargeMultiplier = 1
	}
	if account.BalanceExchangeRate <= 0 {
		account.BalanceExchangeRate = 1
	}
	account.ConvertedBalance = httpapi.ConvertedChannelBalance(account.Balance, account.BalanceExchangeRate)
	if account.AlertCooldownHours <= 0 {
		account.AlertCooldownHours = 24
	}
	account.LowBalance = account.Enabled && account.Threshold > 0 && account.ConvertedBalance < account.Threshold
	return account
}

func normalizeBalanceAccountForStore(account httpapi.ChannelBalanceAccountDTO) httpapi.ChannelBalanceAccountDTO {
	account.Name = strings.TrimSpace(account.Name)
	account.Type = strings.ToLower(strings.TrimSpace(account.Type))
	account.BaseURL = strings.TrimRight(strings.TrimSpace(account.BaseURL), "/")
	account.RechargeURL = strings.TrimSpace(account.RechargeURL)
	account.Key = strings.TrimSpace(account.Key)
	account.BillingIdentity = strings.TrimSpace(account.BillingIdentity)
	account.Sub2APIEmail = strings.TrimSpace(account.Sub2APIEmail)
	account.Sub2APIPassword = strings.TrimSpace(account.Sub2APIPassword)
	if account.RechargeMultiplier <= 0 {
		account.RechargeMultiplier = 1
	}
	if account.BalanceExchangeRate <= 0 {
		account.BalanceExchangeRate = 1
	}
	account.ContactChannel = strings.ToLower(strings.TrimSpace(account.ContactChannel))
	if account.ContactChannel != "wechat" && account.ContactChannel != "qq" && account.ContactChannel != "telegram" {
		account.ContactChannel = ""
	}
	account.ContactInfo = strings.TrimSpace(account.ContactInfo)
	account.Remark = strings.TrimSpace(account.Remark)
	if account.AlertCooldownHours <= 0 {
		account.AlertCooldownHours = 24
	}
	if account.Unit == "" {
		account.Unit = "USD"
	}
	return account
}

func (s *EventSink) lookupUsageLogOfficialUSDUsed(ctx context.Context, requestID, accountID string) float64 {
	if requestID == "" || accountID == "" {
		return 0
	}
	queryCtx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()

	const query = `
SELECT COALESCE(COALESCE(ul.total_cost, 0)::float8, 0)::float8 AS official_usd_used
FROM usage_logs ul
WHERE ul.request_id = $1
	AND ul.account_id::text = $2
	AND ul.total_cost > 0
ORDER BY ul.created_at DESC
LIMIT 1`
	var officialUSDUsed float64
	if err := s.db.QueryRowContext(queryCtx, query, requestID, accountID).Scan(&officialUSDUsed); err != nil {
		return 0
	}
	return officialUSDUsed
}

func placeholders(count, start int) string {
	values := make([]string, count)
	for i := range values {
		values[i] = fmt.Sprintf("$%d", start+i)
	}
	return strings.Join(values, ", ")
}
