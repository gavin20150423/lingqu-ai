import { computed, onBeforeUnmount, onMounted, shallowRef, watch } from 'vue'
import type { PlazaModel, PlazaTimePricing } from '@/api/modelPlaza'
import type { ChatBillingInfo } from '@/api/studioChat'

interface Span { start: number; end: number; multiplier: number }
interface TariffWindow { multiplier: number; label: string; times: string }
interface KeyPeak extends Span { timezone: string; base: number }
export interface ChatTariff {
  windows: TariffWindow[]
  spans: Span[]
  timezone: string
  weekdays: boolean
  offset: number
  keyRate: number
  keyPeak?: KeyPeak
  input: number
  output: number
  cacheRead?: number
}
export interface CurrentTariff {
  multiplier: number
  label: string
  keyRate: number
  rows: (TariffWindow & { active: boolean; input: number; output: number; cacheRead?: number })[]
}

const day = 86400
const clocks = new Map<string, Intl.DateTimeFormat>()

function clock(zone: string) {
  let formatter = clocks.get(zone)
  if (!formatter) {
    if (!zone) throw new RangeError('Missing tariff time zone')
    formatter = new Intl.DateTimeFormat('en-US', {
      timeZone: zone, weekday: 'short', hourCycle: 'h23', hour: '2-digit', minute: '2-digit', second: '2-digit'
    })
    clocks.set(zone, formatter)
  }
  return formatter
}

function localTime(zone: string, at: number) {
  const parts = Object.fromEntries(clock(zone).formatToParts(at).map(p => [p.type, p.value]))
  return {
    second: Number(parts.hour) * 3600 + Number(parts.minute) * 60 + Number(parts.second),
    weekend: parts.weekday === 'Sat' || parts.weekday === 'Sun'
  }
}

function seconds(time?: string, end = false) {
  const parts = /^(\d{2}):([0-5]\d)(?::([0-5]\d))?$/.exec(time ?? '')
  if (!parts || Number(parts[1]) > 23) return NaN
  const total = Number(parts[1]) * 3600 + Number(parts[2]) * 60 + Number(parts[3] ?? 0)
  return end && total === 0 ? day : total
}

function format(t: number) {
  const two = (n: number) => String(n).padStart(2, '0')
  return two(Math.floor(t / 3600)) + ':' + two(Math.floor(t / 60) % 60) + (t % 60 ? ':' + two(t % 60) : '')
}

function tariffSpans(config: PlazaTimePricing) {
  if (config.periods.some(p=>p.start_time===p.end_time)) return
  const periods = config.periods.map(p => ({
    start: seconds(p.start_time), end: seconds(p.end_time, true), multiplier: p.multiplier
  })).sort((a,b) => a.start - b.start)
  const spans: Span[] = []
  let cursor = 0
  for (const p of periods) {
    const scaled=p.multiplier*100
    if (!(p.start >= cursor && p.end > p.start) || !Number.isFinite(scaled) ||
        p.multiplier < 0.01 || Math.abs(scaled-Math.round(scaled)) > 1e-9) return
    if (cursor < p.start) spans.push({ start: cursor, end: p.start, multiplier: 1 })
    spans.push(p)
    cursor = p.end
  }
  if (cursor < day) spans.push({ start: cursor, end: day, multiplier: 1 })
  return spans
}

function displayWindows(spans: Span[], weekdays: boolean) {
  const byRate = new Map<number, string[]>()
  for (const p of spans) {
    const times = byRate.get(p.multiplier) ?? []
    times.push(format(p.start) + '–' + format(p.end))
    byRate.set(p.multiplier, times)
  }
  if (weekdays && !byRate.has(1)) byRate.set(1, [])
  const rates = [...byRate.keys()].sort((a,b) => b-a)
  return rates.map((multiplier, i) => {
    const times = byRate.get(multiplier)!
    const label = rates.length === 1 ? '全天' : i === 0 ? '高峰' : i === rates.length - 1 ? '低谷' : '平段'
    return {
      multiplier, label,
      times: (times.length ? (weekdays ? '周一至五 ' : '') + times.join('、') : '')
        + (weekdays && multiplier === 1 ? (times.length ? '，' : '') + '周末全天' : '')
    }
  })
}

