import type { AdminGroup } from '@/types'
import {
  createDefaultTimePricingForm, findModelConflict, isValidTimePricingMultiplier,
  mTokToPerToken, perTokenToMTok, validateTimePricing,
  type PricingFormEntry, type TimePricingFormEntry
} from './types'

export type PriceDraft = {
  model: string
  input: number | string
  output: number | string
  read: number | string
  selected: boolean
}

export type PricingPreset = 'deepseek' | 'zhipu' | 'kimi' | 'minimax' | 'custom'
export type QuickSchedule = {
  enabled: boolean
  weekdays: boolean
  multiple: number | string
  windows: { start: string; end: string }[]
}

// Snapshot of the site's numeric convention in 249_correct_domestic_channel_rmb_pricing.sql.
// Values are per million, kept as-is without an exchange rate. No prefix guesses.
const rates: Record<Exclude<PricingPreset, 'custom'>, [string, number, number, number][]> = {
  deepseek: [
    ['deepseek-flash', 0.15, 0.6, 0.003],
    ['deepseek-v4-pro', 0.66, 1.98, 0.022],
    ['deepseek-v4-flash', 0.15, 0.6, 0.003],
    ['DeepSeek-V4.1-Flash', 0.15, 0.6, 0.003],
    ['deepseek-v4-flash-vision-exp', 0.15, 0.6, 0.003]
  ],
  zhipu: [['glm-5.3', 1.4, 4.4, 0.26], ['glm-5.3-flash', 0.15, 0.5, 0.03]],
  kimi: [['kimi-k3', 3, 15, 0.3]],
  minimax: [['MiniMax-M3', 0.6, 2.4, 0.12]]
}

export function blankRate(): PriceDraft {
  return { model: '', input: '', output: '', read: '', selected: true }
}

export function baseSchedule(preset: PricingPreset): QuickSchedule {
  return {
    enabled: preset === 'deepseek', weekdays: true, multiple: 2,
    windows: [{ start: '09:00', end: '12:00' }, { start: '14:00', end: '18:00' }]
  }
}

function key(id: string) { return id.trim().toLowerCase() }

export function supportsDeepSeekSchedule(models: string[]) {
  return models.length > 0 && models.every(m => rates.deepseek.some(([id]) => key(m) === key(id)))
}

export function presetDrafts(preset: PricingPreset, entries: PricingFormEntry[]) {
  if (preset === 'custom') return [blankRate()]
  const existing = new Set(entries.flatMap(e => e.models.map(key)))
  const rows = rates[preset]
  const matched = rows.some(([model]) => existing.has(key(model)))
  return rows.map(([model, input, output, read], index): PriceDraft => ({
    model, input, output, read, selected: matched ? existing.has(key(model)) : index < 2
  }))
}

export function scheduleToForm(s: QuickSchedule): TimePricingFormEntry | undefined {
  if (!s.enabled) return createDefaultTimePricingForm()
  if (!s.windows.length || !isValidTimePricingMultiplier(s.multiple) || +s.multiple <= 1) return
  const form = createDefaultTimePricingForm()
  form.weekdays_only = s.weekdays
  for (const { start, end } of s.windows) {
    if (!/^([01]\d|2[0-3]):[0-5]\d$/.test(start) || !/^([01]\d|2[0-3]):[0-5]\d$/.test(end) || start === end) return
    const period = (a: string, b: string) => ({ start_time: a + ':00', end_time: b + ':00', multiplier: +s.multiple })
    if (end < start && end !== '00:00') {
      // Splitting a weekday overnight window would move Friday's spill to Monday.
      if (s.weekdays) return
      form.periods.push(period(start, '00:00'), period('00:00', end))
    } else form.periods.push(period(start, end))
  }
  form.periods.sort((a,b) => a.start_time.localeCompare(b.start_time))
  return validateTimePricing(form, k => k) ? undefined : form
}

export function priceText(n: number) {
  return String(Number(n.toPrecision(10)))
}

export function validUnit(v: number | string) {
  // NUMERIC(20,12) per token supports six fractional digits per million.
  if (!/^\d+(?:\.\d+)?$/.test(String(v)) || +v < 0 || !Number.isFinite(+v) || +v >= 1e8) return false
  return Number((+v).toFixed(6)) === +v && perTokenToMTok(mTokToPerToken(v)) === +v
}

export function pricingMatch(row: PriceDraft, entries: PricingFormEntry[], drafts: PriceDraft[]) {
  const model = row.model.trim()
  const conflict = entries.find(e => e.models.some(m => findModelConflict([m.trim(), model])))
  const existing = conflict?.models.find(m => key(m) === key(model))
  const issue: 'model' | 'duplicate' | 'wildcard' | 'advanced' | 'price' | null =
    !model || /[\s*,，]/.test(model) ? 'model'
    : drafts.some(d => d !== row && d.selected && key(d.model) === key(model)) ? 'duplicate'
    : conflict && !existing ? 'wildcard'
    : conflict && (conflict.billing_mode !== 'token' || conflict.intervals.length) ? 'advanced'
    : ![row.input, row.output, row.read].every(validUnit) ? 'price' : null
  return { entry: conflict, model: existing ?? model, issue }
}

// Return a new list. Split selected IDs out of shared cards and preserve unrelated
// IDs, tier settings, image prices, cache writes and reasoning effort multipliers.
export function applyDrafts(entries: PricingFormEntry[], drafts: PriceDraft[], schedule: QuickSchedule) {
  const selected = drafts.filter(row => row.selected)
  const time = scheduleToForm(schedule)
  if (!time || !selected.length) return
  const pending = new Map<string, PricingFormEntry>()
  for (const row of selected) {
    const { entry, model, issue } = pricingMatch(row, entries, drafts)
    if (issue) return
    pending.set(key(model), {
      cache_write_price: null, image_input_price: null, image_output_price: null, per_request_price: null,
      ...entry, billing_mode: 'token', models: [model],
      input_price: +row.input, output_price: +row.output, cache_read_price: +row.read,
      intervals: [], time_pricing: { ...time, periods: time.periods.map(p => ({ ...p })) }
    })
  }
  return mergeModelPrices(entries, pending)
}

export function mergeModelPrices(entries: PricingFormEntry[], prices: Map<string, PricingFormEntry>) {
  const pending = new Map(prices)
  const updated: PricingFormEntry[] = []
  for (const entry of entries) {
    const keep = entry.models.filter(m => !pending.has(key(m)))
    if (keep.length === entry.models.length) {
      updated.push(entry)
      continue
    }
    if (keep.length) updated.push({ ...entry, models: keep })
    for (const m of entry.models) {
      const replacement = pending.get(key(m))
      if (replacement) updated.push(replacement)
      pending.delete(key(m))
    }
  }
  updated.push(...pending.values())
  return findModelConflict(updated.flatMap(e => e.models)) ? undefined : updated
}

export function groupConflicts(groups: AdminGroup[], ids: string[]) {
  return groups.flatMap(group => {
    const shadowed = ids.filter(m => group.model_pricing?.some(p =>
      p.models.some(pattern => findModelConflict([pattern.trim(), m.trim()]) ||
        (m.lastIndexOf(':') > 0 && !m.endsWith(':') && findModelConflict([pattern.trim(), m.slice(0, m.lastIndexOf(':')).trim()])))))
    const peak = group.subscription_type === 'subscription' && group.peak_rate_enabled &&
      group.peak_rate_multiplier !== 1 && shadowed.length < ids.length
    return shadowed.length || peak ? [{ name: group.name, shadowed, peak: peak ? group.peak_rate_multiplier : null }] : []
  })
}
