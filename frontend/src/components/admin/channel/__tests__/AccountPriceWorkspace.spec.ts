import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import AccountPriceWorkspace from '../AccountPriceWorkspace.vue'

const { accounts, route, showError, showSuccess } = vi.hoisted(() => ({
  accounts: { list: vi.fn(), getById: vi.fn(), update: vi.fn(), bulkUpdate: vi.fn() },
  route: { query: {} as Record<string, string> },
  showError: vi.fn(),
  showSuccess: vi.fn()
}))
vi.mock('@/api/admin', () => ({ adminAPI: { accounts } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError, showSuccess }) }))
vi.mock('vue-router', () => ({ useRoute: () => route, useRouter: () => ({ replace: vi.fn() }) }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/composables/usePersistedPageSize', () => ({ getPersistedPageSize: () => 20 }))

const entry = { id: 7, name: 'demo', type: 'apikey', platform: 'openai', rate_multiplier: 1.25 }
beforeEach(() => {
  vi.clearAllMocks()
  route.query = { tab: 'accounts', account: '7' }
  accounts.getById.mockResolvedValue(entry)
  accounts.list.mockResolvedValue({ items: [entry], total: 1 })
  accounts.update.mockResolvedValue(entry)
  accounts.bulkUpdate.mockResolvedValue({ success: 2, failed: 0 })
})
afterEach(() => window.history.replaceState({}, '', '/'))

async function open() {
  const wrapper = mount(AccountPriceWorkspace, {
    global: { stubs: { Pagination: true, RouterLink: true, teleport: true } }
  })
  await flushPromises()
  return wrapper
}

describe('账号倍率', () => {
  it('允许显式零倍率，仅提交调整字段', async () => {
    const wrapper = await open()
    const rate = wrapper.get('[data-testid="account-rate-multiplier"]')
    await rate.setValue('-1')
    await wrapper.get('form#account-price-form').trigger('submit')
    expect(accounts.update).not.toHaveBeenCalled()
    await rate.setValue('0')
    await wrapper.get('form#account-price-form').trigger('submit')
    expect(accounts.update).toHaveBeenCalledWith(7, { rate_multiplier: 0 })
    wrapper.unmount()
  })
  it('开启同步时同时启用探测，不覆盖当前倍率', async () => {
    const wrapper = await open()
    await wrapper.get('[data-testid="upstream-billing-rate-sync"]').trigger('click')
    expect(wrapper.find('[data-testid="account-rate-multiplier"]').exists()).toBe(false)
    await wrapper.get('form#account-price-form').trigger('submit')
    expect(accounts.update).toHaveBeenCalledWith(7, {
      upstream_billing_rate_sync_enabled: true, upstream_billing_probe_enabled: true
    })
    wrapper.unmount()
  })
  it('单独关闭同步时保留探测及当前倍率', async () => {
    accounts.getById.mockResolvedValue({ ...entry, extra: { upstream_billing_rate_sync_enabled: true } })
    const wrapper = await open()
    await wrapper.get('[data-testid="upstream-billing-rate-sync"]').trigger('click')
    await wrapper.get('form#account-price-form').trigger('submit')
    expect(accounts.update).toHaveBeenCalledWith(7, { upstream_billing_rate_sync_enabled: false })
    wrapper.unmount()
  })
  it('传入具体选择范围，遇到同步冲突保留草稿', async () => {
    route.query = { tab: 'accounts', bulk: '1' }
    window.history.replaceState({ accountPriceIds: [12, 31] }, '', '/')
    accounts.bulkUpdate.mockRejectedValueOnce({ reason: 'UPSTREAM_BILLING_RATE_SYNC_BULK_CONFLICT' })
    const wrapper = await open()
    await wrapper.get('[data-testid="account-rate-multiplier"]').setValue('0.75')
    await wrapper.get('form#account-price-form').trigger('submit')
    await flushPromises()
    expect(accounts.bulkUpdate).toHaveBeenCalledWith([12, 31], { rate_multiplier: 0.75 })
    expect(wrapper.get('[role="alert"]').text()).toContain('rateSyncConflict')
    wrapper.unmount()
  })
  it('缺少批量选择范围时不降级为所有账号', async () => {
    route.query = { tab: 'accounts', bulk: '1' }
    const wrapper = await open()
    expect(showError).toHaveBeenCalled()
    expect(wrapper.find('form#account-price-form').exists()).toBe(false)
    expect(accounts.bulkUpdate).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it.each(['oauth', 'setup-token', 'apikey'])('单独编辑 %s 上游长上下文计费，仅补丁更新一个字段', async type => {
    accounts.getById.mockResolvedValue({ ...entry, type, extra: {
      openai_long_context_billing_enabled: true, upstream_billing_rate_sync_enabled: true, private_option: 1
    } })
    const wrapper = await open()
    await wrapper.get('[data-testid="account-context-tab"]').trigger('click')
    const toggle = wrapper.get('[data-testid="openai-long-context-billing-toggle"]')
    expect(toggle.attributes('aria-checked')).toBe('true')
    await toggle.trigger('click')
    await wrapper.get('form#account-price-form').trigger('submit')
    expect(accounts.update).not.toHaveBeenCalled()
    expect(accounts.bulkUpdate).toHaveBeenCalledWith([7], { extra: { openai_long_context_billing_enabled: false } })
    wrapper.unmount()
  })
  it.each([{ platform: 'anthropic' }, { type: 'bedrock' }, { parent_account_id: 9 }])('不允许直接修改不适用的 %j 账号', async extra => {
    accounts.getById.mockResolvedValue({ ...entry, ...extra })
    const wrapper = await open()
    expect(wrapper.find('[data-testid="account-context-tab"]').exists()).toBe(false)
    wrapper.unmount()
  })
  it('全部绑定分组启用长上下文阶梯价时不重复提供账号开关', async () => {
    accounts.getById.mockResolvedValue({ ...entry, group_ids: [1], groups: [{ id: 1, long_context_pricing_enabled: true }] })
    const wrapper = await open()
    await wrapper.get('[data-testid="account-context-tab"]').trigger('click')
    expect(wrapper.find('[data-testid="openai-long-context-billing-toggle"]').exists()).toBe(false)
    expect(wrapper.text()).toContain('沿用分组设置')
    wrapper.unmount()
  })
  it.each([{}, { openai_long_context_billing_enabled: 'false' }])('旧值 %j 默认关闭，允许显式开启', async extra => {
    accounts.getById.mockResolvedValue({ ...entry, extra })
    const wrapper = await open()
    await wrapper.get('[data-testid="account-context-tab"]').trigger('click')
    const toggle = wrapper.get('[data-testid="openai-long-context-billing-toggle"]')
    expect(toggle.attributes('aria-checked')).toBe('false')
    await toggle.trigger('click')
    await wrapper.get('form#account-price-form').trigger('submit')
    expect(accounts.bulkUpdate).toHaveBeenCalledWith([7], { extra: { openai_long_context_billing_enabled: true } })
    wrapper.unmount()
  })
  it.each([0, 1])('确认筛选结果的具体 ID，失败 %i 条时报告影子继承', async failed => {
    route.query = { tab: 'accounts', bulk: '1' }
    window.history.replaceState({ accountPriceFilters: {
      platform: 'openai', type: 'oauth', status: 'active', search: '', group: '', privacy_mode: ''
    } }, '', '/')
    accounts.list.mockResolvedValue({ items: [entry, { ...entry, id: 15, parent_account_id: 7 }], total: 2 })
    accounts.bulkUpdate.mockResolvedValue({ success: 2 - failed, failed, long_context_inherited_count: 1 })
    const wrapper = await open()
    await wrapper.get('[data-testid="account-context-tab"]').trigger('click')
    await wrapper.get('[data-testid="bulk-context"]').setValue('enable')
    await wrapper.get('form#account-price-form').trigger('submit')
    await flushPromises()
    expect(accounts.bulkUpdate).toHaveBeenCalledWith([7, 15], { extra: { openai_long_context_billing_enabled: true } })
    if (failed) expect(showError).toHaveBeenCalledWith('admin.accounts.bulkEdit.partialSuccessWithInherited')
    else expect(showSuccess).toHaveBeenCalledWith('admin.accounts.bulkEdit.successWithInherited')
    wrapper.unmount()
  })
  it('全影子账号批量操作保留错误提示，未明确选择时不发送', async () => {
    route.query = { tab: 'accounts' }
    accounts.list.mockResolvedValue({ items: [{ ...entry, parent_account_id: 3 }], total: 1 })
    accounts.bulkUpdate.mockRejectedValueOnce({ reason: 'OPENAI_LONG_CONTEXT_PARENT_REQUIRED' })
    const wrapper = await open()
    await wrapper.get('tbody input[type="checkbox"]').setValue(true)
    await wrapper.get('[data-testid="account-bulk-open"]').trigger('click')
    await wrapper.get('[data-testid="account-context-tab"]').trigger('click')
    await wrapper.get('form#account-price-form').trigger('submit')
    expect(accounts.bulkUpdate).not.toHaveBeenCalled()
    await wrapper.get('[data-testid="bulk-context"]').setValue('disable')
    await wrapper.get('form#account-price-form').trigger('submit')
    await flushPromises()
    expect(accounts.bulkUpdate).toHaveBeenCalledWith([7], { extra: { openai_long_context_billing_enabled: false } })
    expect(wrapper.get('[role="alert"]').text()).toContain('longContextParentRequired')
    wrapper.unmount()
  })
})
