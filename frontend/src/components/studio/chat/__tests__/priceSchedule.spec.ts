import { afterEach, describe, expect, it, vi } from 'vitest'
import { defineComponent, h } from 'vue'
import { mount } from '@vue/test-utils'
import type { UserSupportedModelPricing } from '@/api/channels'
import { quote } from '../catalog'
import ChatPriceSchedule from '../ChatPriceSchedule.vue'
import { makeChatTariff, tariffAt, useCurrentTariff } from '../priceSchedule'

const pricing: UserSupportedModelPricing = {
  billing_mode: 'token', input_price: 1e-6, output_price: 3e-6, intervals: [],
  cache_read_price: 0, cache_write_price: null, image_input_price: null, image_output_price: null, per_request_price: null
}
const schedule = {
  timezone: 'Asia/Shanghai', weekdays_only: true,
  periods: [
    { start_time: '09:00', end_time: '12:00', multiplier: 2 },
    { start_time: '14:00', end_time: '18:00', multiplier: 2 }
  ]
}
const model = { pricing, time_pricing: schedule }
const billing = { effective_rate_multiplier: 1.5 }
const monday = (hhmmss:string) => Date.parse('2026-01-05T'+hhmmss+'+08:00')
afterEach(()=>{ vi.useRealTimers() })

describe('token schedule in chat', () => {
  it('shows all complementary times and prices, using group and model rates once', () => {
    const tariff = makeChatTariff(model, billing, 0)!
    const current = tariffAt(tariff, monday('09:00:00'))
    const wrapper = mount(ChatPriceSchedule, { props: { tariff, current } })
    expect(wrapper.text()).toContain('北京时间 · 仅工作日')
    expect(wrapper.get('.active').text()).toContain('高峰 2×当前周一至五 09:00–12:00、14:00–18:00')
    expect(wrapper.get('.active').text()).toContain('输入 $3输出 $9缓存读取 $0')
    expect(wrapper.text()).toContain('00:00–09:00、12:00–14:00、18:00–24:00，周末全天')
    expect(wrapper.text()).toContain('输入 $1.5输出 $4.5')
    expect(quote({id:'demo',tariff,average:200},1e6,1e6,current)).toBe('高峰 · 约 $12')
    wrapper.unmount()
  })

  it('follows half-open periods, local weekends, and server clock offset', () => {
    const tariff = makeChatTariff(model, billing, 1000)!
    expect(tariffAt(tariff, monday('08:59:59')).multiplier).toBe(2)
    expect(tariffAt(tariff, monday('11:59:59')).multiplier).toBe(1)
    expect(tariffAt(tariff, monday('13:59:59')).multiplier).toBe(2)
    expect(tariffAt(tariff, Date.parse('2026-01-10T01:03:00Z')).multiplier).toBe(1)
  })

  it('separates a subscription peak from the model schedule', () => {
    const tariff = makeChatTariff(model, {
      effective_rate_multiplier: 3, resolved_rate_multiplier: 1.5, peak_rate_enabled: true,
      peak_start: '02:00', peak_end: '03:00', timezone: 'UTC', peak_rate_multiplier: 2
    }, 0)!
    const estimate = (t:string) => quote({id:'m',tariff},1e6,1e6,tariffAt(tariff,monday(t)))
    expect(estimate('10:00:00')).toBe('高峰 · 约 $24')
    expect(estimate('11:00:00')).toBe('高峰 · 约 $12')
    expect(estimate('12:00:00')).toBe('低谷 · 约 $6')
  })

  it('handles discounted night windows ending at midnight and zero group rates', () => {
    const tariff = makeChatTariff({ pricing, time_pricing: {
      ...schedule, periods:[{start_time:'21:00:05',end_time:'00:00',multiplier:0.5}]
    }}, {effective_rate_multiplier:0}, 0)!
    expect(tariffAt(tariff, monday('21:00:04')).label).toBe('高峰')
    const current = tariffAt(tariff, monday('21:00:05'))
    expect(current.label).toBe('低谷')
    expect(quote({id:'m',tariff},1e6,1e6,current)).toBe('低谷 · 约 $0')
  })

  it('does not guess incomplete, invalid or tiered schedules', () => {
    const invalid = [
      { ...model, time_pricing:{...schedule,timezone:'Unknown/Time'} },
      { ...model, time_pricing:{...schedule,periods:[{start_time:'00:00',end_time:'00:00',multiplier:2}]} },
      { ...model, time_pricing:{...schedule,periods:[{start_time:'09:00',end_time:'10:00',multiplier:1.234}]} },
      { ...model, time_pricing:{...schedule,periods:[...schedule.periods,schedule.periods[0]]} },
      { ...model, pricing:{...pricing,output_price:null} },
      { ...model, pricing:{...pricing,intervals:[{...pricing,min_tokens:0,max_tokens:1000}]} },
      { pricing }
    ]
    for (const item of invalid) expect(makeChatTariff(item,billing,0)).toBeUndefined()
  })

  it('recalculates the visible quote at the boundary and releases the timer', async () => {
    vi.useFakeTimers()
    vi.setSystemTime(monday('11:59:59'))
    const tariff = makeChatTariff(model, billing, 0)!
    const wrapper = mount(defineComponent({
      setup() {
        const current = useCurrentTariff(()=>tariff)
        return ()=>h('div', quote({id:'m',tariff},1e6,1e6,current.value))
      }
    }))
    expect(wrapper.text()).toBe('高峰 · 约 $12')
    await vi.advanceTimersByTimeAsync(1000)
    expect(wrapper.text()).toBe('低谷 · 约 $6')
    wrapper.unmount()
    expect(vi.getTimerCount()).toBe(0)
  })
})
