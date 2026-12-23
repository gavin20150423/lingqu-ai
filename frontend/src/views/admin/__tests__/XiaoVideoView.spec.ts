import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import type { Account, AdminGroup } from '@/types'

const {
  listAccounts,
  getAccount,
  createAccount,
  updateAccount,
  testAccount,
  syncUpstreamModels,
  syncUpstreamModelsPreview,
  deleteAccount,
  getGroups,
  showError,
  showSuccess,
  showInfo
} = vi.hoisted(() => ({
  listAccounts: vi.fn(),
  getAccount: vi.fn(),
  createAccount: vi.fn(),
  updateAccount: vi.fn(),
  testAccount: vi.fn(),
  syncUpstreamModels: vi.fn(),
  syncUpstreamModelsPreview: vi.fn(),
  deleteAccount: vi.fn(),
  getGroups: vi.fn(),
  showError: vi.fn(),
  showSuccess: vi.fn(),
  showInfo: vi.fn()
}))

vi.mock('@/components/studio/preview', () => ({ localPreview: true }))
vi.mock('@/api/admin/videoTariffs', () => ({ listVideoStability: vi.fn().mockResolvedValue([]), listVideoTariffs: vi.fn().mockResolvedValue([]) }))
vi.mock('@/utils/format', () => ({ formatRelativeTime: () => '—', formatDateTime: () => '—' }))
vi.mock('@/api/admin', () => ({
  adminAPI: {
    accounts: {
      list: listAccounts,
      getById: getAccount,
      create: createAccount,
      update: updateAccount,
      testAccount,
      syncUpstreamModels,
      syncUpstreamModelsPreview,
      delete: deleteAccount
    },
    groups: {
      getByPlatform: getGroups
    }
  }
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({ showError, showSuccess, showInfo })
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      locale: { value: 'zh' },
      t: (key: string) => key
    })
  }
})

import XiaoVideoView from '../XiaoVideoView.vue'
import VideoPriceWorkspace from '@/components/admin/channel/VideoPriceWorkspace.vue'

function xiaoAccount(overrides: Partial<Account> = {}): Account {
  return {
    id: 41,
    name: 'Video upstream A',
    platform: 'xiaoapi',
    type: 'apikey',
    account_level: 'unknown',
    credentials: {
      video_protocol: 'openai_sora',
      base_url: 'https://upstream.example.com',
      model_mapping: { 'public-video': 'provider-video-v2' },
      video_markup_multiplier: 1.65,
      video_pricing: [
        {
          model: 'public-video',
          resolution: '720p',
          cost_per_unit: 0.08,
          price_per_second: 0.12,
          audio_price_per_second: 0.03,
          default_resolution: true,
          default_duration: 8
        }
      ],
      custom_option: 'preserved'
    },
    credentials_status: { has_api_key: true },
    proxy_id: null,
    concurrency: 2,
    priority: 0,
    status: 'active',
    error_message: null,
    last_used_at: null,
    expires_at: null,
    auto_pause_on_expired: true,
    created_at: '2026-08-01T00:00:00Z',
    updated_at: '2026-08-01T00:00:00Z',
    group_ids: [7],
    schedulable: true,
    rate_limited_at: null,
    rate_limit_reset_at: null,
    overload_until: null,
    temp_unschedulable_until: null,
    temp_unschedulable_reason: null,
    session_window_start: null,
    session_window_end: null,
    session_window_status: null,
    ...overrides
  }
}

const xiaoGroup = {
  id: 7,
  name: 'xiao-video-default',
  platform: 'xiaoapi',
  status: 'active'
} as AdminGroup

function listResponse(items: Account[]) {
  return {
    items,
    total: items.length,
    page: 1,
    page_size: 100,
    pages: 1
  }
}

function mountView(pricing = false) {
  return mount(pricing ? VideoPriceWorkspace : XiaoVideoView, {
    global: {
      stubs: {
        AppLayout: { template: '<div><slot /></div>' },
        teleport: true,
        Pagination: { name: 'Pagination', template: '<button data-testid="next-page" @click="$emit(\'update:page\', 2)">Next</button>' },
        Icon: true,
        RouterLink: { template: '<a><slot /></a>' }
      }
    }
  })
}

async function openForm(create = false, pricing = false) {
  if (pricing) window.history.replaceState({}, '', '/admin/price-center?tab=video&section=purchase&sample=0')
  const wrapper = mountView(pricing)
  await flushPromises()
  await wrapper.get(create ? '[data-testid="xiao-add-upstream"]' : '[data-testid="video-edit-41"]').trigger('click')
  await flushPromises()
  return wrapper
}

afterEach(() => {
  window.history.replaceState({}, '', '/')
})

