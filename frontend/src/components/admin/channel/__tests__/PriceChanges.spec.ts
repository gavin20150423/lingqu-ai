import { enableAutoUnmount, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { ChannelModelPricing, PricingInterval } from '@/api/admin/channels'
import type { PriceDelta } from '@/api/admin/priceCenter'
import PriceChanges from '../PriceChanges.vue'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ locale: { value: 'zh-CN' } }) }))
enableAutoUnmount(afterEach)

function price(overrides: Partial<ChannelModelPricing> = {}): ChannelModelPricing {
  return {
    models: ['model'], platform: 'openai', billing_mode: 'token',
    input_price: 2e-6, output_price: 6e-6, cache_read_price: 3e-9, cache_write_price: null,
    image_input_price: null, image_output_price: null, per_request_price: null, intervals: [], time_pricing: null,
    ...overrides
  }
}

function view(change: Partial<PriceDelta>) {
  const row: PriceDelta = {
    model: 'model', platform: 'openai', before: price(), after: price(), old_cost: price(), cost: price(), ...change
  }
  return mount(PriceChanges, { props: { changes: [row] } })
}

describe('PriceChanges', () => {
  it('compares sale and purchase units per million and warns only for below-cost rates', () => {
    const wrapper = view({
      after: price({ input_price: 3e-6, output_price: 3e-6, cache_write_1h_price: 1e-12 }),
      cost: price({ models: ['upstream'], input_price: 1e-6 })
    })
    const text = wrapper.text()
    for (const value of ['openai', 'upstream', '+50%', '−50%', '0.003', '写入 1h', '0.000001', '负毛利']) {
      expect(text).toContain(value)
    }
    expect(wrapper.findAll('.loss')).toHaveLength(1)
    expect(wrapper.find('button').exists()).toBe(false)
  })

  it('compares distinct boundaries, includes schedules and reports a missing purchase price', () => {
    const tier = (min: number) => ({ min_tokens: min, max_tokens: null, input_price: 8e-6 }) as PricingInterval
    const wrapper = view({
      before: price({ intervals: [tier(200000)] }),
      after: price({
        intervals: [tier(300000)],
        time_pricing: { timezone: 'Asia/Shanghai', weekdays_only: true,
          periods: [{ start_time: '09:00:00', end_time: '12:00:00', multiplier: 2 }] }
      }),
      cost: null
    })
    const text = wrapper.text()
    for (const value of ['(200000, 300000]', '> 300000', 'Asia/Shanghai', '周一至周五', '09:00–12:00 ×2', '采购价未配全']) {
      expect(text).toContain(value)
    }
    expect(wrapper.find('.loss').exists()).toBe(false)
  })
})
