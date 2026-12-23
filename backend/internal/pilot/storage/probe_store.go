package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pilot/probe"
)

type ProbeStore struct {
	db               *sql.DB
	defaultInterval  time.Duration
	observationsOnly bool
}

// ObservationsOnly keeps probe logs without re-enabling a gateway account.
// Configure once during engine initialization, before starting any workers.
func (s *ProbeStore) ObservationsOnly() { s.observationsOnly = true }

func NewProbeStore(db *sql.DB, defaultInterval time.Duration) *ProbeStore {
	if defaultInterval <= 0 {
		defaultInterval = 15 * time.Minute
	}
	return &ProbeStore{db: db, defaultInterval: defaultInterval}
}

func (s *ProbeStore) ProbeGroups(ctx context.Context) ([]probe.GroupConfig, error) {
	const query = `
SELECT
	g.id::text AS group_id,
	COALESCE(cfg.probe_interval_seconds, 0) AS probe_interval_seconds
FROM groups g
LEFT JOIN subpilot_group_configs cfg ON cfg.group_id = g.id::text
WHERE COALESCE(cfg.enabled, true) = true
ORDER BY g.id::text`
	rows, err := s.db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var groups []probe.GroupConfig
	for rows.Next() {
		var group probe.GroupConfig
		var intervalSeconds int64
		if err := rows.Scan(&group.ID, &intervalSeconds); err != nil {
			return nil, err
		}
		group.ProbeInterval = secondsOrDefault(intervalSeconds, s.defaultInterval)
		groups = append(groups, group)
	}
	return groups, rows.Err()
}

