import type { UserPricingInterval, UserSupportedModelPricing } from '@/api/channels'
import type { ModelPlazaGroup, PlazaModel } from '@/api/modelPlaza'
import { priceLine } from '@/components/video/generator/catalog'
import type { BillingMode, ReasoningEffortLevel } from '@/constants/channel'
import { resolveIntervalPrices } from '@/utils/pricing'

/** Prices come only from the user-facing billing schedule. Token units stay per token. */
export interface OfferPrice {
  mode: BillingMode
  baseRate: number
  modelPeak: number
  groupPeak: number
  peak: number
  rate: number
  tiered: boolean
  input: number | null
  output: number | null
  read: number | null
  write: number | null
  write1h: number | null
  write12h: number | null
  perRequest: number | null
}

export interface PriceTier extends OfferPrice {
  label: string
  min: number
  max: number | null
}

export interface PriceWindow {
  source: '模型' | '订阅'
  timezone: string
  label: '高峰' | '低谷' | '平段' | '全天'
  times: string
  multiplier: number
  active: boolean
}

export interface UsageEstimate {
  /** Input tokens excluding cache reads and writes. */
  input?: number
  output?: number
  read?: number
  write?: number
  write1h?: number
  write12h?: number
  effort?: ReasoningEffortLevel
  count?: number
  tier?: string
  seconds?: number
  referenceVideo?: boolean
}

type Span = {start: number; end: number; multiplier: number}
type Clock = {seconds: number; weekend: boolean}
const day = 86400
const clocks = new Map<string, Intl.DateTimeFormat>()
const lastClock = new Map<string, {second: number; value: Clock}>()

// One wall-clock conversion per distinct time zone per second for a full catalogue.
function localClock(zone: string, at: Date): Clock | undefined {
  const second = Math.floor(at.getTime() / 1000)
  if (!zone || !Number.isFinite(second)) return
  const last = lastClock.get(zone)
  if (last?.second === second) return last.value
  const offset = /^(?:UTC)?([+-])([01]\d|2[0-3]):([0-5]\d)$/.exec(zone)
  let value: Clock
  if (offset) {
    const delta = (+offset[2] * 3600 + +offset[3] * 60) * (offset[1] === '-' ? -1 : 1)
    const weekday = new Date((second + delta) * 1000).getUTCDay()
    value = { seconds: ((second + delta) % day + day) % day, weekend: weekday === 0 || weekday === 6 }
  } else {
    try {
      let clock = clocks.get(zone)
      if (!clock) {
        clock = new Intl.DateTimeFormat('en-US', {
          timeZone: zone, weekday: 'short', hour: '2-digit', minute: '2-digit', second: '2-digit', hourCycle: 'h23'
        })
        clocks.set(zone, clock)
      }
      const parts = Object.fromEntries(clock.formatToParts(at).map(p => [p.type, p.value]))
      value = {
        seconds: +parts.hour * 3600 + +parts.minute * 60 + +parts.second,
        weekend: parts.weekday === 'Sat' || parts.weekday === 'Sun'
      }
    } catch {
      return
    }
  }
  lastClock.set(zone, { second, value })
  return value
}

function parseTime(value: string) {
  const m = /^([01]\d|2[0-3]):([0-5]\d)(?::([0-5]\d))?$/.exec(value)
  return m ? +m[1] * 3600 + +m[2] * 60 + +(m[3] || 0) : NaN
}

function displayTime(seconds: number) {
  const pad = (n: number) => String(Math.floor(n)).padStart(2, '0')
  return pad(seconds / 3600) + ':' + pad(seconds / 60 % 60) + (seconds % 60 ? ':' + pad(seconds % 60) : '')
}

function modelSpans(model: PlazaModel): Span[] {
  const periods = model.time_pricing?.periods
  if (!periods?.length) return []
  const spans: Span[] = []
  for (const period of periods) {
    const start = parseTime(period.start_time)
    const end = parseTime(period.end_time)
    const rate = period.multiplier * 100
    if (!Number.isFinite(rate) || rate < 1 || Math.abs(rate - Math.round(rate)) > 1e-9 ||
        start === end || !(start < (end === 0 ? day : end))) return []
    spans.push({ start, end: end === 0 ? day : end, multiplier: period.multiplier })
  }
  spans.sort((a, b) => a.start - b.start)
  return spans.some((span, i) => i > 0 && span.start < spans[i - 1].end) ? [] : spans
}

