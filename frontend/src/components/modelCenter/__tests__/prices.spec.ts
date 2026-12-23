import { describe, expect, it } from 'vitest'
import type { UserPricingInterval, UserSupportedModelPricing } from '@/api/channels'
import type { ModelPlazaGroup, PlazaModel } from '@/api/modelPlaza'
import { estimateCost, offerPrice, offerTiers, offerWindows } from '../prices'

const group: ModelPlazaGroup = {
  id: 1, name: '订阅', platform: 'openai', description: '', is_exclusive: false, models: [],
  subscription_type: 'subscription', rate_multiplier: 1.5,
  peak_rate_enabled: false, peak_start: '10:00', peak_end: '11:00', peak_rate_multiplier: 3,
  image_rate_independent: false, image_rate_multiplier: 1, video_rate_independent: false, video_rate_multiplier: 1,
  long_context_pricing_enabled: true
}
const standard: UserSupportedModelPricing = {
  billing_mode: 'token', input_price: 1e-6, output_price: 4e-6, cache_read_price: 0.1e-6,
  cache_write_price: null, cache_write_1h_price: 2e-6, cache_write_12h_price: 3e-6,
  image_input_price: null, image_output_price: null, per_request_price: null, intervals: []
}
function quote(p: Partial<UserSupportedModelPricing> = {}): PlazaModel {
  return { name: 'example', platform: 'openai', pricing: { ...standard, ...p }, official_pricing: null }
}
const model: PlazaModel = {
  ...quote(),
  time_pricing: {
    timezone: 'Asia/Shanghai', weekdays_only: true,
    periods: [
      { start_time: '14:00', end_time: '18:00', multiplier: 2 },
      { start_time: '09:00:00', end_time: '12:00:00', multiplier: 2 }
    ]
  }
}
function interval(min: number, max: number | null, options: Partial<UserPricingInterval>): UserPricingInterval {
  return {
    min_tokens: min, max_tokens: max, input_price: null, output_price: null,
    cache_read_price: null, cache_write_price: null, per_request_price: null, ...options
  }
}
const monday = (time: string) => new Date('2026-01-05T' + time + '+08:00')
const at = monday('10:00:00')