function isPrice(value?: number | null): value is number {
  return value != null && Number.isFinite(value) && value >= 0
}

// /model-plaza gives standard-window prices before group and schedule
// multipliers. /billing.effective_rate_multiplier already includes the
// subscription peak, so recalculate it only from the unsurcharged rate.
export function makeChatTariff(model: Pick<PlazaModel, 'pricing'|'time_pricing'>, billing: ChatBillingInfo, offset: number) {
  const p = model.pricing, config = model.time_pricing
  if (!config?.periods?.length || p?.billing_mode !== 'token' || p.intervals?.length ||
      !isPrice(p.input_price) || !isPrice(p.output_price) || !isPrice(billing.effective_rate_multiplier)) return
  const spans = tariffSpans(config)
  if (!spans) return
  let keyPeak: KeyPeak | undefined
  try {
    clock(config.timezone)
    if (billing.peak_rate_enabled) {
      const start = seconds(billing.peak_start), end = seconds(billing.peak_end)
      if (!(start < end) || !billing.timezone || !isPrice(billing.resolved_rate_multiplier) || !isPrice(billing.peak_rate_multiplier)) return
      clock(billing.timezone)
      keyPeak = { start, end, multiplier: billing.peak_rate_multiplier, timezone: billing.timezone, base: billing.resolved_rate_multiplier }
    }
  } catch { return }
  const weekdays = config.weekdays_only === true
  return {
    spans, timezone: config.timezone, weekdays, windows: displayWindows(spans, weekdays),
    keyRate: billing.effective_rate_multiplier, keyPeak, offset,
    input: p.input_price, output: p.output_price, cacheRead: isPrice(p.cache_read_price) ? p.cache_read_price : undefined
  } satisfies ChatTariff
}

export function tariffAt(tariff: ChatTariff, now = Date.now()): CurrentTariff {
  const at = now + tariff.offset
  const { second, weekend } = localTime(tariff.timezone, at)
  const multiplier = tariff.weekdays && weekend ? 1
    : tariff.spans.find(p => p.start <= second && second < p.end)?.multiplier ?? 1
  const peak = tariff.keyPeak
  let keyRate = tariff.keyRate
  if (peak) {
    const t = localTime(peak.timezone, at).second
    keyRate = peak.base * (t >= peak.start && t < peak.end ? peak.multiplier : 1)
  }
  const rows = tariff.windows.map(row => {
    const factor = row.multiplier * keyRate
    return {
      ...row, active: multiplier === row.multiplier, input: tariff.input * factor, output: tariff.output * factor,
      cacheRead: tariff.cacheRead == null ? undefined : tariff.cacheRead * factor
    }
  })
  return { rows, multiplier, keyRate, label: rows.find(r => r.active)?.label ?? '' }
}

// The API supports second-precision boundaries. Only the active conversation
// needs a clock; do not poll or redraw the model catalogue each second.
export function useCurrentTariff(getTariff: () => ChatTariff | undefined) {
  const current = shallowRef<CurrentTariff>()
  let timer: number | undefined
  function sync() {
    window.clearTimeout(timer)
    const tariff = getTariff()
    if (!tariff) { current.value = undefined; return }
    const now = Date.now()
    const next = tariffAt(tariff, now)
    if (current.value?.keyRate !== next.keyRate || current.value?.multiplier !== next.multiplier) current.value = next
    if (!document.hidden) timer = window.setTimeout(sync, 1000 - (now + tariff.offset) % 1000)
  }
  watch(getTariff, () => {
    current.value = undefined
    sync()
  }, { immediate: true })
  onMounted(() => document.addEventListener('visibilitychange', sync))
  onBeforeUnmount(() => {
    window.clearTimeout(timer)
    document.removeEventListener('visibilitychange', sync)
  })
  return computed(() => current.value)
}
