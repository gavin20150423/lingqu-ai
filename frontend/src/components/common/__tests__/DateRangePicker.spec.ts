import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { ref } from 'vue'

import DateRangePicker from '../DateRangePicker.vue'

const messages: Record<string, string> = {
  'dates.today': 'Today',
  'dates.yesterday': 'Yesterday',
  'dates.last24Hours': 'Last 24 Hours',
  'dates.last7Days': 'Last 7 Days',
  'dates.last14Days': 'Last 14 Days',
  'dates.last30Days': 'Last 30 Days',
  'dates.thisMonth': 'This Month',
  'dates.lastMonth': 'Last Month',
  'dates.startDate': 'Start Date',
  'dates.endDate': 'End Date',
  'dates.apply': 'Apply',
  'dates.selectDateRange': 'Select date range'
}

vi.mock('vue-i18n', () => ({
  useI18n: () => ({
    t: (key: string) => messages[key] ?? key,
    locale: ref('en')
  })
}))

const formatLocalDate = (date: Date): string => {
  const year = date.getFullYear()
  const month = String(date.getMonth() + 1).padStart(2, '0')
  const day = String(date.getDate()).padStart(2, '0')
  return `${year}-${month}-${day}`
}

describe('DateRangePicker', () => {
  it('uses last 24 hours as the default recognized preset', () => {
    const now = new Date()
    const yesterday = new Date(now.getTime() - 24 * 60 * 60 * 1000)

    const wrapper = mount(DateRangePicker, {
      props: {
        startDate: formatLocalDate(yesterday),
        endDate: formatLocalDate(now)
      },
      global: {
        stubs: {
          Icon: true,
          teleport: true
        }
      }
    })

    expect(wrapper.text()).toContain('Last 24 Hours')
  })

  it('emits range updates with last24Hours preset when applied', async () => {
    const now = new Date()
    const today = formatLocalDate(now)

    const wrapper = mount(DateRangePicker, {
      props: {
        startDate: today,
        endDate: today
      },
      global: {
        stubs: {
          Icon: true,
          teleport: true
        }
      }
    })

    await wrapper.find('.date-picker-trigger').trigger('click')
    const presetButton = wrapper.findAll('.date-picker-preset').find((node) =>
      node.text().includes('Last 24 Hours')
    )
    expect(presetButton).toBeDefined()

    await presetButton!.trigger('click')
    await wrapper.find('.date-picker-apply').trigger('click')

    const nowAfterClick = new Date()
    const yesterdayAfterClick = new Date(nowAfterClick.getTime() - 24 * 60 * 60 * 1000)
    const expectedStart = formatLocalDate(yesterdayAfterClick)
    const expectedEnd = formatLocalDate(nowAfterClick)

    expect(wrapper.emitted('update:startDate')?.[0]).toEqual([expectedStart])
    expect(wrapper.emitted('update:endDate')?.[0]).toEqual([expectedEnd])
    expect(wrapper.emitted('change')?.[0]).toEqual([
      {
        startDate: expectedStart,
        endDate: expectedEnd,
        preset: 'last24Hours'
      }
    ])
  })

  it('shifts the panel left near the right edge to fit both date fields', async () => {
    const wrapper = mount(DateRangePicker, {
      props: { startDate: '2026-12-01', endDate: '2026-12-02' },
      global: { stubs: { Icon: true, teleport: true } }
    })
    try {
      vi.spyOn(wrapper.element, 'getBoundingClientRect').mockReturnValue(
        new DOMRect(window.innerWidth - 124, 40, 100, 34)
      )
      await wrapper.get('.date-picker-trigger').trigger('click')
      const panel = wrapper.get<HTMLElement>('.date-picker-dropdown').element
      expect(panel.style.minWidth).toBe('320px')
      expect(parseFloat(panel.style.left) + parseFloat(panel.style.maxWidth)).toBe(window.innerWidth - 8)
      expect(parseFloat(panel.style.maxWidth)).toBeGreaterThanOrEqual(320)
    } finally {
      wrapper.unmount()
    }
  })

  // 回归：下拉弹层曾被下方卡片遮挡（z-index 受 .card 层叠上下文限制），
  // 修复方式是 Teleport 到 body + position: fixed + 全局弹层 z-index。
  it('teleports the dropdown to body with fixed positioning and a modal-level z-index', async () => {
    const wrapper = mount(DateRangePicker, {
      attachTo: document.body,
      props: {
        startDate: formatLocalDate(new Date()),
        endDate: formatLocalDate(new Date())
      },
      global: {
        stubs: {
          Icon: true
        }
      }
    })

    try {
      await wrapper.find('.date-picker-trigger').trigger('click')

      const dropdown = document.body.querySelector<HTMLElement>('.date-picker-dropdown')
      expect(dropdown).not.toBeNull()
      expect(dropdown!.style.position).toBe('fixed')
      expect(Number(dropdown!.style.zIndex)).toBeGreaterThanOrEqual(1000000)
    } finally {
      wrapper.unmount()
    }
  })
})
