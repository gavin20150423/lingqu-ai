import { defineComponent, h, type PropType } from 'vue'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { Channel, ChannelModelPricing } from '@/api/admin/channels'
import type { PricingFormEntry } from '@/components/admin/channel/types'
import { resetPlatformCatalog } from '@/constants/platformCatalog'
import ChannelsView from '@/views/admin/ChannelsView.vue'
import ChannelRules from '@/components/admin/channel/ChannelRules.vue'

const { listChannels, getAllGroups, updateChannel, createChannel, getAccountById, showSuccess, showError } =
  vi.hoisted(() => ({
    listChannels: vi.fn(),
    getAllGroups: vi.fn(),
    updateChannel: vi.fn(),
    createChannel: vi.fn(),
    getAccountById: vi.fn(),
    showSuccess: vi.fn(),
    showError: vi.fn()
  }))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    channels: {
      list: listChannels,
      update: updateChannel,
      create: createChannel,
      syncPricingModels: vi.fn(),
      remove: vi.fn()
    },
    groups: { getAll: getAllGroups, getAllIncludingInactive: getAllGroups },
    accounts: { getById: getAccountById },
    settings: { getWebSearchEmulationConfig: vi.fn().mockResolvedValue({ enabled: false }) }
  }
}))

vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess, showError }) }))

vi.mock('vue-i18n', async () => ({
  ...await vi.importActual<typeof import('vue-i18n')>('vue-i18n'),
  // 返回 key 本身，便于断言「渲染了哪个文案」
  useI18n: () => ({ t: (key: string) => key })
}))

// DataTable 真组件依赖列渲染函数；这里退化成「每行渲染 actions 插槽」，
// 让测试能点到行内的编辑按钮。
const DataTableStub = defineComponent({
  name: 'DataTable',
  props: {
    columns: { type: Array, default: () => [] },
    data: { type: Array, default: () => [] }
  },
  setup(props, { slots }) {
    return () => h('div', { class: 'data-table-stub' },
      (props.data as Channel[]).map(row =>
        h('div', { class: 'data-table-row', key: row.id },
          slots['cell-actions']?.({ row, value: row.id }))
      )
    )
  }
})

const ConfirmDialogStub = defineComponent({
  name: 'ConfirmDialog',
  props: {
    show: { type: Boolean, default: false },
    title: { type: String, default: '' },
    message: { type: String, default: '' },
    confirmText: { type: String, default: '' },
    cancelText: { type: String, default: '' },
    danger: { type: Boolean, default: false }
  },
  emits: ['confirm', 'cancel'],
  setup(props, { emit }) {
    return () => props.show
      ? h('div', { class: 'confirm-stub', 'data-message': props.message }, [
        h('button', { class: 'confirm-ok', onClick: () => emit('confirm') }, 'confirm'),
        h('button', { class: 'confirm-cancel', onClick: () => emit('cancel') }, 'cancel')
      ])
      : null
  }
})

function pricingFixture(models: string[]): ChannelModelPricing {
  return {
    platform: 'openai',
    models,
    billing_mode: 'token',
    input_price: 0.000003,
    output_price: 0.000015,
    cache_write_price: 0.00000375,
    cache_read_price: 0.0000003,
    image_input_price: null,
    image_output_price: null,
    per_request_price: null,
    intervals: [],
    time_pricing: null
  }
}

function channelFixture(overrides: Partial<Channel> = {}): Channel {
  return {
    id: 3,
    name: '国模',
    description: 'GLM / DeepSeek / Kimi / MiniMax 渠道',
    status: 'active',
    billing_model_source: 'channel_mapped',
    restrict_models: true,
    features_config: {},
    group_ids: [142],
    model_pricing: [pricingFixture(['glm-5.3']), pricingFixture(['kimi-k3'])],
    model_mapping: {},
    apply_pricing_to_account_stats: false,
    account_stats_pricing_rules: [],
    created_at: '2026-09-16T01:14:35Z',
    updated_at: '2026-10-12T03:19:51Z',
    ...overrides
  }
}

const PricingEntryCardStub = defineComponent({
  name: 'PricingEntryCard',
  props: {
    entry: { type: Object as PropType<PricingFormEntry>, required: true },
    enableTimePricing: Boolean,
    platform: String,
  },
  emits: ['update', 'remove'],
  template: '<div class="pricing-entry">{{ entry.models.join(",") }}</div>'
})

