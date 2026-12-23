import type { AccountListItem } from '@/types'
import { isLegacyVideoAccount } from './xiaoVideoProtocol'

// Match the status filters in account_repo.go, including their precedence.
export function channelStatus(account: AccountListItem, now = Date.now()): AccountListItem['status'] | 'temp_unschedulable' | 'rate_limited' | 'unschedulable' {
  if (account.status !== 'active') return account.status
  if (account.temp_unschedulable_until && Date.parse(account.temp_unschedulable_until) > now) return 'temp_unschedulable'
  if (account.rate_limit_reset_at && Date.parse(account.rate_limit_reset_at) > now) return 'rate_limited'
  return account.schedulable === false ? 'unschedulable' : 'active'
}

function hostOf(address: unknown) {
  if (typeof address !== 'string') return ''
  try {
    const url = new URL(address)
    return ['https:', 'http:'].includes(url.protocol) ? url.host : ''
  } catch {
    return ''
  }
}

function range(amounts: number[], unit: string): string[] {
  if (!amounts.length) return []
  const low = Math.min(...amounts)
  const high = Math.max(...amounts)
  return ['$' + low + (high > low ? '–' + high : '') + unit]
}

export function channelSummary(account: AccountListItem, groupNames: Map<number, string>, units: { second: string; request: string }) {
  const pricing = account.credentials?.video_pricing
  const models = new Set<string>()
  const perSecond: number[] = []
  const perRequest: number[] = []
  for (const rule of Array.isArray(pricing) ? pricing : []) {
    if (!rule || typeof rule.model !== 'string' || !rule.model.trim()) continue
    models.add(rule.model.trim())
    const cost = rule.cost_per_unit
    if (typeof cost !== 'number' || !Number.isFinite(cost) || cost < 0) continue
    if (rule.billing_unit === 'per_request') perRequest.push(cost)
    else if (!rule.billing_unit || rule.billing_unit === 'per_second') perSecond.push(cost)
  }
  return {
    account,
    initial: Array.from(account.name.trim())[0]?.toUpperCase() || 'V',
    host: hostOf(account.credentials?.base_url),
    status: channelStatus(account),
    legacy: isLegacyVideoAccount(account),
    groups: (account.group_ids ?? []).map(id => groupNames.get(id) || '#' + id),
    models: [...models],
    prices: [...range(perSecond, units.second), ...range(perRequest, units.request)],
    percent: account.current_concurrency == null || account.concurrency < 1
      ? null : Math.min(100, Math.max(0, 100 * account.current_concurrency / account.concurrency))
  }
}
