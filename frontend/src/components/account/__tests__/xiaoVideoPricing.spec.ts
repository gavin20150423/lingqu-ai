import { describe, expect, it } from 'vitest'

import {
  createXiaoVideoPricingRule,
  normalizeXiaoVideoPricing,
  readXiaoVideoPricing,
  validateXiaoVideoPricing,
  type XiaoVideoPricingRule
} from '../xiaoVideoPricing'

function rule(overrides: Partial<XiaoVideoPricingRule> = {}): XiaoVideoPricingRule {
  return {
    model: 'seedance-2.0',
    resolution: '720p',
    price_per_second: 0.12,
    audio_price_per_second: 0.03,
    default_resolution: true,
    default_duration: 8,
    ...overrides
  }
}

describe('xiaoVideoPricing', () => {
  it('creates an editable empty rule and recovers from missing stored data', () => {
    expect(createXiaoVideoPricingRule()).toEqual({
      model: '',
      resolution: '',
      cost_per_unit: '',
      price_per_second: 0,
      audio_price_per_second: 0,
      default_resolution: true,
      default_duration: 4
    })
    expect(readXiaoVideoPricing(undefined)).toEqual([createXiaoVideoPricingRule()])
  })

  it('normalizes strings and numeric input before submission', () => {
    const stored = { ...rule(), model: ' seedance-public ', resolution: ' 1080p ', cost_per_unit: '0.5' }
    expect(normalizeXiaoVideoPricing(readXiaoVideoPricing([stored]))).toEqual([
      rule({ model: 'seedance-public', resolution: '1080p', cost_per_unit: 0.5 })
    ])
  })

  it.each([undefined, null, '', '  '])('keeps a missing cost (%s) separate from legacy amounts', (cost) => {
    const rules = readXiaoVideoPricing([{ ...rule(), cost_per_unit: cost }])
    expect(rules[0].cost_per_unit).toBe('')
    expect(validateXiaoVideoPricing(rules)).toBeNull()
    expect(normalizeXiaoVideoPricing(rules)).toEqual([rule()])
    expect(normalizeXiaoVideoPricing(rules)[0]).not.toHaveProperty('cost_per_unit')
  })

  it('accepts arbitrary models, resolutions and explicit zero costs', () => {
    const zero = rule({ model: 'custom-public-model', resolution: 'portrait-hd', billing_unit: 'per_request', cost_per_unit: 0 })
    const rules = readXiaoVideoPricing([zero])
    expect(validateXiaoVideoPricing(rules)).toBeNull()
    expect(normalizeXiaoVideoPricing(rules)).toEqual([zero])
  })

  it('does not turn a quoted cost into a historical price for new specifications', () => {
    const rules = readXiaoVideoPricing([{ model: 'video', resolution: '720p', default_duration: 4, cost_per_unit: 0.18 }])
    expect(validateXiaoVideoPricing(rules)).toBeNull()
    expect(normalizeXiaoVideoPricing(rules)[0]).toMatchObject({ cost_per_unit: 0.18, price_per_second: 0, audio_price_per_second: 0 })
  })

  it.each([
    { rules: [] as XiaoVideoPricingRule[], expected: 'required' },
    { rules: [rule({ model: '' })], expected: 'modelRequired' },
    { rules: [rule({ resolution: '' })], expected: 'resolutionRequired' },
    { rules: [rule({ price_per_second: -1 })], expected: 'priceInvalid' },
    { rules: [rule({ cost_per_unit: -0.01 })], expected: 'costInvalid' },
    { rules: [rule({ cost_per_unit: Number.NaN })], expected: 'costInvalid' },
    { rules: [rule({ cost_per_unit: Number.POSITIVE_INFINITY })], expected: 'costInvalid' },
    { rules: readXiaoVideoPricing([{ ...rule(), cost_per_unit: false }]), expected: 'costInvalid' },
    { rules: [rule({ audio_price_per_second: Number.NaN })], expected: 'audioPriceInvalid' },
    { rules: [rule({ default_duration: 0 })], expected: 'durationInvalid' },
    { rules: [rule(), rule()], expected: 'duplicateRule' },
    {
      rules: [rule(), rule({ resolution: '1080p' })],
      expected: 'multipleDefaults'
    },
    {
      rules: [
        rule({ default_resolution: false }),
        rule({ resolution: '1080p', default_resolution: false })
      ],
      expected: 'defaultRequired'
    }
  ])('rejects invalid pricing with $expected', ({ rules, expected }) => {
    expect(validateXiaoVideoPricing(rules)).toBe(expected)
  })
})
