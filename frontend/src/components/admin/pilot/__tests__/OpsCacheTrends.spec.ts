import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import OpsCacheTrends from '../OpsCacheTrends.vue'

vi.mock('../api', () => ({ pilotGet: vi.fn() }))
vi.mock('vue-chartjs', () => ({ Line: { name: 'Line', props: ['data', 'options'], template: '<div />' } }))

describe('分组缓存趋势', () => {
  it('显示分组的小时极值，并区分无输入与零命中', async () => {
    const a = {
      group_id: '1', group_name: '分组一', requests_24h: 12, requests_today: 4,
      input_tokens_24h: 10, read_tokens_24h: 30, cache_creation_tokens_24h: 0,
      input_tokens_today: 10, read_tokens_today: 10, cache_creation_tokens_today: 0,
      cache_hit_rate_24h: 75, min_cache_hit_rate_24h: 25, max_cache_hit_rate_24h: 100,
      cache_hit_rate_today: 50, min_cache_hit_rate_today: 25, max_cache_hit_rate_today: 60,
      hourly: [{ at: '2026-09-01T12:00:00+08:00', input_tokens: 10, output_tokens: 3, read_tokens: 0,
        cache_creation_tokens: 0, cache_hit_rate: 0, requests: 1, cache_hits: 0 }]
    }
    const b = { ...a, group_id: '2', group_name: '分组二', requests_today: 0, read_tokens_today: 0,
      input_tokens_today: 0, hourly: [{ ...a.hourly[0], input_tokens: 0 }] }
    const wrapper = mount(OpsCacheTrends, { props: { groups: [a, b] } })
    const series = () => wrapper.getComponent({ name: 'Line' }).props('data').datasets
    expect(wrapper.text()).toContain('最高 100% · 最低 25%')
    expect(wrapper.text()).toContain('最高 60% · 最低 25%')
    expect(wrapper.text()).toContain('暂无输入')
    expect(series()[0].data).toEqual([10])
    expect(series()[4].data).toEqual([0])
    await wrapper.findAll('button')[1].trigger('click')
    expect(series()[4].data).toEqual([null])
    await wrapper.get('input').setValue('分组一')
    expect(series()[0].data).toEqual([10])
    await wrapper.setProps({ groups: [] })
    expect(wrapper.text()).toContain('近 24 小时暂无可用的分组缓存数据')
    expect(wrapper.find('input').exists()).toBe(false)
    wrapper.unmount()
  })
})
