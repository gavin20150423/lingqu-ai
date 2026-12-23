import type { AdminGroup, UpdateGroupRequest } from '@/types'
import type { ChannelModelPricing } from '@/api/admin/channels'
import { profitDecimalToPercent, profitPercentToDecimal } from '@/views/admin/groupsProfitControl'
import { createVideoModelPricesForm, serializeVideoModelPrices } from '@/views/admin/groupsVideoModelPricing'
import {
  apiIntervalsToForm, createDefaultTimePricingForm, formIntervalsToAPI,
  formReasoningEffortMultipliersToAPI, mTokToPerToken, perTokenToMTok, toNullableNumber,
  type PricingFormEntry,
} from './types'

export const imageTiers = ['image_price_1k', 'image_price_2k', 'image_price_4k'] as const
export const videoTiers = ['video_price_480p', 'video_price_720p', 'video_price_1080p'] as const
export const grokPrices = {
  search_price_per_1k: '搜索 / 千次',
  audio_realtime_price_per_min: '实时语音 / 分钟',
  audio_tts_price_per_million_chars: '语音合成 / 百万字符',
  audio_stt_price_per_hour: '语音转写 / 小时',
} as const
const prices = [
  ...imageTiers, ...videoTiers, 'web_search_price_per_call',
  ...Object.keys(grokPrices) as (keyof typeof grokPrices)[],
] as const
const defaults = {
  rate_multiplier: 1,
  long_context_pricing_enabled: false,
  free_openai_fast: false,
  image_count_billing: false,
  image_rate_independent: false,
  image_rate_multiplier: 1,
  batch_image_discount_multiplier: 0.5,
  batch_image_hold_multiplier: 0.6,
  video_rate_independent: false,
  video_rate_multiplier: 1,
  peak_rate_enabled: false,
  peak_start: '',
  peak_end: '',
  peak_rate_multiplier: 1,
  profit_control_enabled: false,
}
const scalarKeys = Object.keys(defaults) as (keyof typeof defaults)[]
const tokenFields = [
  'input_price', 'output_price', 'cache_write_price', 'cache_write_1h_price',
  'cache_write_12h_price', 'cache_read_price', 'image_input_price', 'image_output_price',
] as const
const extraFields = ['fast_multiplier', 'flex_multiplier', 'ultrafast_multiplier', 'per_request_price'] as const
const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b)
const padTime = (s?: string) => s ? s.padStart(5, '0') : ''

function entryFromAPI(p?: ChannelModelPricing): PricingFormEntry {
  const entry: PricingFormEntry = {
    models: [...(p?.models ?? [])],
    billing_mode: p?.billing_mode ?? 'token',
    input_price: null, output_price: null, cache_write_price: null, cache_read_price: null,
    image_input_price: null, image_output_price: null, per_request_price: null,
    reasoning_effort_multipliers: p?.reasoning_effort_multipliers ? { ...p.reasoning_effort_multipliers } : null,
    intervals: apiIntervalsToForm(p?.intervals ?? []),
    time_pricing: createDefaultTimePricingForm(),
  }
  for (const key of tokenFields) entry[key] = perTokenToMTok(p?.[key])
  for (const key of extraFields) entry[key] = p?.[key] ?? null
  return entry
}

export function modelRow(id: number, original?: ChannelModelPricing) {
  return { id, original, form: entryFromAPI(original) }
}

// The API replaces the full list. Preserve untouched fields, precision, extensions and legacy tiers.
function entryToAPI({ original, form }: ReturnType<typeof modelRow>, platform: string): ChannelModelPricing {
  const initial = entryFromAPI(original)
  const result: ChannelModelPricing = {
    input_price: null, output_price: null, cache_write_price: null, cache_read_price: null,
    image_input_price: null, image_output_price: null, per_request_price: null,
    platform, intervals: [], time_pricing: null,
    ...original, models: form.models, billing_mode: form.billing_mode,
  }
  for (const key of tokenFields) {
    if (toNullableNumber(form[key]) !== initial[key]) result[key] = mTokToPerToken(form[key])
  }
  for (const key of extraFields) {
    if (toNullableNumber(form[key]) !== initial[key]) result[key] = toNullableNumber(form[key])
  }
  if (!same(form.reasoning_effort_multipliers, initial.reasoning_effort_multipliers)) {
    result.reasoning_effort_multipliers = formReasoningEffortMultipliersToAPI(form.reasoning_effort_multipliers)
  }
  if (!same(form.intervals, initial.intervals)) result.intervals = formIntervalsToAPI(form.intervals)
  return result
}

export function groupPriceDraft(group: AdminGroup) {
  const values = { ...defaults }
  for (const key of scalarKeys) Object.assign(values, { [key]: group[key] ?? defaults[key] })
  values.peak_start = padTime(group.peak_start)
  values.peak_end = padTime(group.peak_end)
  const unitPrices = Object.fromEntries(prices.map(k => [k, group[k] ?? null])) as
    Record<typeof prices[number], number | string | null>
  return {
    ...values,
    ...unitPrices,
    platform: group.platform,
    profit_min_margin_percent: profitDecimalToPercent(group.profit_min_margin),
    profit_safety_buffer_percent: profitDecimalToPercent(group.profit_safety_buffer),
    video_model_prices: createVideoModelPricesForm(group.video_model_prices),
    model_pricing: (group.model_pricing ?? []).map((p, i) => modelRow(i, p)),
  }
}

export type GroupPriceDraft = ReturnType<typeof groupPriceDraft>

export function groupPricePatch(initial: GroupPriceDraft, draft: GroupPriceDraft): UpdateGroupRequest {
  const patch: UpdateGroupRequest = {}
  for (const key of scalarKeys) {
    if (initial[key] !== draft[key]) Object.assign(patch, { [key]: draft[key] })
  }
  for (const key of prices) {
    const value = toNullableNumber(draft[key])
    // nil means leave unchanged, negative means restore default. Zero is a real free price.
    if (initial[key] !== value) patch[key] = value ?? -1
  }
  for (const key of ['profit_min_margin', 'profit_safety_buffer'] as const) {
    const field = `${key}_percent` as const
    if (draft[field] !== initial[field]) patch[key] = profitPercentToDecimal(draft[field])
  }
  if (!same(initial.video_model_prices, draft.video_model_prices)) {
    patch.video_model_prices = serializeVideoModelPrices(draft.video_model_prices)
  }
  if (!same(initial.model_pricing, draft.model_pricing)) {
    patch.model_pricing = draft.model_pricing.map(row => entryToAPI(row, draft.platform))
  }
  return patch
}