describe('user model prices', () => {
  it('uses the account rate instead of the public group rate and preserves zero prices', () => {
    expect(offerPrice(quote(), { ...group, user_rate_multiplier: 0 }, at)).toMatchObject({
      rate: 0, baseRate: 0, input: 0, read: 0, output: 0, write: null
    })
    expect(offerPrice(quote({ cache_read_price: 0 }), group, at)).toMatchObject({
      rate: 1.5, input: 1.5e-6, output: 6e-6, read: 0, write1h: 3e-6, write12h: 4.5e-6, perRequest: null
    })
  })

  it('does not use official reference prices as a fallback and does not assume an unknown component is free', () => {
    const unpriced = { ...quote(), pricing: null, official_pricing: standard }
    expect(offerPrice(unpriced, group, at).input).toBeNull()
    expect(estimateCost(unpriced, group, at, { input: 50 })).toBeNull()
    expect(estimateCost(quote(), group, at, { input: 1, write: 1 })).toBeNull()
    expect(estimateCost(quote({ cache_write_price: 0 }), group, at, { input: 1, write: 1 })).toBeCloseTo(1.5e-6, 12)
    expect(estimateCost(quote(), group, at, { output: -1 })).toBeNull()
    expect(estimateCost(quote(), group, at, { input: NaN })).toBeNull()
  })

  it('shows both weekday peaks, the entire off-peak complement and weekend fallback', () => {
    expect(offerWindows(model, group, at)).toEqual([
      { source: '模型', timezone: 'Asia/Shanghai', label: '高峰', times: '周一至五 09:00–12:00、14:00–18:00', multiplier: 2, active: true },
      { source: '模型', timezone: 'Asia/Shanghai', label: '低谷', times: '周一至五 00:00–09:00、12:00–14:00、18:00–24:00，周末全天', multiplier: 1, active: false }
    ])
    for (const [time, peak] of [['08:59:59', 1], ['09:00:00', 2], ['12:00:00', 1], ['14:00:00', 2], ['18:00:00', 1]] as const) {
      expect(offerPrice(model, group, monday(time)).peak).toBe(peak)
    }
    const weekend = new Date('2026-01-10T10:00:00+08:00')
    expect(offerPrice(model, group, weekend).peak).toBe(1)
    expect(offerWindows(model, group, weekend)[1].active).toBe(true)
  })

  it('separates subscription and model clocks, multiplying the active factors only once', () => {
    const subscribed = { ...group, peak_rate_enabled: true, user_rate_multiplier: 0.8 }
    expect(offerPrice(model, subscribed, at, '+08:00')).toMatchObject({
      baseRate: 0.8, modelPeak: 2, groupPeak: 3, peak: 6
    })
    expect(estimateCost(model, subscribed, at, { input: 1e6 }, 'Asia/Shanghai')).toBeCloseTo(4.8)
    expect(offerPrice(model, subscribed, monday('11:00:00')).peak).toBe(2)
    expect(offerPrice(model, subscribed, at, 'UTC').peak).toBe(2)
    expect(offerWindows(model, subscribed, at, '+08:00').filter(w => w.active).map(w => w.source)).toEqual(['模型', '订阅'])
    expect(offerPrice(model, { ...subscribed, peak_rate_multiplier: 0 }, at).rate).toBe(0)
    expect(offerPrice(model, { ...subscribed, subscription_type: 'standard' }, at).peak).toBe(2)
  })

  it('supports second-resolution discounts that end at midnight and ignores invalid windows', () => {
    const periods = [{ start_time: '20:00:01', end_time: '00:00', multiplier: 0.5 }]
    const discounted = { ...quote(), time_pricing: { timezone: 'Asia/Shanghai', periods } }
    expect(offerPrice(discounted, group, monday('20:00:00')).rate).toBe(1.5)
    expect(offerPrice(discounted, group, monday('20:00:01')).rate).toBe(0.75)
    expect(offerWindows(discounted, group, at)[1]).toMatchObject({ label: '低谷', times: '20:00:01–24:00' })
    expect(offerWindows({ ...discounted, time_pricing: { timezone: 'invalid/timezone', periods } }, group, at)).toEqual([])
    expect(offerWindows({ ...discounted, time_pricing: { timezone: 'UTC', periods: periods.concat(periods) } }, group, at)).toEqual([])
  })

  it('charges a whole request in the (min, max] band using input and caches only', () => {
    const high = interval(100, null, { input_multiplier: 2, output_price: 12e-6, cache_read_multiplier: 3, cache_write_price: 5e-6 })
    const low = interval(0, 100, { input_price: 0.5e-6, cache_read_price: 0 })
    const tiered = quote({ intervals: [high, low] })
    const prices = offerTiers(tiered, group, at)
    expect(prices.map(t => t.label)).toEqual(['≤100', '>100'])
    expect(offerPrice(tiered, group, at).input).toBeCloseTo(0.75e-6, 12)
    expect(prices[1]).toMatchObject({ input: 3e-6, output: 18e-6, tiered: true })
    expect(prices[1].read).toBeCloseTo(0.45e-6, 12)
    expect(estimateCost(tiered, group, at, { input: 99, read: 1, output: 500 })).toBeCloseTo((99 * 0.5 + 500 * 4) * 1.5e-6, 12)
    expect(estimateCost(tiered, group, at, { input: 99, read: 1, write: 1, output: 2 }))
      .toBeCloseTo((99 * 2 + 0.3 + 5 + 2 * 12) * 1.5e-6, 12)
    expect(tiered.pricing?.intervals[0]).toBe(high)
    expect(estimateCost({ ...tiered, long_context_basis: 'marginal' }, group, at, { input: 125 })).toBeNull()
    const flat = { ...group, long_context_pricing_enabled: false }
    expect(offerPrice(tiered, flat, at).tiered).toBe(false)
    expect(offerTiers(tiered, flat, at)).toEqual([])
    expect(estimateCost(tiered, flat, at, { input: 1000 })).toBeCloseTo(1000 * 0.5 * 1.5e-6, 12)
  })

  it('uses per-media rates, resolution prices and count without applying token peaks', () => {
    const options = { ...group, user_rate_multiplier: 0.8, peak_rate_enabled: true,
      image_rate_independent: true, image_rate_multiplier: 0.5, video_rate_independent: true, video_rate_multiplier: 2 }
    const image = quote({ billing_mode: 'image', intervals: [
      interval(0, null, { tier_label: '4K', per_request_price: 0.4 }),
      interval(0, null, { tier_label: '1K', per_request_price: 0.1 })
    ] })
    expect(offerPrice(image, options, at)).toMatchObject({ input: null, rate: 0.5, perRequest: 0.05, peak: 1 })
    expect(offerWindows(image, options, at)).toEqual([])
    expect(estimateCost(image, options, at, { count: 3 })).toBeNull()
    expect(estimateCost(image, options, at, { count: 3, tier: '4K' })).toBeCloseTo(0.6)
    expect(estimateCost(image, options, at, { count: 3, tier: '2K' })).toBeNull()
    expect(estimateCost(quote({ billing_mode: 'video', per_request_price: 0.2 }), options, at, { count: 4 })).toBeCloseTo(1.6)
    expect(offerPrice(quote({ billing_mode: 'per_request', per_request_price: 1 }), options, at).perRequest).toBe(0.8)
  })

  it('combines long-lived cache writes and the selected reasoning level with the active rate', () => {
    const m = { ...model, pricing: { ...standard, reasoning_effort_multipliers: { high: 1.25 } } }
    const usage = { input: 12, write1h: 10, write12h: 5 }
    const base = (12 + 10 * 2 + 5 * 3) * 1e-6 * 1.5 * 2
    expect(estimateCost(m, group, at, usage)).toBeCloseTo(base, 12)
    expect(estimateCost(m, group, at, { ...usage, effort: 'high' })).toBeCloseTo(base * 1.25, 12)
    expect(estimateCost(m, group, at, { ...usage, write1h: 0.5 })).toBeNull()
  })

  it('uses published video tariffs directly without group or peak multipliers and rounds per clip', () => {
    const m: PlazaModel = { ...model, pricing: null, video_tariffs: [
      { resolution: '720p', billing_unit: 'per_second', unit_price: 0.04, reference_video_multiplier: 1.25 },
      { resolution: '1080p', billing_unit: 'per_request', unit_price: 0.33333333, reference_video_multiplier: 1.5 }
    ] }
    const usage = { tier: '720p', count: 2, seconds: 5 }
    expect(estimateCost(m, group, at, usage)).toBeCloseTo(0.4)
    expect(estimateCost(m, group, at, { ...usage, referenceVideo: true })).toBeCloseTo(0.5)
    expect(estimateCost(m, group, at, { ...usage, referenceVideo: true, tier: '1080p' })).toBe(1)
    expect(estimateCost(m, group, at, { ...usage, seconds: 1.5 })).toBeNull()
    expect(estimateCost(m, group, at, { tier: '720p' })).toBeNull()
    expect(estimateCost(m, group, at, { tier: '4K' })).toBeNull()
  })
})
