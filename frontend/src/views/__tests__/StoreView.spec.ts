import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import StoreView from '../StoreView.vue'

const state = vi.hoisted(() => ({
  preview: true,
  account: { balance: 100, points_balance: 50, load_factor_credits_balance: 12 },
  store: {
    getCategories: vi.fn(), getProducts: vi.fn(), getDrawProgress: vi.fn(),
    getOrders: vi.fn(), createOrder: vi.fn(), getOrder: vi.fn(),
  },
  payment: { getCheckoutInfo: vi.fn() },
  error: vi.fn(),
}))

vi.mock('@/components/studio/preview', () => ({ get localPreview() { return state.preview } }))
vi.mock('@/api/store', () => ({ storeAPI: state.store }))
vi.mock('@/api/payment', () => ({ paymentAPI: state.payment }))
vi.mock('@/components/payment/PaymentStatusPanel.vue', () => ({ default: { template: '<div />' } }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ isAuthenticated: true, user: state.account }) }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError: state.error, showSuccess: vi.fn() }) }))
vi.mock('@/composables/useClipboard', () => ({ useClipboard: () => ({ copyToClipboard: vi.fn() }) }))
vi.mock('vue-router', () => ({ useRouter: () => ({ push: vi.fn() }) }))
vi.mock('vue-i18n', async (importOriginal) => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string, values?: { count: number }) => values?.count ?? key }),
}))

enableAutoUnmount(afterEach)

beforeEach(() => {
  vi.clearAllMocks()
  state.preview = true
  state.account.balance = 100
  state.store.getCategories.mockResolvedValue({ data: [] })
  state.store.getProducts.mockResolvedValue({ data: { items: [] } })
  state.store.getOrders.mockResolvedValue({ data: { items: [], total: 0 } })
  state.store.getDrawProgress.mockResolvedValue({ data: {} })
  state.payment.getCheckoutInfo.mockResolvedValue({ data: { methods: {} } })
})

async function openStore() {
  const wrapper = mount(StoreView, {
    global: { stubs: { UserWorkspaceLayout: { template: '<div><slot /></div>' }, teleport: true } },
  })
  await vi.dynamicImportSettled()
  await flushPromises()
  return wrapper
}

function expectNoOrderOrPaymentRequests() {
  const { getOrders, getOrder, getDrawProgress, createOrder } = state.store
  for (const method of [getOrders, getOrder, getDrawProgress, createOrder, state.payment.getCheckoutInfo]) {
    expect(method).not.toHaveBeenCalled()
  }
  expect(state.account).toEqual({ balance: 100, points_balance: 50, load_factor_credits_balance: 12 })
}

describe('StoreView', () => {
  it('combines category, search and price sorting without altering the catalog', async () => {
    const page = await openStore()
    expect(page.text()).toContain('本地演示')
    expect(page.findAll('.store-product-card')).toHaveLength(8)
    expect(page.get('.unavailable .catalog-buy').attributes('disabled')).toBeDefined()
    await page.findAll('.store-filter')[1].trigger('click')
    expect(page.findAll('.store-product-card')).toHaveLength(2)
    await page.get('select').setValue('desc')
    expect(page.get('.catalog-details').text()).toContain('季卡')
    await page.get('[type="search"]').setValue('月卡')
    expect(page.findAll('.store-product-card')).toHaveLength(1)
    await page.get('[type="search"]').setValue('no-match')
    await page.get('.catalog-empty button').trigger('click')
    expect(page.findAll('.store-product-card')).toHaveLength(8)
    expectNoOrderOrPaymentRequests()
  })

  it('validates quantity, simulates delivery, and keeps purchases in memory only', async () => {
    const page = await openStore()
    await page.get('.catalog-details').trigger('click')
    expect(page.find('.catalog-pay').exists()).toBe(false)
    const quantity = page.get('#store-quantity')
    for (const invalid of ['0', '6', '1.5']) {
      await quantity.setValue(invalid)
      expect(page.get('.catalog-submit').attributes('disabled')).toBeDefined()
    }
    await quantity.setValue('2')
    expect(page.get('.catalog-submit').text()).toContain('¥78.00')
    await page.get('.catalog-submit').trigger('click')
    expect(page.get('.catalog-stock').text()).toBe('126')
    expect(page.findAll('.catalog-dialog code')).toHaveLength(2)
    await page.get('.modal-footer button').trigger('click')
    await page.get('.catalog-switch').trigger('click')
    expect(page.findAll('.catalog-history article')).toHaveLength(3)
    expect(page.get('.catalog-history article').text()).toContain('DEMO-0003')
    page.unmount()
    const fresh = await openStore()
    expect(fresh.get('.catalog-stock').text()).toBe('128')
    expect(fresh.get('.catalog-switch span').text()).toBe('2')
    expectNoOrderOrPaymentRequests()
  })

  it('simulates credits without issuing a card or modifying the profile', async () => {
    const page = await openStore()
    await page.get('[type="search"]').setValue('负载额度')
    await page.get('.catalog-buy').trigger('click')
    await page.get('#store-quantity').setValue('2')
    await page.get('.catalog-submit').trigger('click')
    expect(page.get('.catalog-dialog').text()).toContain('+1000')
    expect(page.find('.catalog-dialog code').exists()).toBe(false)
    expectNoOrderOrPaymentRequests()
  })

  it('never fills an empty live catalog with samples', async () => {
    state.preview = false
    const page = await openStore()
    expect(page.get('.catalog-empty').text()).toContain('store.empty')
    expect(page.find('.catalog-demo').exists()).toBe(false)
    expect(state.store.getProducts).toHaveBeenCalledOnce()
    expect(state.store.createOrder).not.toHaveBeenCalled()
  })

  it('never hides a failed inventory request with the demo catalog', async () => {
    state.store.getProducts.mockRejectedValueOnce(new Error('Unavailable'))
    const page = await openStore()
    expect(page.find('.catalog-demo').exists()).toBe(false)
    expect(page.find('.store-product-card').exists()).toBe(false)
    expect(state.error).toHaveBeenCalledOnce()
  })

  it.each([true, false])('preserves configured products and real checkout with local preview = %s', async (preview) => {
    state.preview = preview
    const product = {
      id: 20, name: 'Live card', price: 10, enabled: true, stock: 7, min_purchase: 1, max_purchase: 3,
      product_type: 'card_key', allow_balance_payment: true, allow_platform_payment: false,
    }
    state.store.getProducts.mockResolvedValue({ data: { items: [product, { ...product, id: 21, enabled: false }] } })
    state.store.createOrder.mockResolvedValue({ data: {
      id: 11, order_no: 'SHOP-11', product_name: 'Live card', quantity: 2, total_amount: 20,
      delivered_cards: ['SAMPLE-A', 'SAMPLE-B'], delivered_files: [], load_factor_credits_awarded: 0,
    } })
    const page = await openStore()
    expect(page.findAll('.store-product-card')).toHaveLength(1)
    await page.get('.catalog-buy').trigger('click')
    await flushPromises()
    expect(page.find('.catalog-pay-active').exists()).toBe(true)
    await page.get('#store-quantity').setValue('2')
    await page.get('.catalog-submit').trigger('click')
    await flushPromises()
    expect(state.store.createOrder).toHaveBeenCalledWith(
      expect.objectContaining({ product_id: 20, quantity: 2, payment_method: 'balance' }),
      expect.any(String),
    )
    expect(page.get('.catalog-dialog').text()).toContain('SAMPLE-A')
    expect(state.account.balance).toBe(80)
  })
})
