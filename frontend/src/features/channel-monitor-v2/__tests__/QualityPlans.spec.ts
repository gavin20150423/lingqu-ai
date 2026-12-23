import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { QualityPlan } from '@/api/monitorQuality'
import Select from '@/components/common/Select.vue'
import QualityPlans from '../QualityPlans.vue'
import PublicQuality from '../PublicQuality.vue'
import QualityPlanForm from '../QualityPlanForm.vue'
import { monitorSamples } from '../localSamples'

const mocks = vi.hoisted(() => ({
  available: vi.fn(),
  getKey: vi.fn(), getModels: vi.fn(),
  get: vi.fn(), post: vi.fn(), put: vi.fn(), delete: vi.fn(), keys: vi.fn(), showError: vi.fn(),
}))
vi.mock('@/api/client', () => ({ apiClient: mocks }))
vi.mock('@/api/groups', () => ({ getAvailable:mocks.available }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t:(key:string) => key }) }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ user: { id: 7 } }) }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({
  cachedPublicSettings: { available_channels_enabled:false }, showSuccess:vi.fn(), showError:mocks.showError,
}) }))
vi.mock('@/api/keys', () => ({ keysAPI: { listAll:mocks.keys, getById:mocks.getKey } }))
vi.mock('@/api/studioChat', () => ({ getChatModels:mocks.getModels }))
vi.mock('@/api/channelMonitorV2', () => ({
  getConfig: async () => ({ enabled:true, group_ids:[9,11], platforms:[{ enabled:true, platform:'openai', models:['chat-v1'] }] }),
}))

const base = '/admin/channel-monitor-v2/quality'
const plan: QualityPlan = {
  id:2, group_id:9, group_name:'目标组', api_key_id:42, model:'chat-v1', status:'decline', enabled:false,
  interval_minutes:60, can_edit:true, participating:true, running:false, next_run_at:null, published:false,
  baseline:90, history:[{ checked_at:'2026-09-20T12:00:00Z', score:57, status:'decline' }],
}
const key = {
  id:42, user_id:7, name:'自有密钥', status:'active', group_id:9,
  group: { id:9, platform:'openai', name:'目标组', status:'active' }, key:'no-secret-in-templates',
}
const stubs = {
  BaseDialog: { template:'<div><slot/><slot name="footer"/></div>' },
  ConfirmDialog: {
    props:['title','message','confirmText'],
    template:`<div role="dialog">{{ title }} {{ message }}<slot/>
      <button id="cancel" @click="$emit('cancel')">取消</button>
      <button id="confirm" @click="$emit('confirm')">{{ confirmText }}</button>
    </div>`,
  },
  RouterLink: true,
  Icon: true,
}
const settings = { group_id:9, api_key_id:42, model:'chat-v1', interval_minutes:360, enabled:false, published:false }
beforeEach(() => {
  vi.clearAllMocks()
  mocks.available.mockResolvedValue([])
  mocks.get.mockResolvedValue({ data:{ items:[plan] } })
  mocks.keys.mockResolvedValue([key,
    { ...key, user_id:1, id:3, name:'其他用户' },
    { ...key, id:4, name:'已过期', expires_at:'2000-01-01T00:00:00Z' },
    { ...key, id:5, name:'已停用', status:'inactive' },
    { ...key, id:6, name:'额度不足', quota:10, quota_used:10 },
    { ...key, id:7, name:'范围外', group_id:30, group:{ ...key.group, id:30 } },
  ])
})