func (s *ProbeStore) AccountsForGroup(ctx context.Context, groupID string) ([]probe.Account, error) {
	const query = `
SELECT
	a.id::text,
	COALESCE(a.platform, ''),
	COALESCE(a.type, ''),
	COALESCE(a.status, ''),
	COALESCE(a.schedulable, true),
	COALESCE(a.credentials::text, ''),
	COALESCE(cfg.probe_interval_seconds, 0),
	cfg.probe_model,
	COALESCE(cfg.probe_prompt, ''),
	COALESCE(cfg.probe_as_claude_code, false),
	cfg.suspended_until_ms,
	last_probe.started_at
FROM accounts a
JOIN account_groups ag ON ag.account_id = a.id
LEFT JOIN subpilot_channel_configs cfg ON cfg.account_id = a.id::text
LEFT JOIN LATERAL (
	SELECT pr.started_at
	FROM subpilot_probe_runs pr
	WHERE pr.account_id = a.id::text
		AND (pr.group_id::text = $1 OR pr.group_id IS NULL)
	ORDER BY pr.started_at DESC
	LIMIT 1
) last_probe ON true
WHERE ag.group_id::text = $1
	AND COALESCE(cfg.enabled, true) = true
ORDER BY a.priority DESC, a.id ASC`
	rows, err := s.db.QueryContext(ctx, query, groupID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var accounts []probe.Account
	for rows.Next() {
		var (
			account           probe.Account
			platform          string
			status            string
			schedulable       bool
			credentialsText   string
			intervalSeconds   int64
			probeModel        sql.NullString
			probePrompt       string
			probeAsClaudeCode bool
			suspendedUntilMS  sql.NullInt64
			lastProbedAt      sql.NullTime
		)
		if err := rows.Scan(
			&account.ID,
			&platform,
			&account.AccountType,
			&status,
			&schedulable,
			&credentialsText,
			&intervalSeconds,
			&probeModel,
			&probePrompt,
			&probeAsClaudeCode,
			&suspendedUntilMS,
			&lastProbedAt,
		); err != nil {
			return nil, err
		}
		if !probeAccountEligible(status, schedulable) {
			continue
		}
		// 配额耗尽挂起中的账号不探测（详见 ProbeAccounts 内同款说明）。
		if suspendedUntilMS.Valid && suspendedUntilMS.Int64 > time.Now().UnixMilli() {
			continue
		}
		account.GroupIDs = []string{groupID}
		setProbeCredentials(&account, platform, credentialsText)
		account.ProbePrompt = probePrompt
		account.ProbeAsClaudeCode = probeAsClaudeCode
		if probeModel.Valid {
			account.ProbeModelOverride = probeModel.String
		}
		account.ProbeInterval = secondsOrDefault(intervalSeconds, 0)
		if lastProbedAt.Valid {
			account.LastProbedAt = lastProbedAt.Time
		}
		accounts = append(accounts, account)
	}
	return accounts, rows.Err()
}

func (s *ProbeStore) ProbeAccounts(ctx context.Context) ([]probe.Account, error) {
	const query = `
SELECT
	a.id::text,
	COALESCE(a.platform, ''),
	COALESCE(a.type, ''),
	COALESCE(a.status, ''),
	COALESCE(a.schedulable, true),
	COALESCE(a.credentials::text, ''),
	-- 共享账号只探测一次。账号未设周期时，按启用组中最短的显式周期执行。
	COALESCE(NULLIF(cfg.probe_interval_seconds, 0),
		MIN(gc.probe_interval_seconds) FILTER (WHERE gc.probe_interval_seconds > 0), 0),
	cfg.probe_model,
	COALESCE(cfg.probe_prompt, ''),
	COALESCE(cfg.probe_as_claude_code, false),
	cfg.suspended_until_ms,
	last_probe.started_at,
	COALESCE(failed_probes.failures, 0),
	COALESCE(request_failure.failed, false),
	string_agg(DISTINCT ag.group_id::text, ',' ORDER BY ag.group_id::text) AS group_ids
FROM accounts a
JOIN account_groups ag ON ag.account_id = a.id
LEFT JOIN subpilot_group_configs gc ON gc.group_id = ag.group_id::text
LEFT JOIN subpilot_channel_configs cfg ON cfg.account_id = a.id::text
LEFT JOIN LATERAL (
	SELECT pr.started_at
	FROM subpilot_probe_runs pr
	WHERE pr.account_id = a.id::text
	ORDER BY pr.started_at DESC
	LIMIT 1
) last_probe ON true
-- 自上次成功探测以来连续失败的探测次数：账号被隔离后只有成功的探测能把它放回
-- 候选池，所以这个次数决定加速重探的退避档位。
LEFT JOIN LATERAL (
	-- 同一次物理探测按分组各存一行，started_at 取自同一个 Result.ProbedAt。
	SELECT COUNT(DISTINCT pr_failed.started_at)::int AS failures
	FROM subpilot_probe_runs pr_failed
	WHERE pr_failed.account_id = a.id::text
		AND lower(COALESCE(pr_failed.status, '')) NOT IN ('success', 'ok', 'healthy')
		AND pr_failed.started_at > COALESCE((
			SELECT MAX(pr_ok.started_at)
			FROM subpilot_probe_runs pr_ok
			WHERE pr_ok.account_id = a.id::text
				AND lower(COALESCE(pr_ok.status, '')) IN ('success', 'ok', 'healthy')
		), '-infinity'::timestamptz)
) failed_probes ON true
-- 最近一次成功探测之后又出现了真实请求失败：这类账号同样已被移出正常轮转，
-- 但它们的探测结果是成功的，只有缩短探测间隔才能尽快确认它是否真的恢复。
LEFT JOIN LATERAL (
	SELECT EXISTS (
		SELECT 1
		FROM subpilot_events e
		WHERE e.account_id = a.id::text
			AND e.event_type = 'failure'
			AND COALESCE(e.error_type, '') NOT IN ('model_error', 'client_error', 'client_canceled')
			AND COALESCE(e.status_code, 0) NOT IN (400, 404, 413, 422)
			AND e.created_at >= now() - interval '30 minutes'
			AND e.created_at > COALESCE(last_probe.started_at, '-infinity'::timestamptz)
	) AS failed
) request_failure ON true
WHERE COALESCE(gc.enabled, true) = true
	AND COALESCE(cfg.enabled, true) = true
GROUP BY a.id, a.platform, a.type, a.status, a.schedulable, a.credentials, cfg.probe_interval_seconds, cfg.probe_model, cfg.probe_prompt, cfg.probe_as_claude_code, cfg.suspended_until_ms, last_probe.started_at, failed_probes.failures, request_failure.failed
ORDER BY a.priority DESC, a.id ASC`
	rows, err := s.db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var accounts []probe.Account
	for rows.Next() {
		var (
			account           probe.Account
			platform          string
			status            string
			schedulable       bool
			credentialsText   string
			intervalSeconds   int64
			probeModel        sql.NullString
			probePrompt       string
			probeAsClaudeCode bool
			suspendedUntilMS  sql.NullInt64
			lastProbedAt      sql.NullTime
			probeFailures     int
			requestFailed     bool
			groupIDs          sql.NullString
		)
		if err := rows.Scan(
			&account.ID,
			&platform,
			&account.AccountType,
			&status,
			&schedulable,
			&credentialsText,
			&intervalSeconds,
			&probeModel,
			&probePrompt,
			&probeAsClaudeCode,
			&suspendedUntilMS,
			&lastProbedAt,
			&probeFailures,
			&requestFailed,
			&groupIDs,
		); err != nil {
			return nil, err
		}
		if !probeAccountEligible(status, schedulable) {
			continue
		}
		// 配额耗尽挂起中的账号不探测：余额不足的账号探一次必然 403，白烧一次上游
		// 往返，还会把失败灌进同组健康统计、拖累同组好号的真实请求判定。挂起到期
		// （次日零点）后自然恢复探测。
		if suspendedUntilMS.Valid && suspendedUntilMS.Int64 > time.Now().UnixMilli() {
			continue
		}
		account.GroupIDs = splitGroupIDs(groupIDs.String)
		setProbeCredentials(&account, platform, credentialsText)
		account.ProbePrompt = probePrompt
		account.ProbeAsClaudeCode = probeAsClaudeCode
		if probeModel.Valid {
			account.ProbeModelOverride = probeModel.String
		}
		account.ProbeInterval = secondsOrDefault(intervalSeconds, 0)
		if lastProbedAt.Valid {
			account.LastProbedAt = lastProbedAt.Time
		}
		account.ProbeFailureStreak = probeFailures
		// 探测失败或「成功探测之后又真实失败」都说明该账号的最近一次观测结果是
		// 失败，调度侧会把它移出正常轮转，只有成功的探测能把它放回来。
		account.RecoveryNeeded = probeFailures > 0 || requestFailed
		accounts = append(accounts, account)
	}
	return accounts, rows.Err()
}

func (s *ProbeStore) RecordProbeResult(ctx context.Context, result probe.Result) error {
	status := "failure"
	if result.Success {
		status = "success"
	}
	startedAt := result.ProbedAt
	if startedAt.IsZero() {
		startedAt = time.Now()
	}
	finishedAt := startedAt.Add(result.Latency)
	latencyMS := result.Latency.Milliseconds()
	payload, err := json.Marshal(map[string]any{
		"platform":      result.Platform,
		"model":         result.Model,
		"error_message": result.ErrorMessage,
		"cooldown":      result.Cooldown,
	})
	if err != nil {
		return err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	const runQuery = `
INSERT INTO subpilot_probe_runs (
	account_id, group_id, probe_type, status, status_code, error_type, latency_ms, payload, started_at, finished_at
) VALUES ($1, NULLIF($2, ''), $3, $4, NULLIF($5, 0), NULLIF($6, ''), NULLIF($7, 0), $8::jsonb, $9, $10)`
	if _, err := tx.ExecContext(ctx,
		runQuery,
		result.AccountID,
		result.GroupID,
		"scheduled",
		status,
		result.StatusCode,
		string(result.ErrorType),
		latencyMS,
		string(payload),
		startedAt,
		finishedAt,
	); err != nil {
		return err
	}

	const eventQuery = `
INSERT INTO subpilot_events (
	request_id, group_id, account_id, event_type, status_code, error_type, duration_ms, payload, created_at
) VALUES ($1, $2, NULLIF($3, ''), 'probe', NULLIF($4, 0), NULLIF($5, ''), NULLIF($6, 0), $7::jsonb, $8)`
	if _, err := tx.ExecContext(ctx,
		eventQuery,
		probeRequestID(result, startedAt),
		result.GroupID,
		result.AccountID,
		result.StatusCode,
		string(result.ErrorType),
		latencyMS,
		string(payload),
		startedAt,
	); err != nil {
		return err
	}
	if result.Success && !s.observationsOnly {
		const recoverQuery = `
WITH recovered AS (
	UPDATE accounts
	SET status = 'active',
		schedulable = true,
		error_message = ''
	WHERE id::text = $1
		AND LOWER(COALESCE(status, '')) = 'error'
		AND COALESCE(schedulable, true) = false
	RETURNING id
)
INSERT INTO scheduler_outbox (event_type, account_id, group_id, payload)
SELECT 'account_changed', id, NULL, NULL
FROM recovered`
		if _, err := tx.ExecContext(ctx, recoverQuery, result.AccountID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

type probeCredentials struct {
	LegacyEndpoint bool
	APIProtocol    string
	APIKey         string
	BaseURL        string
	Models         []string
	// IsOAuth 表示该账号是 OAuth/ChatGPT 类型（用 access_token/refresh_token 而非 api_key）。
	// OAuth 账号必须委托给 Sub2API 探测，SubPilot 不能直接用 access_token 打上游。
	IsOAuth bool
}

func parseProbeCredentials(raw string) probeCredentials {
	if strings.TrimSpace(raw) == "" {
		return probeCredentials{}
	}
	var data map[string]any
	if err := json.Unmarshal([]byte(raw), &data); err != nil {
		return probeCredentials{}
	}
	// 只认 api_key/key 为可直接用的 API key；access_token/refresh_token 是 OAuth 凭据，
	// 不能由 SubPilot 直接打上游（缺 token 刷新逻辑），必须委托 Sub2API。
	apiKey := firstString(data, "api_key", "key")
	hasOAuthToken := firstString(data, "access_token", "refresh_token", "session_token", "id_token") != ""
	base := firstString(data, "base_url")
	legacy := base == ""
	if legacy {
		base = firstString(data, "baseURL", "url", "endpoint")
	}
	return probeCredentials{
		LegacyEndpoint: legacy && base != "",
		APIProtocol:    firstString(data, "api_protocol"),
		APIKey:         apiKey,
		BaseURL:        base,
		Models:         stringList(data, "models", "available_models", "model"),
		// 有 OAuth token 且没有标准 api_key → OAuth 类型，委托探测。
		IsOAuth: hasOAuthToken && apiKey == "",
	}
}

func firstString(data map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, ok := data[key]; ok {
			if text, ok := value.(string); ok {
				if trimmed := strings.TrimSpace(text); trimmed != "" {
					return trimmed
				}
			}
		}
	}
	return ""
}

func stringList(data map[string]any, keys ...string) []string {
	for _, key := range keys {
		value, ok := data[key]
		if !ok {
			continue
		}
		switch typed := value.(type) {
		case []any:
			out := make([]string, 0, len(typed))
			for _, entry := range typed {
				if text, ok := entry.(string); ok && strings.TrimSpace(text) != "" {
					out = append(out, strings.TrimSpace(text))
				}
			}
			return out
		case []string:
			return typed
		case string:
			if strings.TrimSpace(typed) == "" {
				return nil
			}
			parts := strings.Split(typed, ",")
			out := make([]string, 0, len(parts))
			for _, part := range parts {
				if text := strings.TrimSpace(part); text != "" {
					out = append(out, text)
				}
			}
			return out
		}
	}
	return nil
}

func splitGroupIDs(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if text := strings.TrimSpace(part); text != "" {
			out = append(out, text)
		}
	}
	return out
}

func setProbeCredentials(account *probe.Account, platform, raw string) {
	credentials := parseProbeCredentials(raw)
	account.RawPlatform = normalizeRawPlatform(platform)
	account.Platform = probePlatform(platform)
	if domain.IsCNProviderPlatform(account.RawPlatform) {
		account.APIProtocol = credentials.APIProtocol
		if account.APIProtocol == domain.APIProtocolAnthropic {
			account.Platform = probe.PlatformAnthropic
		}
	}
	account.LegacyEndpoint = credentials.LegacyEndpoint
	account.BaseURL = credentials.BaseURL
	if account.BaseURL == "" && (account.AccountType == domain.AccountTypeAPIKey || account.AccountType == "") {
		// 协议兼容不代表密钥可以交给相同厂商。只允许真实平台使用官方默认地址。
		account.BaseURL = defaultProbeBaseURL(probe.Platform(account.RawPlatform))
	}
	account.APIKey = credentials.APIKey
	account.IsOAuth = credentials.IsOAuth || account.AccountType == domain.AccountTypeOAuth
	account.AvailableModels = credentials.Models
}

func probePlatform(platform string) probe.Platform {
	switch normalizeRawPlatform(platform) {
	case "":
		return ""
	case "anthropic", "claude":
		return probe.PlatformAnthropic
	default:
		return probe.PlatformOpenAI
	}
}

// normalizeRawPlatform 返回 accounts.platform 的规范化原始值（小写去空白）。
// probePlatform 会把非 anthropic/claude 的值塌缩成 openai，所以任何需要按真实
// 平台区分账号（如智商巡检只跑 GPT 系）的逻辑都必须用这个原始值。
func normalizeRawPlatform(platform string) string {
	return strings.ToLower(strings.TrimSpace(platform))
}

func defaultProbeBaseURL(platform probe.Platform) string {
	switch platform {
	case probe.PlatformAnthropic, "claude":
		return "https://api.anthropic.com"
	case probe.PlatformOpenAI:
		return "https://api.openai.com"
	default:
		return ""
	}
}

func probeAccountEligible(status string, schedulable bool) bool {
	normalized := strings.ToLower(strings.TrimSpace(status))
	if normalized == "error" {
		return true
	}
	return schedulable && (normalized == "" || normalized == "active" || normalized == "enabled" || normalized == "healthy")
}

func secondsOrDefault(seconds int64, fallback time.Duration) time.Duration {
	if seconds > 0 {
		return time.Duration(seconds) * time.Second
	}
	return fallback
}

func probeRequestID(result probe.Result, startedAt time.Time) string {
	return fmt.Sprintf("probe-%s-%d", result.AccountID, startedAt.UnixNano())
}
