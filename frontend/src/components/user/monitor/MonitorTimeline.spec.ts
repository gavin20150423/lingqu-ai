import { mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'

import type { MonitorTimelinePoint } from '@/api/channelMonitor'
import MonitorTimeline from './MonitorTimeline.vue'

vi.mock('vue-i18n', () => ({
  useI18n: () => ({ t: (key: string, params?: { n?: number }) => `${key}:${params?.n ?? ''}` }),
}))

function point(checkedAt: string, status: MonitorTimelinePoint['status'] = 'operational'): MonitorTimelinePoint {
  return {
    status,
    latency_ms: 120,
    ping_latency_ms: 8,
    checked_at: checkedAt,
  }
}

describe('MonitorTimeline', () => {
  afterEach(() => vi.useRealTimers())

  it('keeps an old probe result visible instead of expiring it as idle', () => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-08-05T10:00:00Z'))

    const wrapper = mount(MonitorTimeline, {
      props: {
        buckets: [point('2026-07-25T02:18:00Z')],
        countdownSeconds: 60,
        length: 3,
      },
    })

    const bars = wrapper.findAll('.monitor-timeline__bar')
    expect(bars).toHaveLength(1)
    expect(bars[0].classes()).toContain('monitor-timeline__bar--ok')
    expect(wrapper.text()).not.toContain('空闲')
  })

  it('renders exactly one bar for each real probe result', () => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-08-05T10:00:00Z'))

    const wrapper = mount(MonitorTimeline, {
      props: {
        buckets: [
          point('2026-08-05T09:30:00Z'),
          point('2026-08-05T09:45:00Z', 'failed'),
        ],
        countdownSeconds: 60,
        length: 3,
      },
    })

    const bars = wrapper.findAll('.monitor-timeline__bar')
    expect(bars).toHaveLength(2)
    expect(bars[0].classes()).toContain('monitor-timeline__bar--ok')
    expect(bars[1].classes()).toContain('monitor-timeline__bar--bad')
  })

  it('spreads only actual observations across the chart and presents seconds for longer requests', async () => {
    const wrapper = mount(MonitorTimeline, {
      props: {
        countdownSeconds: 0,
        buckets: [
          { ...point('2026-08-05T09:46:00Z'), latency_ms: 12031 },
          { ...point('2026-08-05T09:45:00Z', 'error'), latency_ms: null },
        ],
      },
    })

    expect(wrapper.get('.monitor-timeline__bars').attributes('style')).toContain('repeat(2,')
    const bars = wrapper.findAll('.monitor-timeline__bar')
    expect(bars[0].attributes('aria-label')).toContain('异常')
    expect(bars[0].attributes('aria-label')).not.toContain('毫秒')
    await bars[1].trigger('mouseenter')
    expect(wrapper.get('[role="tooltip"]').text()).toContain('12.03 秒')
  })

  it('allows keyboard inspection and does not join samples across a missing measurement', async () => {
    const wrapper = mount(MonitorTimeline, {
      props: {
        countdownSeconds: 0,
        buckets: [
          { ...point('2026-08-05T09:43:00Z'), latency_ms: 3200 },
          { ...point('2026-08-05T09:44:00Z', 'error'), latency_ms: null, ping_latency_ms: null },
          { ...point('2026-08-05T09:45:00Z'), ping_latency_ms: 2100 },
        ],
      },
    })
    expect(wrapper.findAll('.plot .dot')).toHaveLength(4)
    const slider = wrapper.get('[role="slider"]')
    await slider.trigger('focus')
    expect(wrapper.get('[role="tooltip"]').text()).toContain('2.10 秒')
    await slider.trigger('keydown.left')
    expect(wrapper.get('[role="tooltip"]').text()).toContain('异常')
    expect(slider.attributes('aria-valuenow')).toBe('2')
    await slider.trigger('keydown.home')
    expect(wrapper.get('[role="tooltip"]').text()).toContain('3.20 秒')
    await slider.trigger('keydown.esc')
    expect(wrapper.find('[role="tooltip"]').exists()).toBe(false)
  })

  it('keeps the latest checks inspectable without drawing a graph in each table row', async () => {
    const wrapper = mount(MonitorTimeline, {
      props: {
        compact: true, countdownSeconds: 0, length: 2,
        buckets: [
          point('2026-08-05T09:46:00Z', 'error'),
          point('2026-08-05T09:44:00Z'),
          point('2026-08-05T09:45:00Z', 'degraded'),
        ],
      },
    })
    expect(wrapper.find('.plot').exists()).toBe(false)
    expect(wrapper.find('.monitor-timeline__meta').exists()).toBe(false)
    expect(wrapper.findAll('.monitor-timeline__bar')).toHaveLength(2)
    const slider = wrapper.get('[role="slider"]')
    await slider.trigger('focus')
    expect(wrapper.get('[role="tooltip"]').text()).toContain('异常')
    await slider.trigger('keydown.left')
    expect(wrapper.get('[role="tooltip"]').text()).toContain('波动')
  })

  it('shows a probe-specific empty state before the first check', () => {
    const wrapper = mount(MonitorTimeline, {
      props: {
        buckets: [],
        countdownSeconds: 60,
        length: 3,
      },
    })

    expect(wrapper.findAll('.monitor-timeline__bar')).toHaveLength(0)
    expect(wrapper.text()).toContain('monitorCommon.noProbeResults')
  })
})
