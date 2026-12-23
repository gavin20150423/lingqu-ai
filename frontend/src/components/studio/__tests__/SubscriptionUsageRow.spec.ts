import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import type { UserSubscription } from '@/types'
import SubscriptionUsageRow from '../SubscriptionUsageRow.vue'

function makeRow(overrides: Partial<UserSubscription> = {}) {
  const item = {
    id: 5, status: 'active', starts_at: '2099-01-01T08:00:00Z', expires_at: '2099-01-31T08:00:00Z',
    daily_limit_usd: 400, weekly_limit_usd: 1400, monthly_limit_usd: 6000,
    daily_usage_usd: 0.2793, weekly_usage_usd: 167.68, monthly_usage_usd: 167.68,
    ...overrides
  } as UserSubscription
  return mount(SubscriptionUsageRow, {
    props: {
      index: 1, name: 'GPT 旗舰版', item, selected: true,
      progress: {
        id: 5, expires_in_days: 26,
        daily: { resets_at: '2099-01-06T16:32:00' },
        weekly: { resets_at: '2099-01-08T16:32:00' },
        monthly: { resets_at: '2099-01-31T08:00:00Z' }
      }
    }
  })
}

describe('SubscriptionUsageRow', () => {
  it('shows all three windows, uses server reset times and selects a subscription by ID', async () => {
    const row = makeRow()
    const [day, week, month] = row.findAll('.window')
    expect(day.text()).toContain('$0.2793 / $400')
    expect(day.text()).toContain('下次重置 1/6 16:32')
    expect(day.text()).toContain('$399.72')
    expect(week.text()).toContain('$167.68 / $1,400')
    expect(week.text()).toContain('$1,232.32')
    expect(month.text()).toContain('$5,832.32')
    expect(month.text()).not.toContain('下次重置')
    expect(row.get('.total').text()).toContain('剩余 26 天')
    await row.trigger('click')
    expect(row.emitted('select')).toEqual([[5]])
  })

  it('keeps unlimited and exceeded quotas readable and hides irrelevant reset dates', () => {
    const row = makeRow({ daily_usage_usd: 405, weekly_limit_usd: null, status: 'expired' })
    expect(row.get('.total').text()).toContain('已到期')
    expect(row.text()).not.toContain('下次重置')
    expect(row.get('.track span').attributes('style')).toContain('100%')
    expect(row.get('.fine').text()).toContain('$0.00')
    expect(row.findAll('.window')[1].text()).toContain('不限')
  })
})
