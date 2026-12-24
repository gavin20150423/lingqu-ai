export interface Group {
  id: string
  name: string
  platform: string
  dispatchStrategy?: string
  forcedChannelId?: string
  preferredChannelId?: string
}

export interface TimelinePoint {
  status: string
  checkedAt: string
  ttftMs?: number | null
  pingMs?: number | null
}

export interface Timeline {
  accountId: string
  loaded?: boolean
  probeLogs?: { time: string, status: string, model: string, latencyMs?: number, message?: string }[]
  usageTimeline?: TimelinePoint[]
  probeTimeline?: TimelinePoint[]
}

export interface Channel {
  id: string
  name: string
  group: Group
  model: string
  probeModel: string
  provider: string
  providerLabel: string
  enabled: boolean
  accountStatus?: string
  schedulable?: boolean
  preferred?: boolean
  forced?: boolean
  healthDataAvailable?: boolean
  healthDataUpdatedAt?: string
  dispatchHealthText?: string
  dispatchHealthGrade: string
  dispatchHealthReasons?: string[]
  quotaSuspendedUntilMs?: number
  request24h: number
  ttftMs?: number | null
  cacheHitRate24h?: number
  manualPriority: number
  healthWindows?: { window: string, successRate: number, requests: number, failures: number, slowRate: number }[]
  errorDetails?: { statusCode: number, count30m: number, errorType: string, lastSeenAt: string }[]
  availableModels?: string[]
  dispatchScore?: { total: number, components?: Record<string, number> }
}

export interface Decision {
  requestId: string
  createdAt: string
  groupId: string
  groupName?: string
  model: string
  platform: string
  reason: string
  reasonText?: string
  decision: string
  outcome?: string
  outcomeLatencyMs?: number
  selectedAccountId?: string
  selectedAccountName?: string
  selectedScore?: number
  previousAccountName?: string
  previousAccountId?: string
  selectionLatencyMs?: number
  retryAttempt?: number
  requestSwitchCount?: number
  changeType?: string
  skippedByReason?: Record<string, number>
  scores?: { AccountID: string, accountName?: string, Total: number }[]
  excludedAccounts?: { AccountID: string, accountName?: string, reason: string }[]
}

export interface Report {
  records: Decision[]
  summary?: { totalDecisions: number, switches: number, retriedRequests?: number, p95LatencyMs?: number }
}

export interface Dashboard {
  groups: Group[]
  channels: Channel[]
  healthDataStale?: boolean
  recentDecisions?: Decision[]
  updatedAt: string
  runtime?: { probeEnabled?: boolean, dispatchEnabled?: boolean, dispatchFailOpen?: boolean, dispatchAutoRecover?: boolean }
}

export const strategies = [
  { id: 'stable_first', label: '稳定优先', hint: '优先健康账号，质量接近时优选低成本' },
  { id: 'balanced', label: '综合均衡', hint: '综合健康、首字速度与成本' },
  { id: 'cost_first', label: '成本优先', hint: '在合格候选中优先控制成本' }
]
export const strategy = (key?: string) => strategies.find(item => item.id === key)?.label || key || '继承默认'
export const ms = (n?: number | null) => n == null ? '—' : n >= 1000 ? (n / 1000).toFixed(2) + ' s' : n + ' ms'
export function time(value?: string | number) {
  if (!value) return '—'
  const date = new Date(value)
  return Number.isNaN(date.valueOf()) ? '—' : date.toLocaleString('zh-CN', {
    month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false
  })
}