function mountView() {
  return mount(ChannelsView, {
    global: {
      stubs: {
        AppLayout: defineComponent({ template: '<main><slot /></main>' }),
        TablePageLayout: defineComponent({
          template: '<section><slot name="filters" /><slot name="table" /><slot name="pagination" /></section>'
        }),
        BaseDialog: defineComponent({
          props: ['show'],
          template: '<section v-if="show"><slot /><slot name="footer" /></section>'
        }),
        DataTable: DataTableStub,
        ConfirmDialog: ConfirmDialogStub,
        PricingEntryCard: PricingEntryCardStub,
        Pagination: true,
        EmptyState: true,
        Select: true,
        Icon: true,
        PlatformIcon: true,
        Toggle: true
      }
    }
  })
}

async function openEditDialog(wrapper: VueWrapper) {
  await flushPromises()
  const editButton = wrapper.findAll('button').find(button => button.text() === 'common.edit')
  expect(editButton, '未能找到行内编辑按钮').toBeDefined()
  await editButton!.trigger('click')
  await flushPromises()
}

/** 平台勾选区里的复选框（按平台名定位 label）。 */
function platformCheckbox(wrapper: VueWrapper, platform: string) {
  const label = wrapper.findAll('label')
    .find(item => item.text() === `admin.groups.platforms.${platform}`)
  expect(label, `未找到平台 ${platform} 的勾选项`).toBeDefined()
  return label!.find('input[type="checkbox"]')
}

/** 提交按钮在 BaseDialog 的 footer 里，靠 form 属性关联表单；jsdom 下点 click 不会触发 submit，直接派发 submit 事件。 */
async function submitForm(wrapper: VueWrapper) {
  const form = wrapper.find('form#channel-form')
  expect(form.exists(), '未找到渠道表单').toBe(true)
  await form.trigger('submit')
  await flushPromises()
}

async function mountRules(channel: Channel) {
  const groups = await getAllGroups()
  return mount(ChannelRules, {
    props: { channel, groups, platform: 'openai' },
    global: { stubs: {
      BaseDialog: defineComponent({ template: '<section><slot /><slot name="footer" /></section>' }),
      ConfirmDialog: ConfirmDialogStub, PricingEntryCard: PricingEntryCardStub, Icon: true, Toggle: true
    } }
  })
}
async function reviewRules(wrapper: VueWrapper) {
  await wrapper.get('#price-rules-form').trigger('submit')
  await flushPromises()
}
async function saveRules(wrapper: VueWrapper) {
  await reviewRules(wrapper)
  expect(updateChannel).not.toHaveBeenCalled()
  await wrapper.get('.confirm-ok').trigger('click')
  await flushPromises()
}

function visiblePricingEntries(wrapper: VueWrapper) {
  return wrapper.findAll('.pricing-entry').filter(entry => entry.isVisible())
}

function updateCalls() {
  return updateChannel.mock.calls as Array<[number, Record<string, unknown>]>
}

function lastUpdateBody() {
  const calls = updateCalls()
  expect(calls.length, '未调用更新接口').toBeGreaterThan(0)
  return calls[calls.length - 1][1]
}

