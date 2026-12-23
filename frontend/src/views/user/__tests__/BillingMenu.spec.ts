import { flushPromises, shallowMount, RouterLinkStub } from '@vue/test-utils'
import { reactive } from 'vue'
import { describe, it, expect, vi } from 'vitest'
import BillingCenterView from '../BillingCenterView.vue'
import SubscriptionsView from '../SubscriptionsView.vue'

const app = reactive({ cachedPublicSettings: {
  payment_enabled: true, subscription_enabled: true,
  user_menu_config: { visibility: { purchase: false, subscriptions: false, 'subscription-plans': false } }
} })
const orders = vi.fn().mockResolvedValue({ data: { items: [] } })
const plans = vi.fn().mockResolvedValue({ data: [] })
vi.mock('vue-router', () => ({ useRouter: () => ({}) }))
vi.mock('vue-i18n', async importOriginal => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key })
}))
vi.mock('@/components/layout/UserWorkspaceLayout.vue', () => ({ default: { name: 'UserWorkspaceLayout', template: '<main><slot /></main>' } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => app }))
vi.mock('@/stores', () => ({
  useAppStore: () => app, useAuthStore: () => ({ user: { balance: 123 } }),
  useSubscriptionStore: () => ({ activeSubscriptions: [], fetchActiveSubscriptions: async () => [] })
}))
vi.mock('@/api/payment', () => ({ paymentAPI: {
  getMyOrders: () => orders(), getPlans: () => plans()
} }))
vi.mock('@/api/usage', () => ({ default: {} }))
vi.mock('@/api/subscriptions', () => ({ default: {
  getMySubscriptions: async () => [], getSubscriptionsProgress: async () => [], getResetCardBalance: async () => 0
} }))

describe('billing shortcuts', () => {
  it('keeps billing history and plan lookups independent of navigation visibility', async () => {
    const options = { global: { stubs: { UserWorkspaceLayout: { template: '<main><slot /></main>' }, RouterLink: RouterLinkStub } } }
    const billing = shallowMount(BillingCenterView, options)
    const usage = shallowMount(SubscriptionsView, options)
    try {
      await flushPromises()
      const links = () => billing.findAllComponents(RouterLinkStub).map(link => link.props('to'))
      expect(links()).toEqual(['/redeem', '/orders'])
      expect(billing.text()).toContain('123.00')
      expect(usage.text()).toContain('暂无可查看的订阅')
      expect(usage.text()).not.toContain('查看可用套餐')
      expect(orders).toHaveBeenCalledOnce()
      expect(plans).toHaveBeenCalledOnce()
      Object.assign(app.cachedPublicSettings.user_menu_config.visibility, { purchase: true, subscriptions: true, 'subscription-plans': true })
      await flushPromises()
      expect(links()).toEqual(expect.arrayContaining(['/purchase', '/subscriptions', '/subscription-plans']))
      expect(usage.text()).toContain('查看可用套餐')
      expect(orders).toHaveBeenCalledOnce()
      expect(plans).toHaveBeenCalledOnce()
    } finally {
      billing.unmount()
      usage.unmount()
    }
  })
})