export const healthLabels = {
  healthy: '健康', degraded: '降级', unhealthy: '待恢复', unknown: '待检测', paused: '暂停'
}
export const statusLabels: Record<string, string> = {
  healthy: '正常', degraded: '慢响应', failed: '失败', cooldown: '冷却中', idle: '无样本'
}
export const scoreLabels: Record<string, string> = {
  stability: '稳定性', latency: '首字速度', cacheAffinity: '缓存亲和', nativePriority: '原始优先级',
  manualPriority: '手动优先级', oauthBonus: 'OAuth 偏好', costPenalty: '成本惩罚',
  switchingPenalty: '切换惩罚', inflightPenalty: '并发惩罚', healthPenalty: '健康惩罚'
}
export const skipped: Record<string, string> = {
  forced_account_unavailable: '指定账号不可用', preferred_recent_failure: '优先账号最近失败',
  platform_mismatch: '平台不匹配', group_mismatch: '不属于当前分组', model_unsupported: '不支持此模型',
  group_disabled: '分组暂停调度', dispatch_disabled: '未启用调度',
  caller_excluded: '当前请求已排除', lease_unavailable: '租约冲突', concurrency_full: '并发已满',
  probing: '正在探测', awaiting_probe_recovery: '等待探测恢复', awaiting_real_request_proof: '等待真实请求验证',
  disabled: '已停用', model_not_supported: '不支持此模型', retry_budget_exhausted: '重试预算用尽',
  model_mismatch: '模型不匹配', cooldown: '冷却中', client_type_mismatch: '客户端不匹配',
  quota_exhausted: '额度耗尽', excluded: '已排除', rate_limited: '限流中'
}
export function grade(row: Channel, now: number) {
  if ((row.quotaSuspendedUntilMs || 0) > now) return 'paused'
  if (row.schedulable === false || row.accountStatus === 'disabled') return 'paused'
  if (row.accountStatus === 'error') return 'unhealthy'
  if (!row.enabled) return 'paused'
  if (row.healthDataAvailable === false) return 'unknown'
  return Object.prototype.hasOwnProperty.call(healthLabels, row.dispatchHealthGrade)
    ? row.dispatchHealthGrade as keyof typeof healthLabels : 'unknown'
}
export function healthReason(row: Channel, now: number) {
  if ((row.quotaSuspendedUntilMs || 0) > now) return '配额挂起至 ' + time(row.quotaSuspendedUntilMs)
  if (row.schedulable === false) return '账号已暂停调度'
  if (row.accountStatus === 'disabled' || (!row.enabled && row.accountStatus !== 'error')) return '账号已停用'
  return row.dispatchHealthReasons?.join(' · ') || row.dispatchHealthText || healthLabels[grade(row, now)]
}
export function success(row: Channel) {
  const day = row.healthWindows?.find(w => w.window === '24h')
  return day?.requests && Number.isFinite(day.successRate) ? day.successRate + '%' : '—'
}
export function decisionKey(row: Decision) {
  return JSON.stringify([row.groupId, row.requestId, row.createdAt, row.selectedAccountId, row.retryAttempt])
}
export function mergeReports(report: Report, recent: Decision[] = []) {
  // The compact ledger omits candidates. Join only an exact dispatch attempt.
  const byAttempt = new Map((recent || []).map(d => [decisionKey(d), d]))
  return (report.records || []).map(d => {
    const detail = byAttempt.get(decisionKey(d))
    return {
      ...d, scores: d.scores ?? detail?.scores, excludedAccounts: d.excludedAccounts ?? detail?.excludedAccounts,
      skippedByReason: d.skippedByReason ?? detail?.skippedByReason
    }
  })
}

export interface Versioned { _revision: string }
export interface AccountConfig extends Versioned {
  _can_edit_routing?: boolean
  enabled: boolean
  manual_priority: number
  max_concurrency: number
  cost_cny_per_official_usd?: number | null
  probe_interval_seconds?: number
  probe_model?: string
  probe_prompt?: string
  probe_as_claude_code: boolean
  client_type?: string
}
interface ModelPolicy { pattern: string, max_attempts?: number, retry_budget_ms?: number }
export interface Policy extends Versioned {
  enabled: boolean
  dispatch_strategy: string
  include_non_stream_usage: boolean
  forced_account_id?: string
  preferred_account_id?: string
  forced_fallback?: string
  sticky_ttl_ms?: number
  max_acceptable_ttft_ms?: number
  probe_interval_seconds?: number
  dispatch_max_attempts?: number
  dispatch_retry_budget_ms?: number
  dispatch_image_retry_budget_ms?: number
  dispatch_adaptive_timeout: boolean
  dispatch_adaptive_timeout_min_ms?: number
  dispatch_adaptive_timeout_max_ms?: number
  dispatch_adaptive_timeout_factor?: number
  dispatch_model_policies?: ModelPolicy[]
  dispatch_tuning?: Record<string, number>
}
export function changes<T extends Versioned>(before: T, draft: T, keys: readonly (keyof T)[]) {
  return keys.filter(key => JSON.stringify(before[key]) !== JSON.stringify(draft[key]))
}
export function configPatch<T extends Versioned>(before: T, draft: T, keys: readonly (keyof T)[]) {
  const edited = changes(before, draft, keys)
  if (!before._revision || !edited.length) return null
  const patch: Record<string, unknown> = { _revision: before._revision }
  for (const key of edited) patch[String(key)] = draft[key]
  // A legacy SubPilot group PUT resets this setting unless it is explicit.
  if ('include_non_stream_usage' in draft) patch.include_non_stream_usage = draft.include_non_stream_usage
  return patch
}
export const accountKeys = [
  'enabled', 'manual_priority', 'max_concurrency', 'probe_interval_seconds', 'probe_model',
  'probe_prompt', 'probe_as_claude_code', 'client_type'
] as const
export const policyKeys = [
  'enabled', 'dispatch_strategy', 'include_non_stream_usage', 'forced_account_id', 'preferred_account_id',
  'forced_fallback', 'sticky_ttl_ms', 'max_acceptable_ttft_ms', 'probe_interval_seconds',
  'dispatch_max_attempts', 'dispatch_retry_budget_ms', 'dispatch_image_retry_budget_ms',
  'dispatch_adaptive_timeout', 'dispatch_adaptive_timeout_min_ms', 'dispatch_adaptive_timeout_max_ms',
  'dispatch_adaptive_timeout_factor', 'dispatch_model_policies', 'dispatch_tuning'
] as const
