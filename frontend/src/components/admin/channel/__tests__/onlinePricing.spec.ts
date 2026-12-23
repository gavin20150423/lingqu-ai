import { describe, expect, it } from 'vitest'
import { compareOffer, mergeOffers, readCatalog } from '../onlinePricing'
import type { PricingFormEntry } from '../types'

const base = { input: 0.15, output: 0.6, cache_read: 0.003 }
const peak = {
  name: 'peak', weekdays: [1, 2, 3, 4, 5], hours: ['01:00-04:00', '06:00-10:00'],
  input: 0.3, output: 1.2, cache_read: 0.006
}
const schedule = { timezone: 'UTC', fallback: 'off_peak', windows: [peak] }
const tier = (size: number) => ({ tier: { type: 'context', size }, input: 2, output: 8 })
function offers(cost: unknown, id = 'deepseek-flash') {
  return readCatalog({ deepseek: { models: { [id]: { cost } } } }).providers.get('deepseek')!
}
const entry = (models: string[]): PricingFormEntry => ({
  models, billing_mode: 'token', input_price: 1, output_price: 4, cache_read_price: 0.1,
  cache_write_price: 2, cache_write_1h_price: 3, cache_write_12h_price: 5,
  image_input_price: 6, image_output_price: null, reasoning_effort_multipliers: { high: 2 },
  per_request_price: null, intervals: [],
  time_pricing: { timezone: 'UTC', weekdays_only: false,
    periods: [{ start_time: '10:00:00', end_time: '11:00:00', multiplier: 1.5 }] }
})

describe('Online pricing catalog', () => {
  it('keeps USD and CNY quotes in their original per-million units', () => {
    const rows = offers({ ...base, currency_options: { CNY: { input: 1, output: 4, cache_read: 0.02 } } })
    expect(rows.map(r => r.currency)).toEqual(['USD', 'CNY'])
    expect(rows.map(r => {
      const price = compareOffer(r, []).price!
      return [price.input_price, price.output_price, price.cache_read_price]
    })).toEqual([[0.15, 0.6, 0.003], [1, 4, 0.02]])
    expect(mergeOffers(rows, [])).toBeUndefined()
  })

  it('converts both UTC weekday peaks to Beijing time without relying on the local template', () => {
    const row = offers({ ...base, schedule })[0]!
    const result = compareOffer(row, [])
    expect(result.localPeak).toBe(false)
    expect(result.price?.time_pricing).toEqual({
      timezone: 'Asia/Shanghai', weekdays_only: true, periods: [
        { start_time: '09:00:00', end_time: '12:00:00', multiplier: 2 },
        { start_time: '14:00:00', end_time: '18:00:00', multiplier: 2 }
      ]
    })
    expect(compareOffer(offers(base)[0]!, []).localPeak).toBe(true)
    const existing = { ...entry(['deepseek-flash']), time_pricing: { timezone: 'UTC', weekdays_only: false, periods: [] } }
    expect(compareOffer(offers(base)[0]!, [existing]).price?.time_pricing.periods).toEqual([])
    expect(compareOffer({ ...offers(base)[0]!, provider:'minimax' }, []).localPeak).toBe(false)
    expect(compareOffer(offers(base, 'deepseek-unknown')[0]!, []).price?.time_pricing.periods).toEqual([])
  })

  it('blocks incompatible peak ratios and weekday windows that shift to the next day', () => {
    for (const change of [{ output: 1.5 }, { cache_read: 0.009 }, { hours: ['15:00-18:00'] }]) {
      const rows = offers({ ...base, schedule: { ...schedule, windows: [{ ...peak, ...change }] } })
      expect(compareOffer(rows[0]!, []).issue).toBe('schedule')
      expect(mergeOffers(rows, [])).toBeUndefined()
    }
  })

  it('uses explicit context thresholds and rejects ambiguous or unordered tiers', () => {
    const legacy = { ...base, context_over_200k: { input: 2, output: 8 } }
    const rows = offers({ ...legacy, tiers: [tier(524288), { ...tier(1048576), input: 3 }] }, 'long-context')
    expect(mergeOffers(rows, [])?.[0]?.intervals).toMatchObject([
      { min_tokens: 524288, max_tokens: 1048576, input_price: 2 },
      { min_tokens: 1048576, max_tokens: null, input_price: 3 }
    ])
    for (const cost of [legacy, { ...base, tiers: [tier(500), tier(300)] }, { ...base, schedule, tiers: [tier(500)] }]) {
      expect(compareOffer(offers(cost)[0]!, []).issue).toBe('tiers')
    }
  })

  it('never substitutes zero for missing, invalid or unsupported prices', () => {
    for (const cost of [{ input: 1 }, { output: 2 }, { ...base, input: 0 }, { ...base, output: 0 }, { ...base, input: 'unknown' }]) {
      const rows = offers(cost)
      expect(compareOffer(rows[0]!, []).issue).toBe('amount')
      expect(mergeOffers(rows, [])).toBeUndefined()
    }
    for (const cost of [undefined, {}, { ...base, currency: 'EUR' }]) expect(() => offers(cost)).toThrow()
    expect(() => readCatalog({ unknown: { models: { model: { cost: base } } } })).toThrow()
    expect(compareOffer(offers({ ...base, reasoning: 1 })[0]!, []).issue).toBe('reasoning')
    expect(compareOffer(offers({ input: 1, output: 2 })[0]!, []).price)
      .toMatchObject({ cache_read_price: null, cache_write_price: null })
  })

  it('splits shared entries, preserving custom hours, model spelling and unspecified rates', () => {
    const old = entry(['other', 'DeepSeek-Flash'])
    const rows = offers({ input: 1.5, output: 5 })
    const updated = mergeOffers(rows, [old])!
    expect(updated).toEqual([
      { ...old, models: ['other'] },
      { ...old, models: ['DeepSeek-Flash'], input_price: 1.5, output_price: 5 }
    ])
    expect(old).toEqual(entry(['other', 'DeepSeek-Flash']))
    expect(compareOffer(rows[0]!, updated).same).toBe(true)
    expect(mergeOffers(rows, updated)).toBeUndefined()
  })

  it('blocks the entire batch on wildcard, per-request or existing tier conflicts', () => {
    const row = offers(base)[0]!
    const additional = offers(base, 'another')[0]!
    const conflicts: [PricingFormEntry, string][] = [
      [entry(['deepseek-*']), 'wildcard'],
      [{ ...entry([row.id]), billing_mode: 'per_request' }, 'advanced'],
      [mergeOffers(offers({ ...base, tiers: [tier(524288)] }), [])![0]!, 'advanced']
    ]
    for (const [conflict, issue] of conflicts) {
      expect(compareOffer(row, [conflict]).issue).toBe(issue)
      expect(mergeOffers([additional, row], [conflict])).toBeUndefined()
    }
  })
})
