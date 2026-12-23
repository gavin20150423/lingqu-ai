import { describe, expect, it } from 'vitest'
import type { Channel, ChannelModelPricing } from '@/api/admin/channels'
import { createPriceSection, describeChanges, pricePatch } from '../channelRules'

const sample = {
  platform: 'openai', models: ['legacy-*'], billing_mode: 'token',
  input_price: 1.12345678987654e-6, output_price: 1e-5, cache_write_price: 0,
  cache_read_price: null, image_input_price: null, image_output_price: null, per_request_price: null,
  intervals: [{
    min_tokens: 0, max_tokens: 4000, input_price: 3.121235678998765e-6, output_price: 0,
    cache_write_price: null, cache_read_price: 0, per_request_price: null,
    input_multiplier: null, output_multiplier: null, cache_write_multiplier: null, cache_read_multiplier: null,
    tier_label: 'first', sort_order: 7
  }],
  time_pricing: null, reasoning_effort_multipliers: { high: 1.85 }
} satisfies ChannelModelPricing

describe('Advanced price editor compatibility', () => {
  it('keeps other tiers, unknown fields and platform order even when editing a single tier', () => {
    const other = { ...sample, platform: 'retired', legacy: true }
    const channel = { model_pricing: [other, sample], version: 'test-version' } as unknown as Channel
    const draft = createPriceSection(channel, 'openai', [])
    expect(pricePatch(channel, [], draft, false)).toEqual({})
    draft.model_pricing[0].intervals[0].output_price = '1.5'
    const patch = pricePatch(channel, [], draft, false)
    expect(patch).toEqual({
      version: channel.version, model_pricing: [other, {
        ...sample, intervals: [{ ...sample.intervals[0], output_price: 1.5e-6 }]
      }]
    })
    expect(sample.intervals[0].output_price).toBe(0)
    expect(describeChanges(createPriceSection(channel, 'openai', []), draft)[0].title).toContain('legacy-*')
  })

  it('keeps cross-platform scope and order when editing one nested account rule', () => {
    const nested = { ...sample, platform: 'legacy', models: ['upstream'], billing_mode: 'image', per_request_price: 0.25, intervals: [] }
    const first = { account_ids: [12], group_ids: [], name: 'first', pricing: [nested] }
    const second = { account_ids: [12, 13], group_ids: [7], name: 'second', pricing: [sample, nested] }
    const channel = { account_stats_pricing_rules: [first, second] } as unknown as Channel
    const draft = createPriceSection(channel, 'openai', [])
    draft.account_stats_pricing_rules[0].pricing[1].per_request_price = '0.31'
    expect(pricePatch(channel, [], draft, false)).toEqual({
      account_stats_pricing_rules: [first, { ...second, pricing: [sample, { ...nested, per_request_price: 0.31 }] }]
    })
  })
})
