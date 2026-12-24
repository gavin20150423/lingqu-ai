import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import type { AdminGroup } from '@/types'
import GroupPriceWorkspace from '../GroupPriceWorkspace.vue'
import { groupPriceDraft, groupPricePatch } from '../groupPriceDraft'

const mocks = vi.hoisted(() => ({
  getAllIncludingInactive: vi.fn(), getById: vi.fn(), update: vi.fn(), showError: vi.fn(),
  showSuccess: vi.fn(), replace: vi.fn(), query: { group: '42', rates: '' },
}))
vi.mock('@/api/admin', () => ({ adminAPI: { groups: mocks } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => mocks }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ isSimpleMode: false }) }))
vi.mock('vue-router', () => ({ useRoute: () => ({ query: mocks.query }), useRouter: () => mocks, onBeforeRouteUpdate: vi.fn() }))
vi.mock('vue-i18n', async () => ({
  ...await vi.importActual<typeof import('vue-i18n')>('vue-i18n'),
  useI18n: () => ({ t: (key: string) => key }),
}))
enableAutoUnmount(afterEach)
afterEach(() => vi.restoreAllMocks())

const group = {
  id: 42, name: 'Sample', platform: 'openai', updated_at: '2026-08-20T07:30:10.123456Z', subscription_type: 'subscription',
  rate_multiplier: 1.3, peak_rate_enabled: true, peak_start: '9:00', peak_end: '16:00', peak_rate_multiplier: 1.5,
  profit_control_enabled: true, profit_min_margin: 0.08, profit_safety_buffer: 0.02,
  image_price_1k: 0.123, image_price_2k: 0.01, image_price_4k: 0, allow_image_generation: true,
  video_model_prices: { future: { '2160p': 1.43 } },
  model_pricing: [{
    platform: 'openai', models: ['example-model'], billing_mode: 'token',
    input_price: 3.12345678912345e-6, output_price: 15e-6, cache_write_price: null, cache_read_price: null,
    image_input_price: null, image_output_price: null, per_request_price: null, fast_multiplier: 2.5,
    reasoning_effort_multipliers: { high: 1.5, max: 3 }, intervals: [], time_pricing: null,
  }],
} as unknown as AdminGroup

beforeEach(() => {
  vi.clearAllMocks()
  mocks.query.rates = ''
  mocks.getAllIncludingInactive.mockResolvedValue([{ ...group, id: 1 }, group])
  mocks.getById.mockResolvedValue(group)
  mocks.update.mockImplementation(async (_, patch) => ({ ...group, ...patch }))
  vi.spyOn(window, 'confirm').mockReturnValue(true)
})

async function open() {
  const wrapper = mount(GroupPriceWorkspace, {
    global: { stubs: { GroupRateMultipliersModal: true, Icon: true, Select: true, ModelTagInput: true } },
  })
  await flushPromises()
  return wrapper
}

describe('group price center', () => {
  it('supports directly opening per-user rates for the linked group', async () => {
    mocks.query.rates = '1'
    const wrapper = await open()
    const modal = wrapper.getComponent({ name: 'GroupRateMultipliersModal' })
    expect(modal.props('show')).toBe(true)
    expect(modal.props('group')).toMatchObject({ id: 42 })
  })

  it('sends only the changed field and leaves unsaved drafts without native confirm', async () => {
    const wrapper = await open()
    expect(wrapper.text()).toContain('00:00–09:00、16:00–24:00')
    await wrapper.get('[data-testid="group-multiplier"]').setValue('1.8')
    expect(wrapper.vm.canLeave()).toBe(true)
    expect(window.confirm).not.toHaveBeenCalled()
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(mocks.update).toHaveBeenCalledWith(42, { rate_multiplier: 1.8, expected_updated_at: group.updated_at })
    expect(wrapper.vm.canLeave()).toBe(true)
  })

  it('protects concurrent changes before a write', async () => {
    const wrapper = await open()
    mocks.getById.mockResolvedValueOnce({ ...group, rate_multiplier: 1.55 })
    await wrapper.get('[data-testid="group-multiplier"]').setValue('1.8')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(mocks.update).not.toHaveBeenCalled()
    expect(mocks.showError).toHaveBeenCalledWith(expect.stringContaining('重新读取'))
  })

  it('keeps the local draft if the server detects a change after the preflight', async () => {
    const wrapper = await open()
    mocks.update.mockRejectedValueOnce({ status: 409, reason: 'GROUP_VERSION_CONFLICT', message: '分组已被修改，请重新读取后再编辑' })
    const input = wrapper.get<HTMLInputElement>('[data-testid="group-multiplier"]')
    await input.setValue('1.8')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(mocks.update).toHaveBeenCalledTimes(1)
    expect(mocks.showError).toHaveBeenCalledWith(expect.stringContaining('重新读取'))
    expect(mocks.showSuccess).not.toHaveBeenCalled()
    expect(input.element.value).toBe('1.8')
  })

  it('preserves precision, service tier prices and model data when editing reasoning multipliers', async () => {
    const wrapper = await open()
    expect(wrapper.get<HTMLInputElement>('[data-reasoning-effort="high"]').element.value).toBe('1.5')
    await wrapper.get('[data-reasoning-effort="high"]').setValue('0.5')
    await wrapper.get('[data-reasoning-effort="max"]').setValue('')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(mocks.update).toHaveBeenCalledWith(42, {
      expected_updated_at: group.updated_at,
      model_pricing: [{ ...group.model_pricing[0], reasoning_effort_multipliers: { high: 0.5 } }],
    })
  })

  it('blocks invalid reasoning multipliers and allows explicit clearing', async () => {
    const wrapper = await open()
    await wrapper.get('[data-reasoning-effort="high"]').setValue('0')
    await wrapper.get('form').trigger('submit')
    expect(mocks.update).not.toHaveBeenCalled()
    expect(mocks.showError).toHaveBeenCalledWith(expect.stringContaining('reasoningEffortMultiplierPositive'))
    await wrapper.get('[data-testid="reasoning-effort-multipliers"] button').trigger('click')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(mocks.update).toHaveBeenCalledWith(42, {
      expected_updated_at: group.updated_at,
      model_pricing: [{ ...group.model_pricing[0], reasoning_effort_multipliers: null }],
    })
  })

  it('separates zero, default, omitted and override deletion and preserves future tiers', () => {
    const original = groupPriceDraft(group)
    const draft = groupPriceDraft(group)
    expect(groupPricePatch(original, draft)).toEqual({})
    draft.image_price_1k = ''
    draft.image_price_2k = 0
    draft.profit_min_margin_percent = 12.5
    draft.video_model_prices['grok-imagine-video']['720p'] = 0
    draft.model_pricing = []
    expect(groupPricePatch(original, draft)).toEqual({
      image_price_1k: -1, image_price_2k: 0, profit_min_margin: 0.125, model_pricing: [],
      video_model_prices: { future: { '2160p': 1.43 }, 'grok-imagine-video': { '720p': 0 } },
    })
  })
})
