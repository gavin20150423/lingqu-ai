import { enableAutoUnmount, flushPromises, shallowMount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { AdminGroup } from '@/types'
import type { Channel } from '@/api/admin/channels'
import type { ModelPricePlan } from '@/api/admin/priceCenter'
import PriceSimulation from '../PriceSimulation.vue'

const { post, locale } = vi.hoisted(() => ({ post: vi.fn(), locale: { value: 'zh-CN' } }))
vi.mock('@/api/client', () => ({ apiClient: { post } }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ locale }) }))
enableAutoUnmount(afterEach)

const group = '[data-testid="simulation-group"]'
const account = '[data-testid="simulation-account"]'
const date = '[data-testid="simulation-at"]'
const input = '[data-testid="simulation-input"]'
const run = '[data-testid="simulation-run"]'
const plan = {
  model: 'local-model', platform: 'openai', sale: 1.2, purchase: 0.6,
  base: { time_pricing: { timezone: 'Asia/Shanghai', weekdays_only: true,
    periods: [{ start_time: '09:00:00', end_time: '12:00:00', multiplier: 2 }] } },
} as ModelPricePlan
const row = {
  model: 'local-model', income: 0.012, cost: 0.015, profit: -0.003, group_rate: 0.8, group_peak: 1.5, model_peak: 2,
  cost_peak: 2, account_id: 88, account_name: 'pool', account_rate: 1.2, group_override: false,
}
function render(plans = [plan]) {
  return shallowMount(PriceSimulation, { props: {
    plans,
    channel: { id: 13, group_ids: [9, 10, 11] } as Channel,
    groups: [
      { id: 8, name: 'another channel', platform: 'openai', rate_multiplier: 1 },
      { id: 9, name: 'wrong platform', platform: 'gemini', rate_multiplier: 2 },
      { id: 10, name: 'open', platform: 'openai', rate_multiplier: 0.8 },
      { id: 11, name: 'mixed', platform: 'composite', rate_multiplier: 1 },
    ] as AdminGroup[],
    accounts: [
      { id: 88, name: 'pool', rate: 1.2, groups: [10] },
      { id: 89, name: 'mixed account', rate: 0.8, groups: [11] },
      { id: 90, name: 'other provider', rate: 1, platform: 'gemini', groups: [10, 11] },
    ],
  } })
}

describe('PriceSimulation', () => {
  beforeEach(() => {
    post.mockReset()
    locale.value = 'zh-CN'
  })

  it('posts only on demand and renders the server quote, stacked rates and negative profit', async () => {
    post.mockResolvedValue({ data: [row] })
    const wrapper = render()
    expect(wrapper.findAll(group + ' option')).toHaveLength(2)
    expect(wrapper.get(account).text()).not.toContain('mixed account')
    expect(wrapper.get(account).text()).not.toContain('other provider')
    await wrapper.get(account).setValue('88')
    await wrapper.get(date).setValue('2026-08-24T10:10:05')
    await wrapper.get(input).setValue('12345')
    await wrapper.get('[data-testid="simulation-read"]').setValue('150')
    await wrapper.get('[data-testid="simulation-write"]').setValue('25')
    expect(post).not.toHaveBeenCalled()
    await wrapper.get(run).trigger('click')
    await flushPromises()
    expect(post).toHaveBeenCalledTimes(1)
    expect(post.mock.calls[0].slice(0, 2)).toEqual(['/admin/price-center/simulate', {
      channel_id: 13, group_id: 10, account_id: 88, plans: [plan], at: '2026-08-24T02:10:05.000Z',
      input: 12345, output: 1000, read: 150, write: 25,
    }])
    expect(wrapper.get('.rates').text()).toContain('两项时段叠加 ×3')
    expect(wrapper.get('.account').text()).toContain('pool #88')
    expect(wrapper.get('.loss').text()).toBe('-0.003')
    await wrapper.get(group).setValue('11')
    expect(wrapper.find('.results').exists()).toBe(false)
    expect((wrapper.get(account).element as HTMLSelectElement).value).toBe('0')
    expect(wrapper.get(account).text()).toContain('mixed account')
  })

  it('picks a weekday in the configured price zone, including a discount and a second-precision peak', async () => {
    post.mockResolvedValue({ data: [row] })
    const custom = { ...plan, base: { ...plan.base, time_pricing: {
      timezone: 'UTC', weekdays_only: true, periods: [
        { start_time: '01:00:01', end_time: '01:00:02', multiplier: 2.5 },
        { start_time: '04:00', end_time: '06:00', multiplier: 0.5 },
      ],
    } } }
    const wrapper = render([custom])
    await wrapper.get(date).setValue('2026-08-23T10:00') // Sunday
    await wrapper.get('[data-testid="simulation-peak"]').trigger('click')
    await wrapper.get(run).trigger('click')
    await flushPromises()
    expect(post.mock.calls[0][1].at).toBe('2026-08-24T01:00:01.000Z')
    await wrapper.get('[data-testid="simulation-offpeak"]').trigger('click')
    await wrapper.get(run).trigger('click')
    await flushPromises()
    expect(post.mock.calls[1][1].at).toBe('2026-08-24T05:00:00.000Z')
  })

  it('distinguishes a missing cost from an explicit zero and indicates group overrides in a batch', async () => {
    locale.value = 'en-US'
    post.mockResolvedValue({ data: [
      { ...row, account_id: 0, group_override: true, model_peak: 1, cost: null, profit: null },
      { ...row, model: 'free', cost: 0, profit: 0.012 },
    ] })
    const wrapper = render([plan, { ...plan, model: 'free' }])
    await wrapper.get(run).trigger('click')
    await flushPromises()
    expect(post.mock.calls[0][1].plans).toHaveLength(2)
    const rows = wrapper.findAll('.result')
    expect(rows[0].text()).toContain('Group default')
    expect(rows[0].text()).toContain('Group price overrides channel')
    expect(rows[0].text()).toContain('Cost unavailable')
    expect(rows[0].text()).toContain('Unknown')
    expect(rows[1].findAll('.numbers b').map(el => el.text())).toEqual(['0.012', '0', '0.012'])
  })

  it('rejects invalid token counts and drops a late response after inputs change', async () => {
    let finish!: (value: { data: typeof row[] }) => void
    post.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    const wrapper = render()
    for (const value of ['-1', '', '2.5', '2147483648']) {
      await wrapper.get(input).setValue(value)
      expect(wrapper.get(run).attributes('disabled')).toBeDefined()
    }
    await wrapper.get(input).setValue('500')
    await wrapper.get(run).trigger('click')
    await wrapper.get(input).setValue('600')
    expect(post.mock.calls[0][2].signal.aborted).toBe(true)
    finish({ data: [row] })
    await flushPromises()
    expect(wrapper.find('.results').exists()).toBe(false)
    post.mockRejectedValueOnce(new Error('failed'))
    await wrapper.get(run).trigger('click')
    await flushPromises()
    expect(wrapper.get('[role=alert]').text()).toContain('试算失败')
    await wrapper.setProps({ plans: [] })
    expect(wrapper.find('details').exists()).toBe(false)
  })
})
