import { enableAutoUnmount, mount, RouterLinkStub } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { nextTick, reactive } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import AdminPriceAlert from '../AdminPriceAlert.vue'

const { get } = vi.hoisted(() => ({ get: vi.fn() }))
const route = reactive({ path: '/admin/dashboard' })
vi.mock('@/api/client', () => ({ apiClient: { get } }))
vi.mock('vue-router', async importOriginal => ({
  ...await importOriginal<typeof import('vue-router')>(),
  useRoute: () => route
}))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string, count?: number) => key + (count ?? '') }) }))

const view = (pinia = createPinia()) => mount(AdminPriceAlert, {
  props: { adminId: 1 },
  global: { plugins: [pinia], stubs: { RouterLink: RouterLinkStub, Icon: true } }
})

enableAutoUnmount(afterEach)
beforeEach(() => {
  get.mockReset()
  vi.useFakeTimers()
  vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
  route.path = '/admin/dashboard'
})
afterEach(() => {
  vi.restoreAllMocks()
  vi.useRealTimers()
})

describe('admin price alert', () => {
  it('shows one review link and suppresses a dismissed summary across remounts and repeated checks', async () => {
    const pinia = createPinia()
    get.mockResolvedValue({ data: { channel_id: 42, pending: 3, errors: 1 } })
    const wrapper = view(pinia)
    await vi.advanceTimersByTimeAsync(0)
    expect(get).toHaveBeenCalledWith('/admin/price-center/summary', { signal: expect.any(AbortSignal) })
    expect(wrapper.getComponent(RouterLinkStub).props('to')).toEqual({
      path: '/admin/price-center', query: { channel: 42, tab: 'pending' }
    })
    expect(wrapper.text()).toContain('admin.priceCenter.pending3')
    expect(wrapper.text()).toContain('admin.priceCenter.errors1')
    await wrapper.get('button').trigger('click')
    expect(wrapper.find('aside').exists()).toBe(false)
    wrapper.unmount()
    const restored = view(pinia)
    expect(get).toHaveBeenCalledTimes(1)
    await vi.advanceTimersByTimeAsync(60_000)
    expect(get).toHaveBeenCalledTimes(2)
    expect(restored.find('aside').exists()).toBe(false)
    get.mockResolvedValue({ data: { channel_id: 42, pending: 0, errors: 2 } })
    await vi.advanceTimersByTimeAsync(60_000)
    expect(restored.text()).toContain('admin.priceCenter.errors2')
    expect(restored.text()).not.toContain('admin.priceCenter.pending')
  })

  it('pauses on the review page and while hidden, then clears the banner when no items remain', async () => {
    route.path = '/admin/price-center'
    get.mockResolvedValueOnce({ data: { channel_id: 5, pending: 1, errors: 0 } })
    const wrapper = view()
    await vi.advanceTimersByTimeAsync(60_000)
    expect(get).not.toHaveBeenCalled()
    route.path = '/admin/groups'
    await vi.advanceTimersByTimeAsync(0)
    expect(wrapper.find('aside').exists()).toBe(true)
    const hidden = vi.spyOn(document, 'hidden', 'get').mockReturnValue(true)
    await vi.advanceTimersByTimeAsync(60_000)
    expect(get).toHaveBeenCalledTimes(1)
    hidden.mockReturnValue(false)
    get.mockResolvedValueOnce({ data: { channel_id: 0, pending: 0, errors: 0 } })
    document.dispatchEvent(new Event('visibilitychange'))
    await vi.advanceTimersByTimeAsync(0)
    expect(wrapper.find('aside').exists()).toBe(false)
  })

  it('rejects stale responses on account changes and cancels polling on unmount', async () => {
    let resolve!: (value: unknown) => void
    get.mockReturnValueOnce(new Promise(done => { resolve = done }))
    const wrapper = view()
    const signal = get.mock.calls[0][1].signal
    get.mockRejectedValueOnce(new Error('offline'))
    await wrapper.setProps({ adminId: 2 })
    expect(signal.aborted).toBe(true)
    resolve({ data: { channel_id: 5, pending: 1, errors: 0 } })
    await nextTick()
    await vi.advanceTimersByTimeAsync(0)
    expect(wrapper.find('aside').exists()).toBe(false)
    wrapper.unmount()
    await vi.advanceTimersByTimeAsync(120_000)
    expect(get).toHaveBeenCalledTimes(2)
  })
})
