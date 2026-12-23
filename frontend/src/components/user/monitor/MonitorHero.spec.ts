import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import type { UserMonitorView } from '@/api/channelMonitor'
import MonitorHero from './MonitorHero.vue'

function renderSummary(statuses: string[] = []) {
  const autoRefresh = {
    enabled: ref(true),
    intervalSeconds: ref(60),
    countdown: ref(60),
    fetching: ref(false),
    intervals: [30, 60, 120],
    setEnabled: vi.fn(),
    setInterval: vi.fn(),
    start: vi.fn(),
    stop: vi.fn(),
    resetCountdown: vi.fn(),
  }
  const wrapper = mount(MonitorHero, {
    props: {
      items: statuses.map(primary_status => ({ primary_status } as UserMonitorView)),
      loading: false,
      loadFailed: false,
      updatedAt: '',
      autoRefresh,
    },
  })
  return { wrapper, autoRefresh }
}

describe('channel service summary', () => {
  it('offers a filter per state and lets users return to all channels', async () => {
    const { wrapper } = renderSummary(['operational', 'error', 'degraded', ''])
    await wrapper.get('[data-state="critical"] button').trigger('click')
    await wrapper.setProps({ filter: 'critical' })
    expect(wrapper.get('[data-state="critical"] button').attributes('aria-pressed')).toBe('true')
    expect(wrapper.get('dl dd').text()).toBe('4')
    await wrapper.get('dl button').trigger('click')
    expect(wrapper.emitted('filter')).toEqual([['critical'], ['']])
  })

  it('distinguishes waiting for data from an unavailable status feed', async () => {
    const { wrapper } = renderSummary()
    expect(wrapper.get('h1').text()).toContain('暂无')
    expect(wrapper.find('dl').exists()).toBe(false)
    await wrapper.setProps({ loadFailed: true })
    expect(wrapper.get('h1').text()).toContain('无法更新')
    await wrapper.get('button').trigger('click')
    expect(wrapper.emitted('refresh')).toHaveLength(1)
  })

  it('does not count an empty status as a failure or report full availability', () => {
    const { wrapper } = renderSummary(['operational', ''])
    expect(wrapper.get('h1').text()).toContain('1 个待检测')
    expect(wrapper.get('dl [data-state="critical"] dd').text()).toBe('0')
  })

  it('reports actual failures separately from degraded channels and changes the refresh interval', async () => {
    const { wrapper, autoRefresh } = renderSummary(['operational', 'degraded', 'failed', 'error'])
    expect(wrapper.get('h1').text()).toContain('2 个渠道最近一次检测异常')
    expect(wrapper.get('dl [data-state="warning"] dd').text()).toBe('1')
    await wrapper.get('select').setValue('120')
    expect(autoRefresh.setInterval).toHaveBeenCalledWith(120)
    await wrapper.get('select').setValue('0')
    expect(autoRefresh.setEnabled).toHaveBeenLastCalledWith(false)
  })
})