describe('ChannelsView 渠道定价保存守卫', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    localStorage.clear()
    resetPlatformCatalog()
    getAccountById.mockResolvedValue({ id: 1, name: 'acc' })
    getAllGroups.mockResolvedValue([
      {
        id: 142,
        name: '国模订阅',
        platform: 'composite',
        subscription_type: 'subscription',
        status: 'active'
      }
    ])
    updateChannel.mockResolvedValue(undefined)
    createChannel.mockResolvedValue(undefined)
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('已有渠道提供对应的价格中心入口，打开草稿时不跳转', async () => {
    listChannels.mockResolvedValue({ items: [channelFixture()], total: 1 })
    const wrapper = mountView()
    await flushPromises()
    const selector = '[data-testid="channel-price-center"]'
    expect(wrapper.get(selector).attributes('href')).toBe('/admin/price-center?channel=3')
    await openEditDialog(wrapper)
    expect(wrapper.find(selector).exists()).toBe(false)
    expect(updateChannel).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('跨平台分组按实际采购平台展示，保存保留原优先级及采购分时', async () => {
    const pricing = pricingFixture(['cost-model'])
    pricing.time_pricing = {
      timezone: 'Asia/Shanghai', weekdays_only: true,
      periods: [{ start_time: '09:00', end_time: '10:00:05', multiplier: 0.75 }],
    }
    const channel = channelFixture({
      group_ids: [143, 142],
      model_pricing: [{ ...pricingFixture(['sale-model']), platform: 'anthropic' }],
      account_stats_pricing_rules: [
        { name: '采购价', group_ids: [143, 142], account_ids: [], pricing: [pricing] },
        { name: '现有手工规则', group_ids: [143], account_ids: [], pricing: [{ ...pricingFixture(['alt']), platform: 'anthropic' }] },
      ],
    })
    listChannels.mockResolvedValue({ items: [channel], total: 1 })
    getAllGroups.mockResolvedValue([
      { id: 143, name: 'Claude', platform: 'anthropic', status: 'active' },
      { id: 142, name: '国模订阅', platform: 'composite', status: 'active' },
    ])
    const wrapper = await mountRules(channel)
    expect(visiblePricingEntries(wrapper).map(card => card.text())).toEqual(['cost-model'])
    const card = wrapper.findAllComponents(PricingEntryCardStub).find(c => c.text() === 'cost-model')!
    expect(card.props('enableTimePricing')).toBe(true)
    expect(card.props('entry').time_pricing.periods[0]).toEqual({
      start_time: '09:00:00', end_time: '10:00:05', multiplier: '0.75',
    })
    card.vm.$emit('update', { ...card.props('entry'), output_price: 18 })
    await saveRules(wrapper)
    const body = lastUpdateBody()
    expect(body.account_stats_pricing_rules).toMatchObject([
      {
        name: '采购价', group_ids: [143, 142], pricing: [{
          platform: 'openai', input_price: 3e-6,
          time_pricing: {
            timezone: 'Asia/Shanghai', weekdays_only: true,
            periods: [{ start_time: '09:00', end_time: '10:00:05', multiplier: 0.75 }],
          },
        }],
      },
      { name: '现有手工规则', pricing: [{ platform: 'anthropic', time_pricing: null }] },
    ])
    expect(body).not.toHaveProperty('model_pricing')
    wrapper.unmount()
  })

  it('账号采购时段重叠时保留草稿，修正后保存独立倍率', async () => {
    const channel = channelFixture({
      account_stats_pricing_rules: [
        { name: '账号价格', group_ids: [], account_ids: [1], pricing: [pricingFixture(['upstream'])] },
      ],
    })
    listChannels.mockResolvedValue({ items: [channel], total: 1 })
    const wrapper = await mountRules(channel)
    const card = wrapper.findAllComponents(PricingEntryCardStub).find(c => c.text() === 'upstream')!
    const period = { start_time: '09:00:00', end_time: '12:00:00', multiplier: '1.25' }
    const entry = card.props('entry')
    const schedule = { timezone: 'Asia/Shanghai', weekdays_only: false, periods: [period, period] }
    card.vm.$emit('update', { ...entry, time_pricing: schedule })
    await reviewRules(wrapper)
    expect(updateChannel).not.toHaveBeenCalled()
    expect(showError).toHaveBeenCalledWith(expect.stringContaining('admin.channels.timePricingValidation.overlap'))
    expect(card.isVisible()).toBe(true)
    card.vm.$emit('update', { ...entry, time_pricing: { ...schedule, periods: [period] } })
    await saveRules(wrapper)
    expect(lastUpdateBody().account_stats_pricing_rules).toMatchObject([{
      account_ids: [1], group_ids: [],
      pricing: [{ platform: 'openai', time_pricing: { periods: [{ multiplier: 1.25 }] } }],
    }])
    wrapper.unmount()
  })

  it('取消勾选平台后不提交任何价格或清空标志', async () => {
    const channel = channelFixture({
      model_pricing: [pricingFixture(['sale']), { ...pricingFixture(['legacy']), platform: 'archived' }],
      account_stats_pricing_rules: [{ name: '采购', group_ids: [], account_ids: [1], pricing: [pricingFixture(['cost'])] }],
      apply_pricing_to_account_stats: true
    })
    listChannels.mockResolvedValue({ items: [channel], total: 1 })
    const wrapper = mountView()
    await openEditDialog(wrapper)
    expect(wrapper.find('[data-testid="platform-domestic-price"]').exists()).toBe(false)
    expect(wrapper.find('.pricing-entry').exists()).toBe(false)
    await platformCheckbox(wrapper, 'openai').setValue(false)
    await submitForm(wrapper)
    const body = lastUpdateBody()
    expect(Object.keys(body).filter(k => k.includes('pricing'))).toEqual([])
    expect(body.group_ids).toEqual([])
    wrapper.unmount()
  })

  it('最后一条售价只有在确认清空后才提交，取消保留草稿，版本不丢精度', async () => {
    const version = '2026-12-20T00:00:00.123456Z'
    const channel = channelFixture({ version, model_pricing: [pricingFixture(['sale'])] })
    const wrapper = await mountRules(channel)
    wrapper.getComponent(PricingEntryCardStub).vm.$emit('remove')
    await reviewRules(wrapper)
    expect(wrapper.get('.confirm-stub').attributes('data-message')).toContain('清空')
    await wrapper.get('.confirm-cancel').trigger('click')
    expect(updateChannel).not.toHaveBeenCalled()
    await saveRules(wrapper)
    expect(lastUpdateBody()).toEqual({ version, model_pricing: [], clear_model_pricing: true })
    expect(channel.model_pricing).toHaveLength(1)
    wrapper.unmount()
  })

  it('只清除最后一条采购规则，不提交模型售价、开关、路由或绑定', async () => {
    const channel = channelFixture({
      apply_pricing_to_account_stats: true,
      account_stats_pricing_rules: [{ name: '采购', group_ids: [], account_ids: [1], pricing: [pricingFixture(['cost'])] }]
    })
    const wrapper = await mountRules(channel)
    await wrapper.findAll('button').find(button => button.text() === 'common.delete')!.trigger('click')
    await saveRules(wrapper)
    expect(lastUpdateBody()).toEqual({ account_stats_pricing_rules: [], clear_account_stats_pricing_rules: true })
    wrapper.unmount()
  })

  it('账号成本回退开关单独提交 false，并保留已有采购配置', async () => {
    const channel = channelFixture({
      apply_pricing_to_account_stats: true,
      account_stats_pricing_rules: [{ name: '采购', group_ids: [142], account_ids: [], pricing: [pricingFixture(['buy'])] }]
    })
    const wrapper = await mountRules(channel)
    wrapper.getComponent({ name: 'Toggle' }).vm.$emit('update:modelValue', false)
    await saveRules(wrapper)
    expect(lastUpdateBody()).toEqual({ apply_pricing_to_account_stats: false })
    wrapper.unmount()
  })

  it('只编辑当前平台的单价，不格式化高精度旧价格，不丢失清单外平台', async () => {
    const a = { ...pricingFixture(['first']), input_price: 1.002433215625678e-8, fast_multiplier: 0 }
    const archived = { ...pricingFixture(['legacy']), platform: 'vendor-archived' }
    const channel = channelFixture({ model_pricing: [archived, a] })
    const wrapper = await mountRules(channel)
    const card = wrapper.getComponent(PricingEntryCardStub)
    card.vm.$emit('update', { ...card.props('entry'), fast_multiplier: 2 })
    await saveRules(wrapper)
    expect(lastUpdateBody()).toEqual({ model_pricing: [archived, { ...a, fast_multiplier: 2 }] })
    wrapper.unmount()
  })

  it('快配只写草稿，核对后提交选中的分时价并保留其他单价和绑定', async () => {
    const channel = channelFixture({
      group_ids: [142, 148],
      model_pricing: [pricingFixture(['glm-5.3', 'DeepSeek-V4-Flash']), pricingFixture(['kimi-k3'])]
    })
    listChannels.mockResolvedValue({ items: [channel], total: 1 })
    const wrapper = await mountRules(channel)
    await wrapper.get('[data-testid="platform-domestic-price"]').trigger('click')
    const apply = wrapper.get('[data-testid="apply-domestic"]')
    const confirm = wrapper.get('[data-testid="ack-price"]')
    expect(wrapper.findAll('.quote')).toHaveLength(1)
    expect(apply.attributes('disabled')).toBeDefined()
    await confirm.setValue(true)
    await wrapper.get('[data-testid="peak-factor"]').setValue('1.50')
    expect(apply.attributes('disabled')).toBeDefined()
    await confirm.setValue(true)
    await apply.trigger('click')
    expect(updateChannel).not.toHaveBeenCalled()
    await saveRules(wrapper)
    const body = lastUpdateBody()
    expect(body).not.toHaveProperty('group_ids')
    const prices = body.model_pricing as ChannelModelPricing[]
    expect(prices).toHaveLength(3)
    expect(prices[0]).toMatchObject({ models: ['glm-5.3'], input_price: 3e-6, time_pricing: null })
    expect(prices[1]).toMatchObject({
      models: ['DeepSeek-V4-Flash'], input_price: 1.5e-7, output_price: 6e-7, cache_read_price: 3e-9,
      cache_write_price: 3.75e-6, time_pricing: { weekdays_only: true,
        periods: [{ multiplier: 1.5, start_time: '09:00:00' }, { multiplier: 1.5, start_time: '14:00:00' }] }
    })
    expect(prices[2]).toMatchObject({ models: ['kimi-k3'], input_price: 3e-6, time_pricing: null })
    wrapper.unmount()
  })

  it('已有分组缺失时禁止用不完整数据覆盖绑定', async () => {
    listChannels.mockResolvedValue({ items: [channelFixture({ group_ids: [142, 888] })], total: 1 })
    const wrapper = mountView()
    await openEditDialog(wrapper)
    expect(wrapper.find('form#channel-form').exists()).toBe(false)
    expect(showError).toHaveBeenCalled()
    expect(updateChannel).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('分组优先定价需核对，取消快配不会修改原始规则', async () => {
    const channel = channelFixture()
    listChannels.mockResolvedValue({ items: [channel], total: 1 })
    getAllGroups.mockResolvedValue([{ id: 142, name: '国模订阅', platform: 'composite',
      model_pricing: [{ models: ['deepseek-*'] }] }])
    const wrapper = await mountRules(channel)
    await wrapper.get('[data-testid="platform-domestic-price"]').trigger('click')
    expect(wrapper.get('[data-testid="domestic-pricing"]').text()).toContain('分组定价优先')
    expect(wrapper.get('[data-testid="apply-domestic"]').attributes('disabled')).toBeDefined()
    await wrapper.findAll('button').find(b => b.text() === '取消')!.trigger('click')
    expect(wrapper.find('[data-testid="domestic-pricing"]').exists()).toBe(false)
    await reviewRules(wrapper)
    expect(updateChannel).not.toHaveBeenCalled()
    expect(channel.model_pricing.map(p => p.models[0])).toEqual(['glm-5.3', 'kimi-k3'])
    wrapper.unmount()
  })

  it('按原始微秒精度提交打开编辑框时的渠道版本', async () => {
    const version = '2026-08-20T15:30:10.123456Z'
    const channel = channelFixture({ version })
    listChannels.mockResolvedValue({ items: [channel], total: 1 })
    const wrapper = mountView()
    await openEditDialog(wrapper)
    channel.version = '2026-08-20T15:30:10.123457Z'
    await wrapper.get('form#channel-form input[type="text"]').setValue('新名称')
    await submitForm(wrapper)
    expect(lastUpdateBody()).toEqual({ version, name: '新名称' })
    wrapper.unmount()
  })

  it('渠道本来就没有定价：省略 model_pricing 字段，不下发空数组', async () => {
    const channel = channelFixture({ model_pricing: [] })
    listChannels.mockResolvedValue({ items: [channel], total: 1 })

    const wrapper = mountView()
    await openEditDialog(wrapper)
    await wrapper.get('form#channel-form input[type="text"]').setValue('尚未定价')
    await submitForm(wrapper)

    expect(wrapper.find('.confirm-stub').exists()).toBe(false)

    const body = lastUpdateBody()
    // 关键：字段被省略（undefined），后端据此「保持原样」，不会误删
    expect('model_pricing' in body).toBe(false)
    expect(body.model_pricing).toBeUndefined()
    expect('account_stats_pricing_rules' in body).toBe(false)
  })

  it('新建渠道不投递任何价格字段', async () => {
    const channel = channelFixture()
    listChannels.mockResolvedValue({ items: [channel], total: 1 })

    const wrapper = mountView()
    await flushPromises()
    const createButton = wrapper.findAll('button').find(button => button.text() === 'admin.channels.createChannel')
    expect(createButton).toBeDefined()
    await createButton!.trigger('click')
    await flushPromises()

    expect(wrapper.find('[data-testid="channel-price-center"]').exists()).toBe(false)
    await wrapper.find('form#channel-form input[type="text"]').setValue('新渠道')
    await flushPromises()

    await submitForm(wrapper)

    expect(showError).not.toHaveBeenCalled()
    expect(wrapper.find('.confirm-stub').exists()).toBe(false)
    expect(createChannel).toHaveBeenCalledTimes(1)
    const body = createChannel.mock.calls[0][0] as Record<string, unknown>
    expect(body).not.toHaveProperty('model_pricing')
    expect('clear_model_pricing' in body).toBe(false)
  })
})
