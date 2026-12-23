import { describe, expect, it } from 'vitest'
import type { AdminGroup } from '@/types'
import {
  applyDrafts, baseSchedule, groupConflicts, presetDrafts, pricingMatch, scheduleToForm,
  supportsDeepSeekSchedule, validUnit
} from '../domesticPricing'
import { formTimePricingToAPI, mTokToPerToken, type PricingFormEntry } from '../types'

const schedule = () => baseSchedule('deepseek')
const first = () => presetDrafts('deepseek', [])[0]!
const entry = (models: string[]): PricingFormEntry => ({
  models, billing_mode: 'token', input_price: 4, output_price: 1, cache_read_price: 0.1,
  cache_write_price: 3, cache_write_1h_price: 5, reasoning_effort_multipliers: { high: 2 },
  image_input_price: 2, image_output_price: null, per_request_price: null, intervals: [],
  time_pricing: { timezone: 'UTC', weekdays_only: false, periods: [] }
})

describe('Domestic model pricing drafts', () => {
  it('preselects the two public IDs and converts site rates to per-token prices only once', () => {
    const entries = applyDrafts([], presetDrafts('deepseek', []), schedule())!
    expect(entries.map(e => e.models[0])).toEqual(['deepseek-flash', 'deepseek-v4-pro'])
    expect(entries.map(e => [e.input_price, e.output_price, e.cache_read_price].map(mTokToPerToken)))
      .toEqual([[1.5e-7, 6e-7, 3e-9], [6.6e-7, 1.98e-6, 2.2e-8]])
    expect(formTimePricingToAPI(entries[0]!.time_pricing)).toEqual({
      timezone: 'Asia/Shanghai', weekdays_only: true, periods: [
        { start_time: '09:00:00', end_time: '12:00:00', multiplier: 2 },
        { start_time: '14:00:00', end_time: '18:00:00', multiplier: 2 }
      ]
    })
    expect(entries[0]!.time_pricing.periods[0]).not.toBe(entries[1]!.time_pricing.periods[0])
  })

  it('does not infer a rate for unknown or mixed models', () => {
    expect(supportsDeepSeekSchedule(['deepseek-unknown'])).toBe(false)
    expect(supportsDeepSeekSchedule(['deepseek-flash', 'glm-5.3'])).toBe(false)
    expect(supportsDeepSeekSchedule(['deepseek-V4-flash', 'DeepSeek-V4-Pro'])).toBe(true)
    expect(supportsDeepSeekSchedule([])).toBe(false)
    expect(baseSchedule('kimi').enabled).toBe(false)
    expect(formTimePricingToAPI(scheduleToForm(baseSchedule('custom')))).toBeNull()
  })

  it('matches existing aliases only, preserving spelling, shared rules and secondary prices', () => {
    const old = [entry(['other', 'DeepSeek-V4-Flash']), entry(['Kimi-K3'])]
    const before = JSON.stringify(old)
    const rows = presetDrafts('deepseek', old)
    expect(rows.filter(r => r.selected).map(r => r.model)).toEqual(['deepseek-v4-flash'])
    const changed = applyDrafts(old, rows, schedule())!
    expect(JSON.stringify(old)).toBe(before)
    expect(changed[0]).toEqual({ ...old[0], models: ['other'] })
    expect(changed[1]).toMatchObject({
      models: ['DeepSeek-V4-Flash'], input_price: 0.15, cache_write_price: 3, cache_write_1h_price: 5,
      image_input_price: 2, reasoning_effort_multipliers: { high: 2 }
    })
    expect(changed[2]).toBe(old[1])
    expect(applyDrafts(changed, rows, schedule())).toEqual(changed)
  })

  it('rejects ambiguous drafts, wildcard collisions, tiered and request rules atomically', () => {
    const r = first()
    expect(pricingMatch(r, [], [r, { ...r, model: r.model.toUpperCase() }]).issue).toBe('duplicate')
    expect(pricingMatch({ ...r, model: 'deepseek-*' }, [], []).issue).toBe('model')
    expect(pricingMatch(r, [entry(['DEEPSEEK-*'])], [r]).issue).toBe('wildcard')
    const tiered = entry([r.model])
    tiered.intervals = [{} as PricingFormEntry['intervals'][number]]
    expect(pricingMatch(r, [tiered], [r]).issue).toBe('advanced')
    expect(applyDrafts([{ ...entry([r.model]), billing_mode: 'per_request' }], presetDrafts('deepseek', []), schedule())).toBeUndefined()
    expect(applyDrafts([], [{ ...r, selected: false }], schedule())).toBeUndefined()
    expect(applyDrafts([], [r, { ...r, model: 'another', input: '' }], schedule())).toBeUndefined()
    expect(applyDrafts([], [r, { ...r, input: '', selected: false }], schedule())).toHaveLength(1)
  })

  it('requires explicit zero for free items and preserves the supported precision', () => {
    for (const value of [0, '0', 0.000001, '0.003', '1.98']) expect(validUnit(value)).toBe(true)
    for (const value of ['', ' ', '-1', '1e5', '1.2.3', 0.0000001, Infinity, NaN]) expect(validUnit(value)).toBe(false)
  })

  it('rejects incomplete or overlapping periods and unsupported factors', () => {
    for (const multiple of [0, 1, 1.001, '', 'two']) expect(scheduleToForm({ ...schedule(), multiple })).toBeUndefined()
    for (const windows of [[], [{ start: '12:00', end: '12:00' }], [{ start: '00:00', end: '' }],
      [{ start: '23:00', end: '05:00' }], [...schedule().windows, { start: '11:00', end: '13:00' }]]) {
      expect(scheduleToForm({ ...schedule(), windows })).toBeUndefined()
    }
    expect(scheduleToForm({ ...schedule(), weekdays: false, multiple: '1.50', windows: [{ start: '22:00', end: '03:00' }] })?.periods)
      .toEqual([{ start_time: '00:00:00', end_time: '03:00:00', multiplier: 1.5 },
        { start_time: '22:00:00', end_time: '00:00:00', multiplier: 1.5 }])
  })

  it('identifies group overrides and possible stacking separately', () => {
    const group = { name: 'A', subscription_type: 'subscription', peak_rate_enabled: true,
      peak_rate_multiplier: 2, model_pricing: [{ models: ['DEEPSEEK-V4-*', 'glm-5.3'] }] } as AdminGroup
    expect(groupConflicts([group], ['deepseek-v4-pro', 'glm-5.3:fast', 'kimi-k3'])).toEqual([
      { name: 'A', shadowed: ['deepseek-v4-pro', 'glm-5.3:fast'], peak: 2 }
    ])
    expect(groupConflicts([group], ['deepseek-v4-pro'])[0]?.peak).toBeNull()
    expect(groupConflicts([{ ...group, subscription_type: 'standard' }], ['kimi-k3'])).toEqual([])
  })
})
