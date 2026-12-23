import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import MediaBrowser from '../MediaBrowser.vue'
import MediaQuota from '../MediaQuota.vue'
import type { MediaAsset, MediaUsage } from '@/api/mediaLibrary'

const api = vi.hoisted(() => ({
  get: vi.fn(), put: vi.fn(), delete: vi.fn(), push: vi.fn(),
}))
vi.mock('@/api/client', () => ({ apiClient: api }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ user: { id: 2 } }) }))
vi.mock('vue-router', () => ({ useRouter: () => ({ push: api.push }) }))
const item: MediaAsset = {
  id: 'entry', kind: 'image', name: 'lake.png', mime: 'image/png', size_bytes: 100, source: 'upload',
  favorite: false, created_at: '2026-01-01T00:00:00Z', has_thumbnail: false, folder: '', prompt: '湖面',
}
const usage: MediaUsage = {
  tier_mode: 'auto', min_spend: 0, lifetime_spend: 11.25,
  next_tier: 'vip', next_min_spend: 100,
  tier: 'normal', storage_bytes: 100, storage_limit_bytes: 2e9, traffic_bytes: 20, traffic_limit_bytes: 5e9,
  price_per_gb: 0.1, allow_overage: true, overage_enabled: false, monthly_cap: 0, period: '2026-12',
  free_bytes: 0, overage_cost: 0, max_upload_bytes: 250e6, backend: 'local',
}
const global = { stubs: { Icon: true, MediaDialog: { template: '<div><slot /></div>' } } }
beforeEach(() => {
  window.localStorage.clear()
  vi.resetAllMocks()
  api.get.mockResolvedValue({ data: { usage, items: [item], folders: [], total: 1 } })
})
afterEach(() => { vi.restoreAllMocks() })

describe('media library UI', () => {
  it('opens the saved item from a history link without requesting original media', async () => {
    api.get.mockImplementation(async (url: string) => ({
      data: url === '/media-library/entry' ? item : { usage, items: [], folders: [], total: 0 },
    }))
    const wrapper = mount(MediaBrowser, { props: { openId: 'entry' }, global })
    await flushPromises()
    expect(wrapper.text()).toContain(item.prompt)
    expect(api.get.mock.calls.map(call => call[0])).toEqual(['/media-library', '/media-library/entry'])
    expect(wrapper.emitted('opened')).toHaveLength(1)
    wrapper.unmount()
  })

  it('does not request originals while browsing and marks an explicit remix action', async () => {
    const wrapper = mount(MediaBrowser, { global })
    await flushPromises()
    expect(wrapper.text()).toContain('2 GB')
    await wrapper.get('.asset').trigger('click')
    expect(wrapper.text()).toContain('湖面')
    expect(api.get).toHaveBeenCalledTimes(1)
    await wrapper.get('footer .ml-primary').trigger('click')
    expect(api.push).toHaveBeenCalledWith({
      path: '/images', query: { asset: 'entry', remix: '1' }, state: { mediaIntent: 'entry' },
    })
    wrapper.unmount()
  })

  it('requires confirmation before permanent removal', async () => {
    const wrapper = mount(MediaBrowser, { global })
    await flushPromises()
    await wrapper.get('.asset').trigger('click')
    await wrapper.get('.ml-danger').trigger('click')
    expect(api.delete).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('删除后无法恢复')
    await wrapper.findAll('.ml-danger')[1].trigger('click')
    await flushPromises()
    expect(api.delete).toHaveBeenCalledWith('/media-library/entry')
    wrapper.unmount()
  })

  it('limits the picker by media type and emits IDs without loading originals', async () => {
    const wrapper = mount(MediaBrowser, { props: { picker: true, kinds: ['image'], referenceOnly: true }, global })
    await flushPromises()
    expect(api.get).toHaveBeenCalledWith('/media-library', expect.objectContaining({ params: expect.objectContaining({ kind: 'image' }) }))
    expect(wrapper.get('footer .ml-primary').attributes('disabled')).toBeDefined()
    await wrapper.get('.asset').trigger('click')
    await wrapper.get('footer .ml-primary').trigger('click')
    expect(wrapper.emitted('select')).toEqual([[[item]]])
    expect(api.get).toHaveBeenCalledTimes(1)
    wrapper.unmount()
  })

  it('requires both a monthly cap and deliberate user opt-in', async () => {
    api.put.mockResolvedValue({ data: { ...usage, overage_enabled: true, monthly_cap: 7 } })
    const wrapper = mount(MediaQuota, { props: { usage }, global })
    await wrapper.get('.quota button').trigger('click')
    expect(wrapper.text()).toContain('$11.25')
    expect(wrapper.text()).toContain('再消费 $88.75 可升级为 VIP')
    expect(wrapper.text()).toContain('充值金额不计入')
    const submit = wrapper.get('.ml-primary')
    expect(submit.attributes('disabled')).toBeDefined()
    await wrapper.get('input[type=number]').setValue('7')
    expect(submit.attributes('disabled')).toBeDefined()
    await wrapper.get('input[type=checkbox]').setValue(true)
    await submit.trigger('click')
    await flushPromises()
    expect(api.put).toHaveBeenCalledWith('/media-library/overage', { enabled: true, price_per_gb: 0.1, monthly_cap: 7 })
    expect(wrapper.emitted('updated')).toHaveLength(1)
    wrapper.unmount()
  })
})