describe('XiaoVideoView', () => {
  beforeEach(() => {
    window.history.replaceState({}, '', '/admin/xiao-video?sample=0')
    listAccounts.mockReset()
    getAccount.mockReset()
    createAccount.mockReset()
    updateAccount.mockReset()
    testAccount.mockReset()
    syncUpstreamModels.mockReset()
    syncUpstreamModelsPreview.mockReset()
    deleteAccount.mockReset()
    getGroups.mockReset()
    showError.mockReset()
    showSuccess.mockReset()
    showInfo.mockReset()

    const account = xiaoAccount()
    listAccounts.mockResolvedValue(listResponse([account]))
    getAccount.mockResolvedValue(account)
    createAccount.mockResolvedValue(xiaoAccount({ id: 42 }))
    updateAccount.mockImplementation(async (_id: number, payload: Record<string, unknown>) =>
      xiaoAccount(payload as Partial<Account>)
    )
    testAccount.mockResolvedValue({ success: true, message: 'connected' })
    syncUpstreamModels.mockResolvedValue({ models: ['12:provider-video', '7:fast-video'] })
    syncUpstreamModelsPreview.mockResolvedValue({ models: ['12:provider-video', '7:fast-video'] })
    deleteAccount.mockResolvedValue({ message: 'deleted' })
    getGroups.mockResolvedValue([xiaoGroup])
  })

  it('loads a page without fetching any account details or opening the editor', async () => {
    const wrapper = mountView()
    expect(wrapper.find('[data-testid="xiao-active-protocol"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="xiao-add-upstream"]').attributes('disabled')).toBeDefined()
    await flushPromises()
    expect(wrapper.find('form').exists()).toBe(false)
    expect(getAccount).not.toHaveBeenCalled()
    expect(wrapper.get('[data-testid="video-row"]').text()).toContain('Video upstream A')
    expect(wrapper.get('[data-testid="video-row"] .price-cell').text()).toContain('$0.08')
    expect(wrapper.get('[data-testid="video-row"] .price-cell').text()).not.toContain('$0.12')
    wrapper.unmount()
  })

  it('paginates on the server, resets the page on filter changes and ignores stale responses', async () => {
    listAccounts.mockResolvedValue({ ...listResponse([xiaoAccount()]), total: 200, pages: 10 })
    const wrapper = mountView()
    await flushPromises()
    expect(listAccounts).toHaveBeenCalledTimes(1)
    let finish!: (result: ReturnType<typeof listResponse>) => void
    listAccounts.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
    await wrapper.get('[data-testid="next-page"]').trigger('click')
    expect(listAccounts.mock.calls[1][0]).toBe(2)
    await wrapper.get('[data-testid="video-status"]').setValue('error')
    await flushPromises()
    expect(listAccounts.mock.calls[2][0]).toBe(1)
    expect(listAccounts.mock.calls[2][2]).toMatchObject({ status: 'error' })
    await wrapper.get('[data-testid="video-group"]').setValue('7')
    await wrapper.get('[data-testid="video-search"]').setValue('my channel')
    await wrapper.get('[data-testid="video-search"]').trigger('keydown.enter')
    await flushPromises()
    expect(listAccounts.mock.calls.at(-1)?.[2]).toMatchObject({ search: 'my channel', group: '7', status: 'error' })
    finish(listResponse([xiaoAccount({ name: 'stale page' })]))
    await flushPromises()
    expect(wrapper.text()).not.toContain('stale page')
    expect(getAccount).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('opens a requested account directly even when outside the first page', async () => {
    window.history.replaceState({}, '', '/admin/xiao-video?account=102')
    getAccount.mockResolvedValue(xiaoAccount({ id: 102, name: 'requested' }))
    const wrapper = mountView()
    await flushPromises()
    expect(getAccount).toHaveBeenCalledWith(102)
    expect((wrapper.get('[data-testid="xiao-name"]').element as HTMLInputElement).value).toBe('requested')
    wrapper.unmount()
  })

  it('edits and deletes samples in memory without sending API requests', async () => {
    window.history.replaceState({}, '', '/admin/xiao-video?sample=1')
    const wrapper = mountView()
    await vi.waitFor(() => expect(wrapper.findAll('[data-testid="video-row"]')).toHaveLength(8))
    await wrapper.get('[data-testid="video-edit--101"]').trigger('click')
    expect(wrapper.find('[data-testid="xiao-test"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="xiao-api-key"]').attributes('disabled')).toBeDefined()
    await wrapper.get('[data-testid="xiao-name"]').setValue('sample rename')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(wrapper.text()).toContain('sample rename')
    expect(wrapper.find('form').exists()).toBe(false)
    await wrapper.get('[data-testid="video-delete--101"]').trigger('click')
    wrapper.getComponent({ name: 'ConfirmDialog' }).vm.$emit('confirm')
    await flushPromises()
    expect(wrapper.findAll('[data-testid="video-row"]')).toHaveLength(7)
    for (const fn of [getAccount, listAccounts, getGroups, testAccount, updateAccount, createAccount, deleteAccount]) {
      expect(fn).not.toHaveBeenCalled()
    }
    wrapper.unmount()
  })

  it('loads only XiaoAPI upstreams and exposes their dynamic configuration', async () => {
    const wrapper = await openForm()

    expect(listAccounts).toHaveBeenCalledWith(1, 20, expect.objectContaining({ platform: 'xiaoapi', lite: '1' }), expect.any(Object))
    expect(getGroups).toHaveBeenCalledWith('xiaoapi')
    expect((wrapper.get('[data-testid="xiao-base-url"]').element as HTMLInputElement).value)
      .toBe('https://upstream.example.com')
    expect(wrapper.get('[data-testid="xiao-active-protocol"]').text()).toBe('admin.xiaoVideo.protocolOpenAISora')
    expect((wrapper.get('[data-testid="xiao-mapping-public-0"]').element as HTMLInputElement).value)
      .toBe('public-video')
    expect(wrapper.find('[data-testid="xiao-cost-unit-0"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="xiao-reference-multiplier"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="xiao-account-markup-multiplier"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="xiao-price-base-0"]').exists()).toBe(false)
  })

  it('does not expose a protocol selector on editable or new accounts', async () => {
    const wrapper = await openForm()
    expect(wrapper.find('[data-testid="xiao-protocol"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="xiao-active-protocol"]').element.tagName).toBe('SPAN')
    await wrapper.get('[data-testid="video-cancel"]').trigger('click')
    await wrapper.get('[data-testid="xiao-add-upstream"]').trigger('click')
    expect(wrapper.find('[data-testid="xiao-protocol"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="xiao-active-protocol"]').element.tagName).toBe('SPAN')
    expect(wrapper.find('[data-testid="xiao-adapter-config"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it.each([undefined, '', 'native', 'ctmoai', 'custom_json', 'future_protocol'])('keeps %s visible without changing or resubmitting its credentials', async protocol => {
    const account = xiaoAccount()
    delete account.credentials?.video_protocol
    account.credentials = {
      ...account.credentials, ...(protocol !== undefined ? { video_protocol: protocol } : {}),
      ...(protocol === 'custom_json' ? { video_adapter: { version: 1 } } : {})
    }
    getAccount.mockResolvedValue(account)
    const wrapper = await openForm()
    expect(wrapper.get('[data-testid="xiao-legacy-protocol"]').text()).toBe(protocol || 'native')
    expect(wrapper.find('[data-testid="xiao-active-protocol"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="xiao-protocol"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="xiao-fetch-models"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="xiao-save"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="xiao-adapter-config"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="xiao-cost-unit-0"]').element.closest('fieldset')?.disabled).toBe(true)
    expect((wrapper.get('[data-testid="xiao-mapping-public-0"]').element as HTMLInputElement).value).toBe('public-video')
    await wrapper.get('form').trigger('submit')
    expect(updateAccount).not.toHaveBeenCalled()
    expect(createAccount).not.toHaveBeenCalled()
    await wrapper.get('[data-testid="video-cancel"]').trigger('click')
    await wrapper.get('[data-testid="xiao-add-upstream"]').trigger('click')
    expect(wrapper.get('[data-testid="xiao-active-protocol"]').text()).toBe('admin.xiaoVideo.protocolOpenAISora')
    expect((wrapper.get('[data-testid="xiao-base-url"]').element as HTMLInputElement).value).toBe('https://api.video.aistarslab.com/openai')
    expect(wrapper.find('[data-testid="xiao-mapping-public-0"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('omits credentials on name-only updates', async () => {
    const wrapper = await openForm()
    await wrapper.get('[data-testid="xiao-name"]').setValue('renamed')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(updateAccount.mock.calls[0][1]).not.toHaveProperty('credentials')
    wrapper.unmount()
  })

  it('opens the matching purchase cost directly and refuses to overwrite updated credentials', async () => {
    window.history.replaceState({}, '', '/admin/price-center?tab=video&section=purchase&account=41')
    const wrapper = mountView(true)
    await flushPromises()
    expect(wrapper.find('[data-testid="xiao-name"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="xiao-add-upstream"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="xiao-mapping-public-0"]').exists()).toBe(false)
    await wrapper.get('[data-testid="xiao-cost-unit-0"]').setValue('0.32')
    getAccount.mockResolvedValue(xiaoAccount({ credentials: { ...xiaoAccount().credentials, custom_option: 'updated' } }))
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(updateAccount).not.toHaveBeenCalled()
    expect(showError).toHaveBeenCalledWith(expect.stringContaining('已变化'))
    wrapper.unmount()
  })

  it('discovers missing tariffs beyond the first page, then loads the costs table', async () => {
    listAccounts.mockResolvedValueOnce({ ...listResponse([xiaoAccount()]), total: 2 })
      .mockResolvedValueOnce({ ...listResponse([xiaoAccount({ id: 42, credentials: {
        video_pricing: [{ model: 'page-two', resolution: '720p' }]
      } })]), total: 2 })
    const wrapper = mountView(true)
    await flushPromises()
    expect(listAccounts).toHaveBeenCalledTimes(2)
    expect(wrapper.text()).toContain('page-two')
    await wrapper.get('[data-testid="video-tab-purchase"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="video-edit-41"]').exists()).toBe(true)
    wrapper.unmount()
  })

  it('updates mappings while preserving costs, legacy prices, markup and redacted credentials', async () => {
    const wrapper = await openForm()

    await wrapper.get('[data-testid="xiao-base-url"]').setValue('https://replacement.example.com')
    await wrapper.get('[data-testid="xiao-mapping-upstream-0"]').setValue('provider-video-v3')
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(updateAccount).toHaveBeenCalled()
    const payload = updateAccount.mock.calls[0][1]
    expect(payload.credentials).toMatchObject({
      base_url: 'https://replacement.example.com',
      video_protocol: 'openai_sora',
      custom_option: 'preserved',
      model_mapping: { 'public-video': 'provider-video-v3' },
      video_markup_multiplier: 1.65,
      video_pricing: xiaoAccount().credentials?.video_pricing
    })
    expect(payload.credentials).not.toHaveProperty('api_key')
  })

  it('rejects a negative cost but permits clearing an existing cost without changing the old price', async () => {
    const wrapper = await openForm(false, true)
    const cost = wrapper.get('[data-testid="xiao-cost-unit-0"]')
    await cost.setValue('-1')
    await wrapper.get('form').trigger('submit')
    expect(updateAccount).not.toHaveBeenCalled()
    expect(showError).toHaveBeenCalledWith('admin.xiaoVideo.validation.spec.costInvalid')
    await cost.setValue('')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(Object.keys(updateAccount.mock.calls[0][1])).toEqual(['credentials'])
    const rule = updateAccount.mock.calls[0][1].credentials.video_pricing[0]
    expect(rule).not.toHaveProperty('cost_per_unit')
    expect(rule.price_per_second).toBe(0.12)
    wrapper.unmount()
  })

  it('rejects duplicate model and resolution specifications in the dedicated video account editor', async () => {
    const wrapper = await openForm(false, true)
    await wrapper.get('[data-testid="xiao-add-pricing"]').trigger('click')
    await wrapper.get('[data-testid="xiao-price-model-1"]').setValue('public-video')
    await wrapper.get('[data-testid="xiao-price-resolution-1"]').setValue('720p')
    await wrapper.get('[data-testid="xiao-cost-unit-1"]').setValue('0.18')
    await wrapper.get('[data-testid="xiao-price-duration-1"]').setValue('8')
    await wrapper.get('form').trigger('submit')
    expect(updateAccount).not.toHaveBeenCalled()
    expect(showError).toHaveBeenCalledWith('admin.xiaoVideo.validation.spec.duplicateRule')
    wrapper.unmount()
  })

  it('creates a standalone compatible video upstream from administrator-provided values', async () => {
    listAccounts.mockResolvedValue(listResponse([]))
    const wrapper = await openForm(true)

    await wrapper.get('[data-testid="xiao-name"]').setValue('Provider B')
    await wrapper.get('[data-testid="xiao-base-url"]').setValue('https://provider-b.example.com')
    await wrapper.get('[data-testid="xiao-api-key"]').setValue('secret-b')
    await wrapper.get('[data-testid="xiao-concurrency"]').setValue('4')
    await wrapper.get('[data-testid="xiao-priority"]').setValue('2')
    await wrapper.get('[data-testid="xiao-group-7"]').setValue(true)
    await wrapper.get('[data-testid="xiao-add-mapping"]').trigger('click')
    await wrapper.get('[data-testid="xiao-mapping-public-0"]').setValue('customer-model')
    await wrapper.get('[data-testid="xiao-mapping-upstream-0"]').setValue('provider-model')
    await wrapper.get('[data-testid="xiao-price-model-0"]').setValue('customer-model')
    await wrapper.get('[data-testid="xiao-price-resolution-0"]').setValue('544p')
    expect(wrapper.get('[data-testid="xiao-cost-unit-0"]').attributes('readonly')).toBeDefined()
    await wrapper.get('[data-testid="xiao-price-duration-0"]').setValue('6')
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(createAccount).toHaveBeenCalledWith(expect.objectContaining({
      name: 'Provider B',
      platform: 'xiaoapi',
      type: 'apikey',
      concurrency: 4,
      priority: 2,
      group_ids: [7],
      credentials: expect.objectContaining({
        base_url: 'https://provider-b.example.com',
        api_key: 'secret-b',
        video_protocol: 'openai_sora',
        model_mapping: { 'customer-model': 'provider-model' },
        video_pricing: [expect.objectContaining({
          model: 'customer-model',
          resolution: '544p',
          price_per_second: 0,
          default_duration: 6
        })]
      })
    }))
  })

  it('configures AIStartLab with its OpenAI/Sora compatible endpoint and an unknown cost', async () => {
    listAccounts.mockResolvedValue(listResponse([]))
    const wrapper = await openForm(true)

    await wrapper.get('[data-testid="xiao-name"]').setValue('AIStartLab')
    expect((wrapper.get('[data-testid="xiao-base-url"]').element as HTMLInputElement).value)
      .toBe('https://api.video.aistarslab.com/openai')
    await wrapper.get('[data-testid="xiao-api-key"]').setValue('rotated-secret')
    await wrapper.get('[data-testid="xiao-group-7"]').setValue(true)
    await wrapper.get('[data-testid="xiao-add-mapping"]').trigger('click')
    await wrapper.get('[data-testid="xiao-mapping-public-0"]').setValue('customer-video')
    await wrapper.get('[data-testid="xiao-mapping-upstream-0"]').setValue('12:provider-video')
    await wrapper.get('[data-testid="xiao-price-model-0"]').setValue('customer-video')
    await wrapper.get('[data-testid="xiao-price-resolution-0"]').setValue('720p')
    await wrapper.get('[data-testid="xiao-price-duration-0"]').setValue('5')
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(createAccount).toHaveBeenCalledWith(expect.objectContaining({
      credentials: expect.objectContaining({
        base_url: 'https://api.video.aistarslab.com/openai',
        video_protocol: 'openai_sora',
        model_mapping: { 'customer-video': '12:provider-video' }
      })
    }))
    const credentials = createAccount.mock.calls[0][0].credentials
    expect(credentials.video_pricing[0]).not.toHaveProperty('cost_per_unit')
    expect(credentials.video_pricing[0].price_per_second).toBe(0)
    expect(credentials).not.toHaveProperty('video_markup_multiplier')
  })

  it('fetches and batch imports AIStartLab models before creating the account', async () => {
    listAccounts.mockResolvedValue(listResponse([]))
    syncUpstreamModelsPreview.mockResolvedValue({
      models: ['12:provider-video'],
      model_specs: [
        {
          id: '12:provider-video',
          resolution: '720p',
          upstream_cost: 500,
          cost_currency: 'CREDITS',
          cost_unit: 'request',
          default_duration: 5,
          default_resolution: true
        },
        {
          id: '12:provider-video',
          resolution: '1080p',
          upstream_cost: 1000,
          cost_currency: 'CREDITS',
          cost_unit: 'request',
          default_duration: 5
        }
      ],
      pricing_source: 'aistartlab_config'
    })
    const wrapper = await openForm(true)

    await wrapper.get('[data-testid="xiao-api-key"]').setValue('rotated-secret')
    await wrapper.get('[data-testid="xiao-fetch-models"]').trigger('click')
    await flushPromises()

    expect(syncUpstreamModelsPreview).toHaveBeenCalledWith({
      platform: 'xiaoapi',
      type: 'apikey',
      base_url: 'https://api.video.aistarslab.com/openai',
      api_key: 'rotated-secret',
      video_protocol: 'openai_sora'
    })
    expect(wrapper.get('[data-testid="xiao-model-picker"]').isVisible()).toBe(true)
    expect(wrapper.find('[data-testid="xiao-markup-multiplier"]').exists()).toBe(false)

    await wrapper.get('[data-testid="xiao-import-models"]').trigger('click')
    expect((wrapper.get('[data-testid="xiao-mapping-public-0"]').element as HTMLInputElement).value)
      .toBe('12:provider-video')
    expect((wrapper.get('[data-testid="xiao-mapping-upstream-0"]').element as HTMLInputElement).value)
      .toBe('12:provider-video')
    expect((wrapper.get('[data-testid="xiao-price-model-0"]').element as HTMLInputElement).value)
      .toBe('12:provider-video')
    expect((wrapper.get('[data-testid="xiao-price-resolution-0"]').element as HTMLInputElement).value)
      .toBe('720p')
    expect((wrapper.get('[data-testid="xiao-cost-unit-0"]').element as HTMLInputElement).value)
      .toBe('5')
    expect((wrapper.get('[data-testid="xiao-price-unit-0"]').element as HTMLSelectElement).value)
      .toBe('per_request')
    expect((wrapper.get('[data-testid="xiao-price-resolution-1"]').element as HTMLInputElement).value)
      .toBe('1080p')
    expect((wrapper.get('[data-testid="xiao-cost-unit-1"]').element as HTMLInputElement).value)
      .toBe('10')
    expect(wrapper.find('[data-testid="xiao-model-picker"]').exists()).toBe(false)
    expect(showSuccess).toHaveBeenCalledWith('admin.xiaoVideo.modelsImported')
    await wrapper.get('[data-testid="xiao-name"]').setValue('Imported')
    await wrapper.get('form').trigger('submit')
    expect(createAccount.mock.calls[0][0].credentials.video_pricing).toMatchObject([
      { billing_unit: 'per_request', cost_per_unit: 5, price_per_second: 0 },
      { billing_unit: 'per_request', cost_per_unit: 10, price_per_second: 0 }
    ])
    wrapper.unmount()
  })

  it('uses compatible upstream USD prices as 1:1 internal costs', async () => {
    listAccounts.mockResolvedValue(listResponse([]))
    syncUpstreamModelsPreview.mockResolvedValue({
      models: ['compatible-video'],
      model_specs: [{
        id: 'compatible-video',
        resolution: '720p',
        upstream_cost: 0.2,
        cost_currency: 'USD',
        cost_unit: 'second',
        default_duration: 4
      }],
      pricing_source: 'model_list'
    })
    const wrapper = await openForm(true)

    await wrapper.get('[data-testid="xiao-base-url"]').setValue('https://compatible.example.com')
    await wrapper.get('[data-testid="xiao-api-key"]').setValue('compatible-secret')
    await wrapper.get('[data-testid="xiao-fetch-models"]').trigger('click')
    await flushPromises()
    await wrapper.get('[data-testid="xiao-import-models"]').trigger('click')

    expect(syncUpstreamModelsPreview).toHaveBeenCalledWith({
      platform: 'xiaoapi',
      type: 'apikey',
      base_url: 'https://compatible.example.com',
      api_key: 'compatible-secret',
      video_protocol: 'openai_sora'
    })
    expect((wrapper.get('[data-testid="xiao-cost-unit-0"]').element as HTMLInputElement).value)
      .toBe('0.2')
  })

  it('converts AIStartLab per-second and per-request credits to purchase costs', async () => {
    listAccounts.mockResolvedValue(listResponse([]))
    syncUpstreamModelsPreview.mockResolvedValue({
      models: ['grok-imagine-video-1.0', 'gemini-omni-flash'],
      model_specs: [
        {
          id: 'grok-imagine-video-1.0',
          resolution: '480p',
          upstream_cost: 9,
          cost_currency: 'CREDITS',
          cost_unit: 'second',
          default_duration: 1,
          default_resolution: true
        },
        {
          id: 'gemini-omni-flash',
          resolution: '720p',
          upstream_cost: 150,
          cost_currency: 'CREDITS',
          cost_unit: 'request',
          default_duration: 10,
          default_resolution: true
        }
      ],
      pricing_source: 'aistartlab_config'
    })
    const wrapper = await openForm(true)

    await wrapper.get('[data-testid="xiao-api-key"]').setValue('rotated-secret')
    await wrapper.get('[data-testid="xiao-fetch-models"]').trigger('click')
    await flushPromises()
    await wrapper.get('[data-testid="xiao-import-models"]').trigger('click')

    expect((wrapper.get('[data-testid="xiao-price-model-0"]').element as HTMLInputElement).value)
      .toBe('gemini-omni-flash')
    expect((wrapper.get('[data-testid="xiao-cost-unit-0"]').element as HTMLInputElement).value)
      .toBe('1.5')
    expect((wrapper.get('[data-testid="xiao-price-unit-0"]').element as HTMLSelectElement).value)
      .toBe('per_request')
    expect((wrapper.get('[data-testid="xiao-price-duration-0"]').element as HTMLInputElement).value)
      .toBe('10')
    expect((wrapper.get('[data-testid="xiao-price-model-1"]').element as HTMLInputElement).value)
      .toBe('grok-imagine-video-1.0')
    expect((wrapper.get('[data-testid="xiao-cost-unit-1"]').element as HTMLInputElement).value)
      .toBe('0.09')
    expect((wrapper.get('[data-testid="xiao-price-duration-1"]').element as HTMLInputElement).value)
      .toBe('1')
  })

  it('maps models without creating zero-cost or hidden default-duration rules', async () => {
    listAccounts.mockResolvedValue(listResponse([]))
    syncUpstreamModelsPreview.mockResolvedValue({
      models: ['model-without-price'],
      model_specs: [{ id: 'model-without-price', resolution: '720p' }],
      pricing_source: 'model_list',
      pricing_note: 'aistartlab_config_unavailable'
    })
    const wrapper = await openForm(true)

    await wrapper.get('[data-testid="xiao-api-key"]').setValue('video-secret')
    await wrapper.get('[data-testid="xiao-fetch-models"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="xiao-pricing-note"]').exists()).toBe(true)

    await wrapper.get('[data-testid="xiao-import-models"]').trigger('click')
    expect((wrapper.get('[data-testid="xiao-mapping-upstream-0"]').element as HTMLInputElement).value)
      .toBe('model-without-price')
    expect((wrapper.get('[data-testid="xiao-price-model-0"]').element as HTMLInputElement).value).toBe('')
    expect(showInfo).toHaveBeenCalledWith('admin.xiaoVideo.importedWithoutPricing')
  })

  it('uses saved credentials when fetching models for an unchanged account', async () => {
    const wrapper = await openForm()

    await wrapper.get('[data-testid="xiao-fetch-models"]').trigger('click')
    await flushPromises()

    expect(syncUpstreamModels).toHaveBeenCalledWith(41)
    expect(syncUpstreamModelsPreview).not.toHaveBeenCalled()
  })

  it('fills missing specifications for an existing mapping without duplicating it', async () => {
    const account = xiaoAccount({
      credentials: {
        base_url: 'https://api.video.aistarslab.com/openai',
        video_protocol: 'openai_sora',
        model_mapping: { 'grok-public': 'grok-imagine-video-1.0' },
        video_pricing: []
      }
    })
    listAccounts.mockResolvedValue(listResponse([account]))
    getAccount.mockResolvedValue(account)
    syncUpstreamModels.mockResolvedValue({
      models: ['grok-imagine-video-1.0'],
      model_specs: [{
        id: 'grok-imagine-video-1.0',
        resolution: '480p',
        upstream_cost: 9,
        cost_currency: 'CREDITS',
        cost_unit: 'second',
        default_duration: 1,
        default_resolution: true
      }],
      pricing_source: 'aistartlab_config'
    })
    const wrapper = await openForm(false, true)

    await wrapper.get('[data-testid="xiao-fetch-models"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="xiao-account-markup-multiplier"]').exists()).toBe(false)
    expect((wrapper.get('[data-testid="xiao-cost-unit-0"]').element as HTMLInputElement).value)
      .toBe('0.09')
    expect(wrapper.findAll('[data-testid^="xiao-mapping-upstream-"]')).toHaveLength(0)
    expect((wrapper.get('[data-testid="xiao-price-model-0"]').element as HTMLInputElement).value)
      .toBe('grok-public')
    expect((wrapper.get('[data-testid="xiao-cost-unit-0"]').element as HTMLInputElement).value)
      .toBe('0.09')
  })

  it.each([
    { cost: undefined, unit: 'second', expected: '0.2' },
    { cost: undefined, unit: 'request', expected: '' },
    { cost: 0, unit: 'second', expected: '0' },
    { cost: 0.07, unit: 'second', expected: '0.07' }
  ])('refreshes a $unit quote for stored cost $cost without changing the legacy price', async ({ cost, unit, expected }) => {
    const account = xiaoAccount({
      credentials: {
        video_protocol: 'openai_sora',
        base_url: 'https://upstream.example.com',
        model_mapping: { 'public-video': 'provider-video-v2' },
        video_markup_multiplier: 2.75,
        video_pricing: [{
          model: 'public-video',
          resolution: '720p',
          cost_per_unit: cost,
          price_per_second: 0.42,
          default_duration: 8,
          default_resolution: true
        }]
      }
    })
    listAccounts.mockResolvedValue(listResponse([account]))
    getAccount.mockResolvedValue(account)
    syncUpstreamModels.mockResolvedValue({
      models: ['provider-video-v2'],
      model_specs: [{
        id: 'provider-video-v2',
        resolution: '720p',
        upstream_cost: 0.2,
        cost_currency: 'USD',
        cost_unit: unit,
        default_duration: 4,
        default_resolution: true
      }],
      pricing_source: 'model_list'
    })
    const wrapper = await openForm(false, true)
    const costField = wrapper.get('[data-testid="xiao-cost-unit-0"]').element as HTMLInputElement
    expect(costField.value).toBe(String(cost ?? ''))
    await wrapper.get('[data-testid="xiao-fetch-models"]').trigger('click')
    await flushPromises()

    expect(costField.value).toBe(expected)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    const credentials = updateAccount.mock.calls[0][1].credentials
    expect(credentials.video_markup_multiplier).toBe(2.75)
    expect(credentials.video_pricing[0]).toMatchObject({ price_per_second: 0.42, default_duration: 8 })
    if (expected === '') expect(credentials.video_pricing[0]).not.toHaveProperty('cost_per_unit')
    else expect(credentials.video_pricing[0].cost_per_unit).toBe(Number(expected))
    wrapper.unmount()
  })

  it('keeps explicit zero costs and units across refresh and merges capabilities for configured models only', async () => {
    const account = xiaoAccount()
    account.credentials = {
      ...account.credentials,
      video_capabilities: { 'provider-video-v2': { durations: [4, 8], supports_start_frame: true } },
      video_pricing: [{ model: 'public-video', resolution: '720p', price_per_second: 0.36, cost_per_unit: 0, default_duration: 8, default_resolution: true }]
    }
    getAccount.mockResolvedValue(account)
    syncUpstreamModels.mockResolvedValue({
      models: ['provider-video-v2', 'other-model'],
      model_specs: [
        { id: 'provider-video-v2', resolution: '720p', upstream_cost: 3, cost_currency: 'USD', cost_unit: 'request', default_duration: 4, aspect_ratios: ['16:9'] },
        { id: 'other-model', durations: [2] }
      ]
    })
    const wrapper = await openForm(false, true)
    await wrapper.get('[data-testid="xiao-fetch-models"]').trigger('click')
    await flushPromises()
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    const credentials = updateAccount.mock.calls[0][1].credentials
    expect(credentials.video_pricing[0]).toMatchObject({ price_per_second: 0.36, cost_per_unit: 0, default_duration: 8 })
    expect(credentials.video_pricing[0]).not.toHaveProperty('billing_unit')
    expect(credentials.video_capabilities).toEqual({
      'provider-video-v2': { durations: [4, 8], supports_start_frame: true, aspect_ratios: ['16:9'] }
    })
    wrapper.unmount()
  })

  it('fills only a matching direct-model cost when the provider omits default durations', async () => {
    const account = xiaoAccount()
    account.credentials = {
      ...account.credentials,
      model_mapping: {},
      video_pricing: [{ model: 'direct', resolution: '720p', price_per_second: 0.3, default_duration: 6, default_resolution: true }]
    }
    getAccount.mockResolvedValue(account)
    syncUpstreamModels.mockResolvedValue({
      models: ['direct'],
      model_specs: [
        { id: 'direct', resolution: '720p', upstream_cost: 8, cost_currency: 'CREDITS', cost_unit: 'second' },
        { id: 'direct', resolution: '720p', upstream_cost: 0.5, cost_currency: 'USD', cost_unit: 'request' },
        { id: 'direct', resolution: '720p', upstream_cost: 0.03, cost_currency: 'USD', cost_unit: 'second' },
        { id: 'direct', resolution: '1080p', upstream_cost: 0.1, cost_currency: 'USD', cost_unit: 'second' }
      ],
      pricing_source: 'model_list'
    })
    const wrapper = await openForm(false, true)
    await wrapper.get('[data-testid="xiao-fetch-models"]').trigger('click')
    await flushPromises()
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    const credentials = updateAccount.mock.calls[0][1].credentials
    expect(credentials.video_pricing).toMatchObject([
      { model: 'direct', resolution: '720p', cost_per_unit: 0.03, default_duration: 6, price_per_second: 0.3 }
    ])
    expect(credentials.model_mapping).toEqual({})
    wrapper.unmount()
  })

  it('validates the reference cost factor and clears the override for provider defaults', async () => {
    const account = xiaoAccount()
    account.credentials = { ...account.credentials, reference_video_multiplier: 2 }
    getAccount.mockResolvedValue(account)
    const wrapper = await openForm(false, true)
    const multiplier = wrapper.get('[data-testid="xiao-reference-multiplier"]')
    expect((multiplier.element as HTMLInputElement).value).toBe('2')
    expect(wrapper.get('.reference').text()).toContain('$1.28')
    await multiplier.setValue('0.5')
    await wrapper.get('form').trigger('submit')
    expect(updateAccount).not.toHaveBeenCalled()
    await multiplier.setValue('1.25')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(updateAccount.mock.calls[0][1].credentials.reference_video_multiplier).toBe(1.25)
    expect(wrapper.find('form').exists()).toBe(false)
    await wrapper.get('[data-testid="video-edit-41"]').trigger('click')
    await flushPromises()
    await wrapper.get('[data-testid="xiao-reference-multiplier"]').setValue('')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(updateAccount.mock.calls[1][1].credentials).not.toHaveProperty('reference_video_multiplier')
    wrapper.unmount()
  })

  it('ignores results arriving after switching to a fresh connection', async () => {
    let resolve!: (value: { models: string[] }) => void
    syncUpstreamModels.mockReturnValue(new Promise(r => { resolve = r }))
    const wrapper = await openForm()
    await wrapper.get('[data-testid="xiao-fetch-models"]').trigger('click')
    await wrapper.get('[data-testid="xiao-api-key"]').setValue('changed')
    resolve({ models: ['from-old-connection'] })
    await flushPromises()
    expect(wrapper.find('[data-testid="xiao-model-picker"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="xiao-test"]').attributes('disabled')).toBeDefined()
    wrapper.unmount()
  })

  it('does not create a guessed 720p cost for a model without resolution data', async () => {
    syncUpstreamModels.mockResolvedValue({
      models: ['no-resolution'],
      model_specs: [{ id: 'no-resolution', cost_unit: 'second', default_duration: 5, upstream_cost: 1, cost_currency: 'USD' }]
    })
    const wrapper = await openForm()
    await wrapper.get('[data-testid="xiao-fetch-models"]').trigger('click')
    await flushPromises()
    await wrapper.get('[data-testid="xiao-import-models"]').trigger('click')
    expect(wrapper.findAll('[data-testid^="xiao-mapping-public-"]')).toHaveLength(2)
    expect(wrapper.findAll('[data-testid^="xiao-price-model-"]')).toHaveLength(0)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(updateAccount.mock.calls[0][1].credentials.video_pricing).toEqual(xiaoAccount().credentials?.video_pricing)
    wrapper.unmount()
  })

  it('locks old adapter configurations even when the protocol label is compatible', async () => {
    const account = xiaoAccount()
    account.credentials = { ...account.credentials, video_adapter: { version: 1 } }
    getAccount.mockResolvedValue(account)
    const wrapper = await openForm()
    expect(wrapper.find('[data-testid="xiao-test"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="xiao-save"]').exists()).toBe(false)
    await wrapper.get('form').trigger('submit')
    expect(updateAccount).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('tests and deletes the selected upstream through account APIs', async () => {
    const wrapper = await openForm()

    await wrapper.get('[data-testid="xiao-test"]').trigger('click')
    await flushPromises()
    expect(testAccount).toHaveBeenCalledWith(41)
    expect(showSuccess).toHaveBeenCalledWith('connected')

    await wrapper.get('[data-testid="video-cancel"]').trigger('click')
    await wrapper.get('[data-testid="video-delete-41"]').trigger('click')
    expect(deleteAccount).not.toHaveBeenCalled()
    wrapper.getComponent({ name: 'ConfirmDialog' }).vm.$emit('confirm')
    await flushPromises()
    expect(deleteAccount).toHaveBeenCalledWith(41)

    wrapper.unmount()
  })
})