async function form(plans: QualityPlan[] = []) {
  const wrapper = mount(QualityPlanForm, { props:{ plan:null, plans }, global:{ stubs } })
  await flushPromises()
  await wrapper.get('#quality-model').setValue('chat-v1')
  return wrapper
}
describe('鹈鹕巡检', () => {
  it('评审独立选择本人其他分组，切换密钥丢弃旧响应并重新确认费用', async () => {
    const w = await form()
    await w.get('#quality-participate').setValue(true)
    await w.get('button[aria-label="定时检测"]').trigger('click')
    await w.get('.consent input').setValue(true)
    await w.get('button[aria-label="视觉评审"]').trigger('click')
    expect((w.get('.consent input').element as HTMLInputElement).checked).toBe(false)
    expect(w.get('.consent').text()).toContain('最多追加 2 次复评')
    const judge = w.findAllComponents(Select)[2]
    expect(judge.props('options').map(o => o.value)).toEqual([42, 7])
    judge.vm.$emit('update:modelValue', 42)
    await flushPromises()
    mocks.getKey.mockResolvedValueOnce(key)
    let finish!: (value:string[]) => void
    mocks.getModels.mockImplementationOnce(() => new Promise<string[]>(resolve => { finish = resolve }))
    await w.get('button[aria-label="评审模型 · 获取模型"]').trigger('click')
    await flushPromises()
    await w.get('#quality-judge-model').setValue('old')
    judge.vm.$emit('update:modelValue', 7)
    await flushPromises()
    finish(['outdated'])
    await flushPromises()
    expect(mocks.getModels.mock.calls[0][1].aborted).toBe(true)
    expect(w.get('#quality-judge-models').text()).not.toContain('outdated')
    expect((w.get('#quality-judge-model').element as HTMLInputElement).value).toBe('')
    await w.get('.consent input').setValue(true)
    await w.get('form').trigger('submit')
    expect(mocks.post).not.toHaveBeenCalled()
    mocks.getKey.mockResolvedValueOnce({ ...key, id:7, group_id:30, group:{ ...key.group, id:30 } })
    mocks.getModels.mockResolvedValueOnce([key.key, 'vision-chat', 'vision-chat'])
    await w.get('button[aria-label="评审模型 · 获取模型"]').trigger('click')
    await flushPromises()
    expect(w.get('#quality-judge-models').text()).toBe('vision-chat')
    expect(w.html()).not.toContain(key.key)
    await w.get('#quality-judge-models [role=option]').trigger('click')
    expect((w.get('.consent input').element as HTMLInputElement).checked).toBe(false)
    await w.get('.consent input').setValue(true)
    await w.get('form').trigger('submit')
    expect(mocks.post).toHaveBeenCalledWith(base, {
      ...settings, enabled:true, participate:true, confirm_cost:true, judge_key_id:7, judge_model:'vision-chat',
    })
    w.unmount()
  })
  it('关闭评审保留检测计划，显式清空原评审配置', async () => {
    const original = { ...plan, judge_key_id:42, judge_model:'judge-model' }
    const w = mount(QualityPlanForm, { props:{ plan:original, plans:[original] }, global:{ stubs } })
    await flushPromises()
    expect((w.get('#quality-judge-model').element as HTMLInputElement).value).toBe('judge-model')
    await w.get('button[aria-label="视觉评审"]').trigger('click')
    expect(w.text()).toContain('保留最近 12 次巡检记录')
    await w.get('form').trigger('submit')
    expect(mocks.put).toHaveBeenCalledWith(base + '/2', {
      ...settings, interval_minutes:60, confirm_cost:false, judge_key_id:0, judge_model:'',
    })
    w.unmount()
  })
  it('暂停计划沿用失效评审密钥 ID，无需读取密钥', async () => {
    mocks.get.mockResolvedValueOnce({ data:{ items:[{ ...plan, enabled:true, judge_key_id:4, judge_model:'old-judge' }] } })
    const w = mount(QualityPlans, { global:{ stubs } })
    await flushPromises()
    await w.findAll('article button').find(b => b.text() === '暂停')!.trigger('click')
    await flushPromises()
    expect(mocks.keys).not.toHaveBeenCalled()
    expect(mocks.put).toHaveBeenCalledWith(base + '/2', {
      ...settings, interval_minutes:60, confirm_cost:false, judge_key_id:4, judge_model:'old-judge',
    })
    w.unmount()
  })
  it('没有计划也能勾选 V2 分组，新建时预选目标组，缺少密钥不得回退到其他分组', async () => {
    mocks.get.mockResolvedValueOnce({ data:{ items:[] } })
    mocks.available.mockResolvedValueOnce([key.group, { ...key.group, id:11, name:'未配密钥' }, { ...key.group, id:30 }])
    const w = mount(QualityPlans, { global:{ stubs } })
    await flushPromises()
    const choices = w.findAll('.group-options input')
    expect(choices).toHaveLength(2)
    await choices[1].setValue(true)
    await flushPromises()
    expect(w.get('form').text()).toContain('未配密钥')
    expect(w.find('#quality-model').exists()).toBe(false)
    w.getComponent(QualityPlanForm).vm.$emit('close')
    await flushPromises()
    await choices[0].setValue(true)
    await flushPromises()
    expect((w.get('#quality-participate').element as HTMLInputElement).checked).toBe(true)
    expect(mocks.put).not.toHaveBeenCalled()
    expect(mocks.post).not.toHaveBeenCalled()
    w.unmount()
  })
  it('默认不启用或发布，忽略范围外、他人和无效密钥，保存时只传 ID', async () => {
    const w = await form()
    expect(w.text()).toContain('自有密钥')
    expect(w.html()).not.toContain(key.key)
    const inputs = w.findAllComponents(Select)
    expect(inputs).toHaveLength(2)
    expect(inputs[1].props('options')).toEqual([{ label:'自有密钥', value:42 }])
    expect(mocks.post).not.toHaveBeenCalled()
    await w.get('form').trigger('submit')
    expect(mocks.post).toHaveBeenCalledWith(base, { ...settings, participate:false, confirm_cost:false })
    w.unmount()
  })
  it('新分组默认不参与，允许保存已启用的定时设置，忽略同组他人的参与状态', async () => {
    const w = await form([{ ...plan, model:'other', can_edit:false }])
    expect((w.get('#quality-participate').element as HTMLInputElement).checked).toBe(false)
    await w.get('button[aria-label="定时检测"]').trigger('click')
    expect(w.find('.consent').exists()).toBe(false)
    expect(w.text()).toContain('不会发起定时或手动检测')
    expect(w.text()).not.toContain('保存并启用')
    await w.get('form').trigger('submit')
    expect(mocks.post).toHaveBeenCalledWith(base, { ...settings, enabled:true, participate:false, confirm_cost:false })
    w.unmount()
  })
  it.each([true, false])('同组新增计划沿用参与状态 %s，不重复提交分组开关', async (participating) => {
    const w = await form([{ ...plan, model:'other', participating }])
    expect(w.find('#quality-participate').exists()).toBe(false)
    await w.get('button[aria-label="定时检测"]').trigger('click')
    expect(w.find('.consent').exists()).toBe(participating)
    if (participating) {
      await w.get('form').trigger('submit')
      expect(mocks.post).not.toHaveBeenCalled()
      await w.get('.consent input').setValue(true)
    }
    await w.get('form').trigger('submit')
    expect(mocks.post).toHaveBeenCalledWith(base, { ...settings, enabled:true, confirm_cost:participating })
    w.unmount()
  })
  it('编辑跨组计划时新分组需重新勾选，不能沿用原组的费用确认', async () => {
    const original = { ...plan, enabled:true }
    mocks.keys.mockResolvedValueOnce([key, { ...key, id:43, group_id:11, group:{ ...key.group, id:11, name:'新组' } }])
    const w = mount(QualityPlanForm, { props:{ plan:original, plans:[original] }, global:{ stubs } })
    await flushPromises()
    await w.get('.consent input').setValue(true)
    w.getComponent(Select).vm.$emit('update:modelValue', 11)
    await flushPromises()
    expect((w.get('#quality-participate').element as HTMLInputElement).checked).toBe(false)
    await w.get('#quality-model').setValue('chat-v1')
    await w.get('#quality-participate').setValue(true)
    expect((w.get('.consent input').element as HTMLInputElement).checked).toBe(false)
    await w.get('form').trigger('submit')
    expect(mocks.put).not.toHaveBeenCalled()
    await w.get('.consent input').setValue(true)
    await w.get('form').trigger('submit')
    expect(mocks.put).toHaveBeenCalledWith(base + '/2', {
      ...settings, group_id:11, api_key_id:43, enabled:true, interval_minutes:60, participate:true, confirm_cost:true,
    })
    w.unmount()
  })
  it('修改频率需重新同意扣费，不允许公开白名单以外的模型', async () => {
    const w = await form()
    await w.get('#quality-participate').setValue(true)
    await w.get('button[aria-label="定时检测"]').trigger('click')
    await w.get('form').trigger('submit')
    expect(mocks.post).not.toHaveBeenCalled()
    await w.get('.consent input').setValue(true)
    await w.get('#quality-minutes').setValue(60)
    await w.get('form').trigger('submit')
    expect(mocks.post).not.toHaveBeenCalled()
    await w.get('button[aria-label="在用户端展示"]').trigger('click')
    await w.get('#quality-model').setValue('internal')
    expect(w.get('button[aria-label="在用户端展示"]').attributes('disabled')).toBeDefined()
    await w.get('.consent input').setValue(true)
    await w.get('form').trigger('submit')
    expect(mocks.post).toHaveBeenCalledWith(base, {
      ...settings, model:'internal', enabled:true, participate:true, interval_minutes:60, confirm_cost:true,
    })
    w.unmount()
  })
  it('避免重复计划和小于 30 分钟的间隔', async () => {
    const w = await form([plan])
    await w.get('form').trigger('submit')
    expect(w.text()).toContain('已有此模型')
    await w.get('#quality-model').setValue('another')
    await w.get('#quality-minutes').setValue(10)
    await w.get('form').trigger('submit')
    expect(mocks.post).not.toHaveBeenCalled()
    w.unmount()
  })
  it('仅展示本人有计划的分组，按组确认待恢复的模型和频率，取消时不提交', async () => {
    const inactive = { ...plan, participating:false, enabled:true, published:true }
    mocks.get.mockResolvedValueOnce({ data:{ items:[
      inactive, { ...inactive, id:3, model:'chat-v2', interval_minutes:30 },
      { ...inactive, id:4, model:'disabled', enabled:false },
      { ...plan, id:5, model:'other', can_edit:false, enabled:true },
      { ...plan, id:6, model:'private', group_id:11, can_edit:false },
    ] } })
    const w = mount(QualityPlans, { global:{ stubs } })
    await flushPromises()
    expect(w.findAll('.group-options input')).toHaveLength(1)
    const checkbox = w.get('.group-options input')
    const own = w.get('article')
    expect(own.text()).toContain('分组未参加巡检')
    expect(own.text()).toContain('已允许展示')
    expect(own.get('.run').attributes('disabled')).toBeDefined()
    expect(own.get('.delete').attributes('disabled')).toBeUndefined()
    expect(own.text()).toContain('编辑')
    await w.get('input[type="search"]').setValue('chat-v1')
    await checkbox.setValue(true)
    const dialog = w.get('[role="dialog"]')
    expect(dialog.text()).toContain('扣费')
    expect(dialog.text()).toContain('chat-v1')
    expect(dialog.text()).toContain('chat-v2')
    expect(dialog.text()).toContain('30 分钟')
    expect(dialog.text()).not.toContain('disabled')
    expect(dialog.text()).not.toContain('other')
    await w.get('#cancel').trigger('click')
    expect((checkbox.element as HTMLInputElement).checked).toBe(false)
    expect(mocks.put).not.toHaveBeenCalled()
    await checkbox.setValue(true)
    await w.get('#confirm').trigger('click')
    await flushPromises()
    expect(mocks.put).toHaveBeenCalledWith(base + '/groups/9', { participating:true, confirm_cost:true })
    expect((w.get('.group-options input').element as HTMLInputElement).checked).toBe(true)
    expect(w.get('article .run').attributes('disabled')).toBeUndefined()
    w.unmount()
  })
  it('取消勾选时只修改分组开关，保留启用偏好且禁用手动检测', async () => {
    const enabled = { ...plan, enabled:true, running:true }
    mocks.get.mockResolvedValueOnce({ data:{ items:[enabled] } })
    const w = mount(QualityPlans, { global:{ stubs } })
    await flushPromises()
    mocks.get.mockResolvedValueOnce({ data:{ items:[{ ...enabled, participating:false, running:false }] } })
    await w.get('.group-options input').setValue(false)
    await flushPromises()
    expect(mocks.put).toHaveBeenCalledTimes(1)
    expect(mocks.put).toHaveBeenCalledWith(base + '/groups/9', { participating:false, confirm_cost:false })
    expect(w.text()).toContain('已保留每 1 小时')
    expect(w.get('article .run').attributes('disabled')).toBeDefined()
    w.unmount()
  })
  it('未启用定时的组可直接勾选，失败后以服务端状态为准', async () => {
    mocks.get.mockResolvedValue({ data:{ items:[{ ...plan, participating:false }] } })
    mocks.put.mockRejectedValueOnce(new Error('保存失败'))
    const w = mount(QualityPlans, { global:{ stubs } })
    await flushPromises()
    await w.get('.group-options input').setValue(true)
    await flushPromises()
    expect(w.find('#confirm').exists()).toBe(false)
    expect(mocks.put).toHaveBeenCalledWith(base + '/groups/9', { participating:true, confirm_cost:false })
    expect(mocks.showError).toHaveBeenCalled()
    expect((w.get('.group-options input').element as HTMLInputElement).checked).toBe(false)
    w.unmount()
  })
  it('立即检测需要明确确认，随后刷新；不能编辑他人计划', async () => {
    const w = mount(QualityPlans, { global:{ stubs } })
    await flushPromises()
    await w.get('article .run').trigger('click')
    expect(mocks.post).not.toHaveBeenCalled()
    mocks.get.mockResolvedValueOnce({ data:{ items:[{ ...plan, can_edit:false }] } })
    await w.get('#confirm').trigger('click')
    await flushPromises()
    expect(mocks.post).toHaveBeenCalledWith(base + '/2/run', { confirm_cost:true })
    expect(w.text()).toContain('仅创建人可编辑')
    expect(w.text()).not.toContain('立即检测')
    w.unmount()
  })
  it('用户只取公开结果，不加载管理员配置，筛选不匹配时不占位', async () => {
    const filter = { range:'90m' as const, platforms:[], models:[], groupIds:[] }
    const w = mount(PublicQuality, { props:{ filter, groups:[], revision:0, examples:false }, global:{ stubs } })
    await flushPromises()
    expect(mocks.get).toHaveBeenCalledWith('/channel-monitor-v2/quality', expect.anything())
    expect(mocks.keys).not.toHaveBeenCalled()
    expect(w.text()).toContain('连续下降')
    expect(w.text()).toContain('基线 90')
    expect(w.text()).not.toContain('计费密钥')
    await w.setProps({ filter:{ ...filter, groupIds:[11] } })
    expect(w.find('section').exists()).toBe(false)
    w.unmount()
  })
  it('本地示例明确标注，切到真实数据后无记录则隐藏', async () => {
    const filter = { range:'90m' as const, platforms:[], models:[], groupIds:[] }
    const { quality, dimensions } = monitorSamples(filter, 'platform')
    const w = mount(PublicQuality, { props:{ filter, groups:dimensions.groups, revision:0, examples:true, samples:quality }, global:{ stubs } })
    expect(w.text()).toContain('示例数据')
    expect(mocks.get).not.toHaveBeenCalled()
    mocks.get.mockResolvedValueOnce({ data:{ items:[] } })
    await w.setProps({ examples:false })
    await flushPromises()
    expect(w.find('section').exists()).toBe(false)
    w.unmount()
  })
})
