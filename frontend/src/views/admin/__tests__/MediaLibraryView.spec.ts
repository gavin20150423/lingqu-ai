import { describe, expect, it, vi, beforeEach } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import MediaLibraryView from '../MediaLibraryView.vue'
import { GB } from '@/api/mediaLibrary'
import { siteOrigin } from '@/api/admin/mediaStorage'

const api = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn(), post: vi.fn(), getById: vi.fn(), query: { user_id: '7', tab: '' } }))
vi.mock('@/api/client', () => ({ apiClient: api }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ user: { id: 1 } }) }))
vi.mock('@/api/admin/users', () => ({ getById: api.getById, list: vi.fn() }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<div><slot /></div>' } }))
vi.mock('@/components/auth/TotpStepUpDialog.vue', () => ({ default: {
  props: ['controller'],
  template: '<button v-if="controller.visible.value" id="verify" @click="controller.onVerified()">verify</button>',
} }))
vi.mock('vue-router', () => ({ useRoute: () => ({ query: api.query }), useRouter: () => ({ replace: vi.fn() }) }))
const plans = ['normal', 'vip', 'svip'].map((tier, i) => ({
  tier, min_spend: [0, 100, 500][i], storage_limit_bytes: GB * (i + 1), traffic_limit_bytes: GB * (i + 2), price_per_gb: 0.1234, allow_overage: false,
}))
const usage = { ...plans[0], tier_mode: 'auto', lifetime_spend: 7.5, storage_bytes: 30, traffic_bytes: 40, overage_cost: 0, period: '2026-12' }

beforeEach(() => {
  vi.resetAllMocks()
  api.query.tab = ''
  api.get.mockImplementation(async (url: string) => ({ data: url.endsWith('/plans') ? plans : usage }))
  api.getById.mockResolvedValue({ id: 7, username: 'Test', email: 'test@example.org' })
})

describe('private library administration', () => {
  const storage = {
    source: 'admin', enabled: false, ready: true, bucket: 'test-bucket', region: 'cn-beijing', internal: false,
    has_credentials: true, env_credentials: false, origins: ['https://test.example.org'], ttl_seconds: 120,
    user_per_minute: 12, ip_per_minute: 60, user_daily_gb: 20, revision: 9, local_count: 4, tos_count: 3,
    issued_today: 5, blocked_today: 1, locked: true,
  }
  async function storagePanel(overrides = {}) {
    api.query.tab = 'storage'
    api.get.mockImplementation(async (url: string) => ({ data: url.endsWith('/storage') ? { ...storage, ...overrides } : url.endsWith('/plans') ? plans : usage }))
    const view = mount(MediaLibraryView)
    await flushPromises()
    return view
  }
  it('accepts precise origins only, including loopback for development', () => {
    expect(siteOrigin('http://127.0.0.1:5188/')).toBe('http://127.0.0.1:5188')
    expect(siteOrigin('http://[::1]:5188')).toBe('http://[::1]:5188')
    expect(siteOrigin('https://test.example.org/')).toBe('https://test.example.org')
    for (const invalid of ['https://a.example/path', 'https://*.example', 'http://example.org', 'https://user@example.org', 'https://a.example?x', '*']) {
      expect(siteOrigin(invalid)).toBe('')
    }
  })

  it('reuses credentials for the locked bucket, tests without saving and enables after step-up', async () => {
    const view = await storagePanel()
    const form = view.get('form.storage')
    expect(form.get('input[placeholder="cn-beijing"]').attributes('readonly')).toBeDefined()
    api.post.mockResolvedValueOnce({ data: { ok: true } })
    await form.get('button[type="button"]:nth-child(2)').trigger('click')
    await flushPromises()
    expect(api.post).toHaveBeenCalledWith('/admin/media-library/storage/test', expect.objectContaining({ enabled: false, access_key_id: '', secret_access_key: '' }), expect.anything())
    expect(api.put).not.toHaveBeenCalled()
    expect(form.text()).toContain('连接测试通过')
    api.put.mockRejectedValueOnce({ status: 403, reason: 'STEP_UP_REQUIRED' })
      .mockResolvedValueOnce({ data: { ...storage, enabled: true, revision: 10 } })
    await form.get('input[role="switch"]').setValue(true)
    await form.trigger('submit')
    await flushPromises()
    expect(api.put).toHaveBeenCalledTimes(1)
    await view.get('#verify').trigger('click')
    await flushPromises()
    expect(api.put).toHaveBeenCalledTimes(2)
    expect(api.put).toHaveBeenLastCalledWith('/admin/media-library/storage', {
      enabled: true, bucket: 'test-bucket', region: 'cn-beijing', internal: false, origins: storage.origins,
      ttl_seconds: 120, user_per_minute: 12, ip_per_minute: 60, user_daily_gb: 20, revision: 9,
      access_key_id: '', secret_access_key: '',
    }, expect.anything())
    expect(form.text()).toContain('直连已启用')
    view.unmount()
  })

  it('rejects invalid origins and limits, requires both credentials when changing buckets, and clears them on save', async () => {
    const view = await storagePanel({ locked: false, tos_count: 0 })
    const form = view.get('form.storage')
    const inputs = form.findAll('input[type="password"]')
    await form.get('input[placeholder="cn-beijing"]').setValue('cn-shanghai')
    await form.trigger('submit')
    expect(form.text()).toContain('同时填写')
    await inputs[0].setValue('fixture-id')
    await inputs[1].setValue('fixture-secret')
    await form.get('textarea').setValue('https://*.example')
    await form.trigger('submit')
    expect(form.text()).toContain('有效的站点')
    await form.get('textarea').setValue('http://localhost:5188')
    await form.get('input[aria-label="凭证有效期"]').setValue('301')
    await form.trigger('submit')
    expect(form.text()).toContain('30 至 300')
    expect(api.put).not.toHaveBeenCalled()
    await form.get('input[aria-label="凭证有效期"]').setValue('60')
    api.put.mockRejectedValueOnce({ status: 400, message: '错误 fixture-secret' })
    await form.trigger('submit')
    await flushPromises()
    expect(form.text()).not.toContain('fixture-secret')
    api.put.mockResolvedValueOnce({ data: { ...storage, region: 'cn-shanghai', revision: 10 } })
    await form.trigger('submit')
    await flushPromises()
    expect(inputs.every(input => (input.element as HTMLInputElement).value === '')).toBe(true)
    expect(form.get('button[type="submit"]').attributes('disabled')).toBeDefined()
    view.unmount()
  })

  it('disallows configuration until server-side encryption is ready', async () => {
    const view = await storagePanel({ ready: false })
    expect(view.get('form.storage fieldset').attributes('disabled')).toBeDefined()
    expect(view.text()).toContain('TOTP_ENCRYPTION_KEY')
    view.unmount()
  })

  it('converts decimal GB to bytes for all plans and preserves the rest of the settings', async () => {
    const view = mount(MediaLibraryView)
    await flushPromises()
    await view.get('input[aria-label="普通用户存储空间 GB"]').setValue('0.5')
    api.put.mockResolvedValueOnce({ data: plans })
    await view.get('form.panel').trigger('submit')
    await flushPromises()
    expect(api.put).toHaveBeenCalledWith('/admin/media-library/plans', {
      plans: [{ ...plans[0], storage_limit_bytes: 500000000 }, plans[1], plans[2]],
    })
    view.unmount()
  })

  it('resolves the selected user and waits for step-up approval before retrying a tier change', async () => {
    const view = mount(MediaLibraryView)
    await flushPromises()
    expect(api.getById).toHaveBeenCalledWith(7)
    expect(view.text()).toContain('test@example.org')
    api.put.mockRejectedValueOnce({ status: 403, reason: 'STEP_UP_REQUIRED' })
    api.put.mockResolvedValueOnce({ data: { ...usage, tier: 'vip', tier_mode: 'manual' } })
    await view.get('.user select').setValue('vip')
    await view.get('.user form').trigger('submit')
    await flushPromises()
    expect(api.put).toHaveBeenCalledTimes(1)
    await view.get('#verify').trigger('click')
    await flushPromises()
    expect(api.put).toHaveBeenCalledTimes(2)
    expect(api.put).toHaveBeenLastCalledWith('/admin/media-library/users/7', { tier: 'vip' })
    expect(view.text()).toContain('用户等级已更新')
    expect(view.text()).toContain('人工指定')
    expect(view.text()).toContain('$7.50')
    await view.get('.user select').setValue('auto')
    api.put.mockResolvedValueOnce({ data: usage })
    await view.get('.user form').trigger('submit')
    await flushPromises()
    expect(api.put).toHaveBeenLastCalledWith('/admin/media-library/users/7', { tier: 'auto' })
    expect(view.get('.user select').element.value).toBe('auto')
    view.unmount()
  })

  it('keeps the base tier at zero and prevents invalid threshold ordering', async () => {
    const view = mount(MediaLibraryView)
    await flushPromises()
    expect(view.get('input[aria-label="普通用户累计消费门槛（美元）"]').attributes('disabled')).toBeDefined()
    const vip = view.get('input[aria-label="VIP累计消费门槛（美元）"]')
    for (const value of ['0', '0.001', '500', '600']) {
      await vip.setValue(value)
      await view.get('form.panel').trigger('submit')
      expect(api.put).not.toHaveBeenCalled()
      expect(view.get('.error').text()).toContain('消费门槛')
    }
    await vip.setValue('95.55')
    expect(view.get('.attention').text()).toContain('重新确认')
    api.put.mockResolvedValueOnce({ data: plans })
    await view.get('form.panel').trigger('submit')
    await flushPromises()
    expect(api.put).toHaveBeenCalledWith('/admin/media-library/plans', {
      plans: [plans[0], { ...plans[1], min_spend: 95.55 }, plans[2]],
    })
    view.unmount()
  })
})
