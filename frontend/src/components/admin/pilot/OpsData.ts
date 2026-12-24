import { computed, onScopeDispose, ref, shallowRef } from 'vue'
import { pilotGet } from './api'

// Each source is independent. A sidecar failure must not hide native settlement data.
export function useOpsQuery<T>(path: string, options: { keepPrevious?: boolean } = {}) {
  const data = shallowRef<T>()
  const loading = ref(false)
  const failed = ref(false)
  let seq = 0
  let timer: ReturnType<typeof setTimeout> | undefined
  function stop() {
    clearTimeout(timer)
    seq++
  }
  onScopeDispose(stop)
  async function read(params?: Record<string, unknown>, poll = 0) {
    stop()
    const request = seq
    if (!poll && !options.keepPrevious) data.value = undefined
    failed.value = false
    loading.value = true
    try {
      const result = await pilotGet<T>(path, params)
      if (request !== seq) return
      if (result == null) throw new Error('Empty response')
      const state = result as { aggregation_status?: string; stale?: boolean; retry_after_seconds?: number }
      if (state.aggregation_status === 'refreshing') {
        if (state.stale) data.value = result
        if (poll >= 18) {
          failed.value = true
          return
        }
        const sec = Math.min(10, Math.max(state.retry_after_seconds || 2, 2))
        timer = setTimeout(() => void read(params, poll + 1), sec * 1000)
      } else {
        data.value = result
      }
    } catch {
      if (seq === request) failed.value = true
    } finally {
      if (seq === request) loading.value = false
    }
  }
  return { data, read, loading, failed, pending: computed(() => !data.value && !failed.value) }
}

export function num(value?: number | null, digits = 4) {
  return value == null || !Number.isFinite(value) ? '—' : value.toLocaleString('en-US', { maximumFractionDigits: digits })
}
export function usd(value?: number) {
  return value == null || !Number.isFinite(value) ? '—' : '$' + num(value, 6)
}
export function when(value?: number | string, seconds = false) {
  if (!value || String(value).startsWith('0001-')) return '—'
  const date = new Date(typeof value === 'number' ? value * 1000 : value)
  if (Number.isNaN(+date)) return '—'
  return date.toLocaleString('zh-CN', {
    timeZone: 'Asia/Shanghai', year: 'numeric', month: '2-digit', day: '2-digit',
    hour: '2-digit', minute: '2-digit', second: seconds ? '2-digit' : undefined, hour12: false
  })
}
export function fraction(value: number, total: number) {
  if (!total) return 0
  return Math.min(100, Math.max(0, value / total * 100))
}
export const active = (value?: boolean) => value == null ? '—' : value ? '已开启' : '已关闭'
export const mins = (value?: number) => value == null ? '—' : value > 0 ? num(value) + ' 分钟' : '关闭'
export const matches = (query: string, ...values: (string | number | undefined)[]) =>
  !query.trim() || values.some(v => v != null && String(v).toLowerCase().includes(query.trim().toLowerCase()))

export interface OpsBalance {
  id: number
  cost_sync_enabled?: boolean
  name: string
  type: string
  enabled: boolean
  balance: number
  converted_balance: number
  unit: string
  balance_updated_time: number
  low_balance: boolean
  threshold: number
  alert_enabled: boolean
}
export interface OpsBalances {
  summary: { monitored: number; total: number; low_balance: number; alert_enabled: number; last_refresh_time: number }
  settings: { auto_refresh_minutes: number }
  items: OpsBalance[]
}

export interface OpsCost {
  balance_account_name: string
  account_name: string
  account_id: string
  group_name: string
  calculated_cost: number
  current_config_cost: number
  previous_cost: number
  effective_multiplier: number
  recharge_multiplier: number
  change_percent: number
  locked: boolean
  status: string
  last_sync_time: number
}
export interface OpsChange extends OpsCost { sync_time: number; notified: boolean; success: boolean }
export interface OpsCachePoint {
  at: string; requests: number; cache_hits: number; input_tokens: number; output_tokens: number
  cache_creation_tokens: number; read_tokens: number; cache_hit_rate: number
}
export interface OpsCacheGroup {
  group_id: string; group_name: string; requests_24h: number; requests_today: number
  input_tokens_24h: number; cache_creation_tokens_24h: number; read_tokens_24h: number
  input_tokens_today: number; cache_creation_tokens_today: number; read_tokens_today: number
  cache_hit_rate_24h: number; min_cache_hit_rate_24h: number; max_cache_hit_rate_24h: number
  cache_hit_rate_today: number; min_cache_hit_rate_today: number; max_cache_hit_rate_today: number
  hourly: OpsCachePoint[]
}
export interface OpsCosts {
  settings: { interval_minutes: number; alert_threshold_percent: number; alert_enabled: boolean }
  upstreams: { accounts: OpsCost[] }[]
  recent_changes: OpsChange[]
  cache_groups?: OpsCacheGroup[]
}

interface VideoSpec {
  id: string
  model: string
  account_name: string
  resolution: string
  billing_unit: string
  currency: string
  local_currency: string
}
export interface OpsVideo {
  settings: { enabled: boolean; alert_enabled: boolean; interval_minutes: number }
  items: (VideoSpec & {
    upstream_price: number; local_price: number; status: string; change_percent: number; last_checked_at: number
  })[]
  history: (VideoSpec & {
    type: string; previous_upstream_price: number; current_upstream_price: number; current_local_price: number; created_at: number
  })[]
}

export interface OpsUsage {
  usage: number
  knownCost: number
  knownRequests: number
  requests: number
}
export interface OpsSettlement extends OpsUsage {
  subscriptionUsage: number
  subscriptionRequests: number
  knownUsage: number
  latestDate?: string
  byModel: (OpsUsage & { model: string })[]
}
export interface OpsProfit {
  income?: { newapi?: { status: string }; sub2api_direct?: { status: string } }
  summary: {
    income: number; newapi_income: number; sub2api_direct_income: number; upstream_cost: number; profit: number
    profit_rate: number; successful_cost_sources: number; failed_cost_sources: number
  }
  complete: boolean
  stale?: boolean
  upstream_costs: {
    balance_account_id: number; balance_account_name: string; status: string; requests: number; converted_cost: number
  }[]
}
export interface OpsTrend {
  stale?: boolean
  points: { date: string; income: number; upstream_cost: number; complete: boolean; requests?: number; knownRequests?: number }[]
}
export interface OpsAlerts {
  email_enabled: boolean
  bark_enabled: boolean
  dingtalk_enabled: boolean
  last_test_time?: number
  last_test_succeeded?: boolean
}
export interface OpsRuntime {
  dispatchEnabled: boolean
  dispatchFailOpen: boolean
  dispatchAutoRecover: boolean
  dispatchSelectTimeoutMs: number
  probeEnabled: boolean
  probeIntervalSeconds: number
  probeImageIntervalSeconds: number
  probeTimeoutSeconds: number
  probeMaxConcurrentAccounts: number
  alertMergeWindowMinutes: number
  dataRetentionDays: number
}
export interface OpsDiagnostics {
  lastBalanceSyncAt: number
  lastCostSyncAt: number
  lastProbeAt: number
  storage: { category: string; label: string; bytes: number; rows: number }[]
  decisionLog?: { inMemory: number; persistFailures: number; lastPersistFailureAt?: string; restoreFailureAt?: string }
}
export interface OpsSnapshot {
  ready: boolean
  stale: boolean
  refreshed_at: string
  group_count: number
  age_seconds: number
  max_age_seconds: number
}