function subscriptionSpans(group: ModelPlazaGroup): Span[] {
  if (group.subscription_type !== 'subscription' || !group.peak_rate_enabled) return []
  const start = parseTime(group.peak_start)
  const end = parseTime(group.peak_end)
  const multiplier = group.peak_rate_multiplier
  return start < end && Number.isFinite(multiplier) && multiplier >= 0 ? [{ start, end, multiplier }] : []
}

function schedule(spans: Span[], source: PriceWindow['source'], zone: string, now: Date, weekdays: boolean, out?: PriceWindow[]) {
  if (!spans.length) return 1
  const clock = localClock(zone, now)
  if (!clock) return 1
  const current = weekdays && clock.weekend ? 1 :
    spans.find(span => clock.seconds >= span.start && clock.seconds < span.end)?.multiplier ?? 1

  // Only the open detail panel needs display rows, including every low-rate gap.
  if (!out) return current
  const byRate = new Map<number, string[]>()
  function add(start: number, end: number, rate: number) {
    if (start >= end) return
    const labels = byRate.get(rate) ?? []
    labels.push(displayTime(start) + '–' + displayTime(end))
    byRate.set(rate, labels)
  }
  let cursor = 0
  for (const span of spans) {
    add(cursor, span.start, 1)
    add(span.start, span.end, span.multiplier)
    cursor = span.end
  }
  add(cursor, day, 1)
  if (weekdays && !byRate.has(1)) byRate.set(1, [])
  const rates = [...byRate.keys()].sort((a, b) => b - a)
  rates.forEach((multiplier, index) => {
    const labels = byRate.get(multiplier)!
    let times = labels.length ? (weekdays ? '周一至五 ' : '') + labels.join('、') : ''
    if (weekdays && multiplier === 1) times += (times ? '，' : '') + '周末全天'
    out.push({
      source, timezone: /^[+-]/.test(zone) ? 'UTC' + zone : zone,
      label: rates.length === 1 ? '全天' : !index ? '高峰' : index === rates.length - 1 ? '低谷' : '平段',
      times, multiplier, active: multiplier === current
    })
  })
  return current
}

function multipliers(model: PlazaModel, group: ModelPlazaGroup, now: Date, zone = 'Asia/Shanghai', windows?: PriceWindow[]) {
  const mode = model.pricing?.billing_mode || 'token'
  const baseRate = Math.max(0, (
    mode === 'image' && group.image_rate_independent ? group.image_rate_multiplier :
    mode === 'video' && group.video_rate_independent ? group.video_rate_multiplier :
    group.user_rate_multiplier ?? group.rate_multiplier
  ) ?? 1)
  const config = model.time_pricing
  const modelPeak = mode === 'token' && config
    ? schedule(modelSpans(model), '模型', config.timezone, now, !!config.weekdays_only, windows) : 1
  const groupPeak = mode === 'token' ? schedule(subscriptionSpans(group), '订阅', zone, now, false, windows) : 1
  const peak = modelPeak * groupPeak
  return { mode, baseRate, modelPeak, groupPeak, peak, rate: baseRate * peak }
}

export function offerWindows(model: PlazaModel, group: ModelPlazaGroup, now: Date, zone?: string): PriceWindow[] {
  const windows: PriceWindow[] = []
  multipliers(model, group, now, zone, windows)
  return windows
}

function validPrice(n: number | null | undefined): n is number {
  return n != null && Number.isFinite(n) && n >= 0
}

function scaled(rate: number, n?: number | null) {
  return validPrice(n) && Number.isFinite(rate * n) ? n * rate : null
}

type UnitPrices = Pick<UserSupportedModelPricing, 'input_price' | 'output_price' | 'cache_read_price'
  | 'cache_write_price' | 'cache_write_1h_price' | 'cache_write_12h_price' | 'per_request_price'>

function prices(factors: ReturnType<typeof multipliers>, fields: UnitPrices | null, tiered: boolean): OfferPrice {
  const token = factors.mode === 'token' ? fields : null
  const rate = factors.rate
  return {
    ...factors, tiered,
    input: scaled(rate, token?.input_price), output: scaled(rate, token?.output_price),
    read: scaled(rate, token?.cache_read_price), write: scaled(rate, token?.cache_write_price),
    write1h: scaled(rate, token?.cache_write_1h_price), write12h: scaled(rate, token?.cache_write_12h_price),
    perRequest: factors.mode === 'token' ? null : scaled(rate, fields?.per_request_price)
  }
}

function intervals(p: UserSupportedModelPricing | null) {
  if (!p?.intervals?.length) return []
  return p.billing_mode === 'token' || !p.billing_mode
    ? [...p.intervals].sort((a, b) => a.min_tokens - b.min_tokens)
    : p.intervals.filter(t => validPrice(t.per_request_price))
}

function contains(t: UserPricingInterval, n: number) {
  return n > t.min_tokens && (t.max_tokens == null || n <= t.max_tokens)
}

export function offerPrice(model: PlazaModel, group: ModelPlazaGroup, now: Date, zone?: string): OfferPrice {
  const factors = multipliers(model, group, now, zone)
  const p = model.pricing
  const tiers = intervals(p)
  if (!p || !tiers.length) return prices(factors, p, false)
  if (factors.mode !== 'token') {
    const lowest = tiers.reduce((best, row) => row.per_request_price! < best.per_request_price! ? row : best)
    return prices(factors, lowest, true)
  }
  const first = tiers.find(t => contains(t, 1))
  return prices(factors, first ? resolveIntervalPrices(first, p) : p, group.long_context_pricing_enabled !== false)
}

function tierLabel(t: UserPricingInterval) {
  if (t.tier_label) return t.tier_label
  const fmt = (n: number) => n >= 1e6 ? n / 1e6 + 'M' : n >= 1e3 ? n / 1e3 + 'K' : String(n)
  return t.max_tokens == null ? '>' + fmt(t.min_tokens) : '≤' + fmt(t.max_tokens)
}

export function offerTiers(model: PlazaModel, group: ModelPlazaGroup, now: Date, zone?: string): PriceTier[] {
  const p = model.pricing
  if (!p) return []
  const factors = multipliers(model, group, now, zone)
  if (factors.mode === 'token' && group.long_context_pricing_enabled === false) return []
  return intervals(p).map(t => ({
    ...prices(factors, factors.mode === 'token' ? resolveIntervalPrices(t, p) : t, true),
    label: tierLabel(t), min: t.min_tokens, max: t.max_tokens
  }))
}

/** An unknown line item never silently becomes free. Video tariffs are final sale prices. */
export function estimateCost(model: PlazaModel, group: ModelPlazaGroup, now: Date, usage: UsageEstimate, zone?: string): number | null {
  const { count = 1 } = usage
  if (!Number.isSafeInteger(count) || count < 0) return null
  if (model.video_tariffs?.length) {
    const tariff = model.video_tariffs.find(t => t.resolution === usage.tier)
    if (!tariff) return null
    const seconds = tariff.billing_unit === 'per_second' ? usage.seconds : 1
    if (!seconds || !Number.isSafeInteger(seconds) || seconds < 0) return null
    const line = priceLine({ ...tariff, currency: 'USD', unit_price: String(tariff.unit_price) },
      seconds, false, usage.referenceVideo ? tariff.reference_video_multiplier : 1)
    return line ? line.value * count : null
  }
  const p = model.pricing
  if (!p) return null
  const { input = 0, output = 0, read = 0, write = 0, write1h = 0, write12h = 0 } = usage
  if (![input, output, read, write, write1h, write12h].every(v => Number.isSafeInteger(v) && v >= 0)) return null
  const context = input + read + write + write1h + write12h
  if (!Number.isSafeInteger(context)) return null
  const factors = multipliers(model, group, now, zone)
  const tiers = intervals(p)
  if (factors.mode !== 'token') {
    const spec = usage.tier ? tiers.find(t => tierLabel(t) === usage.tier) : undefined
    if (usage.tier && !spec) return null
    const byContext = tiers.find(t => !t.tier_label && contains(t, context))
    return scaled(factors.rate * count, spec?.per_request_price ?? byContext?.per_request_price ?? p.per_request_price)
  }
  // The gateway emits whole-request tiers. Decline ambiguous legacy marginal estimates.
  const tiered = group.long_context_pricing_enabled !== false
  if (tiered && tiers.length && model.long_context_basis === 'marginal') return null
  const tier = tiers.find(t => contains(t, tiered ? context : 1))
  const units = prices(factors, tier ? resolveIntervalPrices(tier, p) : p, !!tiers.length)
  let total = 0
  for (const key of ['input', 'output', 'read', 'write', 'write1h', 'write12h'] as const) {
    const tokens = usage[key] ?? 0
    if (!tokens) continue
    const price = units[key]
    if (price == null) return null
    total += tokens * price
  }
  const effort = usage.effort && p.reasoning_effort_multipliers?.[usage.effort]
  return scaled(effort && effort > 0 ? effort : 1, total)
}
