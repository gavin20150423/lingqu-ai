import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import DispatchPanel from '../DispatchPanel.vue'
import { pilotAction } from '../usePilotAction'

const api = vi.hoisted(() => ({ pilotGet: vi.fn(), pilotPost: vi.fn(), pilotPut: vi.fn() }))
vi.mock('../api', () => api)
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ user: { id: 7 } }) }))
vi.mock('@/components/common/Select.vue', () => ({
  default: {
    props: ['modelValue', 'options'],
    emits: ['update:modelValue'],
    template: `<select :value="modelValue" @change="$emit('update:modelValue',$event.target.value)">
      <option v-for="o in options" :value="o.value">{{o.label}}</option></select>`
  }
}))
const authorize = vi.fn((action: () => Promise<unknown>) => action())
const groups = ['1', '2', '3'].map(id => ({ id, name: '分组' + id, platform: 'openai' }))
const channels = groups.slice(0, 2).map(g => ({
  id: 'account' + g.id, name: '账号' + g.id, group: g, provider: 'openai',
  enabled: true, model: 'model-' + g.id
}))
function comparison(name: string) {
  return {
    candidates: [{ id: 'account1', name, cost: 0.5, inflight: 1, limit: 3, ttftMs: 200, enabled: true }],
    results: ['stable_first', 'balanced', 'cost_first'].map(strategy => ({
      id: 'account1', strategy, reason: 'highest_score', skipped: null
    })),
    current: 'stable_first', groupEnabled: true, dispatchEnabled: true
  }
}
beforeEach(() => {
  vi.clearAllMocks()
  sessionStorage.removeItem('lingqu:pilot:group:7')
  api.pilotGet.mockImplementation(async (path: string) => path === 'dashboard' ? { groups, channels } : {
    _revision:'rev', enabled:true, dispatch_strategy:'stable_first', include_non_stream_usage:false
  })
  api.pilotPost.mockResolvedValue(comparison('试算账号'))
})
afterEach(() => {
  vi.useRealTimers()
  vi.restoreAllMocks()
})
async function open(query = '', isolated = true) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/admin/dispatch', component: { template: '<div/>' } }]
  })
  await router.push('/admin/dispatch?tab=compare' + query)
  const wrapper = mount(DispatchPanel, {
    props: { isolated, embedded: true, tab:'policy', writable:true, probeAllowed:false },
    global: { plugins: [router], provide: { [pilotAction]: authorize } }
  })
  await flushPromises()
  return { wrapper, router }
}

describe('策略试算', () => {
  it('只有命中可比采购规则的策略展示当期单价，其他策略沿用原系数', async () => {
    const data = comparison('按时段折算')
    Object.assign(data.results[2], { purchases: { account1: { input: 1.25e-6, output: 3.5e-6, cacheRead: 0 } } })
    api.pilotPost.mockResolvedValueOnce(data)
    const { wrapper: w } = await open('&group=1&model=model-1', false)
    const cards = w.findAll('.dp-options .dp-metrics')
    expect(cards[0].text()).toContain('成本系数0.5')
    expect(cards[1].text()).toContain('成本系数0.5')
    expect(cards[2].text()).toContain('采购价 / 百万1.25 / 3.5')
    const details = w.get('details.details')
    details.element.setAttribute('open', '')
    await details.trigger('toggle')
    expect(details.text()).toContain('采购 1.25 / 3.5 · 读缓存 0')
    w.unmount()
  })

  it('按策略页的组和模型直接预览，标记当前配置，不保存新策略', async () => {
    const { wrapper: w } = await open('&group=2&strategy=cost_first&model=gpt-example', false)
    expect(api.pilotPost.mock.calls).toEqual([['compare', {
      group: '2', platform: 'openai', model: 'gpt-example', client: '', exclude: []
    }]])
    expect(w.findAll('.dp-options label')).toHaveLength(3)
    expect(w.text()).toContain('三种策略预计选中同一账号')
    expect(w.findAll('.dp-options label')[2].text()).toContain('成本优先')
    expect(w.findAll('.dp-options label')[2].text()).toContain('预览方案')
    expect(w.get('.dp-options .chosen').text()).toContain('已保存')
    expect(w.get('button[type=submit]').attributes()).toHaveProperty('disabled')
    expect(w.find('.trial').exists()).toBe(false)
    expect(w.find('table').exists()).toBe(false)
    expect(authorize).not.toHaveBeenCalled()
    w.unmount()
  })

  it('distinguishes different outcomes and skips absent measurements', async () => {
    const result = comparison('试算账号')
    result.results[2].id = ''
    api.pilotPost.mockResolvedValueOnce({
      ...result, candidates: [{ ...result.candidates[0], ttftMs: null }]
    })
    const { wrapper: w } = await open('&group=1')
    expect(w.text()).toContain('不同策略的选择')
    expect(w.text()).toContain('暂无样本')
    expect(w.findAll('.dp-options label')[2].text()).toContain('无可用账号')
    w.unmount()
  })

  it('keeps a previously selected empty group instead of silently previewing a different group', async () => {
    sessionStorage.setItem('lingqu:pilot:group:7', '3')
    const { wrapper: w } = await open()
    expect(w.text()).toContain('尚未关联账号')
    expect(api.pilotPost).not.toHaveBeenCalled()
    await w.get('.dg-grid [data-group-id="2"]').trigger('click')
    await flushPromises()
    expect(sessionStorage.getItem('lingqu:pilot:group:7')).toBe('2')
    expect(api.pilotPost).toHaveBeenCalledWith('compare', expect.objectContaining({ group: '2' }))
    w.unmount()
  })

  it('快速输入只使用最终模型，较早响应无法覆盖当前结果', async () => {
    let done!: (v: ReturnType<typeof comparison>) => void
    api.pilotPost.mockImplementationOnce(() => new Promise(resolve => { done = resolve }))
    api.pilotGet.mockResolvedValueOnce({ groups, channels: [{ ...channels[0], model:'' }] })
    const { wrapper: w } = await open('&group=1&model=first')
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    await w.get('#dp-policy-model').setValue('gpt')
    await w.get('#dp-policy-model').setValue('gpt-5')
    expect(api.pilotPost).toHaveBeenCalledTimes(1)
    await vi.advanceTimersByTimeAsync(320)
    expect(api.pilotPost).toHaveBeenCalledTimes(2)
    expect(api.pilotPost).toHaveBeenLastCalledWith('compare', expect.objectContaining({ model: 'gpt-5' }))
    done(comparison('已过期账号'))
    await flushPromises()
    expect(w.text()).toContain('试算账号')
    expect(w.text()).not.toContain('已过期账号')
    await w.get('#dp-policy-model').setValue('')
    expect(w.find('.dp-choice-result').exists()).toBe(false)
    w.unmount()
  })

  it('切换平台和模型后刷新三张卡片，保存仅修改当前分组策略', async () => {
    api.pilotGet.mockResolvedValueOnce({ groups, channels: [
      channels[0], { ...channels[0], provider: 'other', model: 'm1', availableModels: ['m1', 'm2'] }
    ] })
    const { wrapper: w } = await open('&group=1')
    await w.get('select[aria-label="试算平台"]').setValue('other')
    await flushPromises()
    expect(api.pilotPost).toHaveBeenLastCalledWith('compare', expect.objectContaining({ platform: 'other', model:'m1' }))
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    await w.get('#dp-policy-model').setValue('m2')
    await vi.advanceTimersByTimeAsync(240)
    expect(api.pilotPost).toHaveBeenLastCalledWith('compare', expect.objectContaining({ platform: 'other', model:'m2' }))
    await w.get('input[value="cost_first"]').setValue()
    expect(w.get('.chosen .dp-choice-result').text()).toContain('试算账号')
    expect(api.pilotPut).not.toHaveBeenCalled()
    await w.get('form').trigger('submit')
    expect(api.pilotPut.mock.calls).toEqual([['groups/1/config', {
      _revision: 'rev', dispatch_strategy: 'cost_first', include_non_stream_usage:false
    }]])
    w.unmount()
  })

  it('试算失败仍可编辑并保存，旧结果不会显示在新的条件下', async () => {
    api.pilotPost.mockRejectedValueOnce({ status: 503 })
    const { wrapper: w } = await open('&group=1')
    expect(w.text()).toContain('只读候选快照')
    expect(w.find('.dp-choice-result').exists()).toBe(false)
    await w.get('input[value="balanced"]').setValue()
    expect(w.get('button[type=submit]').attributes()).not.toHaveProperty('disabled')
    await w.get('.compare [role=alert] button').trigger('click')
    await flushPromises()
    expect(w.findAll('.dp-choice-result')).toHaveLength(3)
    expect(api.pilotPut).not.toHaveBeenCalled()
    w.unmount()
  })

  it('示例只展示模拟结果，返回试算保留草稿', async () => {
    const { wrapper: w } = await open('&group=1')
    await w.get('input[value="balanced"]').setValue()
    await w.findAll('button').find(b => b.text() === '查看延迟与成本示例')!.trigger('click')
    await flushPromises()
    expect(api.pilotPost).toHaveBeenLastCalledWith('compare',expect.objectContaining({ example: true }))
    expect(w.find('button[type=submit]').exists()).toBe(false)
    expect(w.find('.trial').exists()).toBe(false)
    await w.get('form').trigger('submit')
    expect(api.pilotPut).not.toHaveBeenCalled()
    await w.findAll('button').find(b => b.text() === '返回分组试算')!.trigger('click')
    await flushPromises()
    expect(w.get('.chosen').text()).toContain('综合均衡')
    expect(api.pilotPost).toHaveBeenLastCalledWith('compare',expect.objectContaining({group: '1'}))
    w.unmount()
  })

  it('模拟排除自动重算，切换分组时清除之前的账号，空组不试算', async () => {
    const { wrapper: w, router } = await open('&group=1&strategy=cost_first')
    await w.get('[aria-controls=compare-filters]').trigger('click')
    await w.get('.accounts [type=checkbox]').setValue(true)
    await flushPromises()
    expect(api.pilotPost).toHaveBeenLastCalledWith('compare', expect.objectContaining({ exclude: ['account1'] }))
    await w.get('.dg-grid [data-group-id="2"]').trigger('click')
    await flushPromises()
    expect(api.pilotPost).toHaveBeenLastCalledWith('compare', expect.objectContaining({ group: '2', model: 'model-2', exclude: [] }))
    expect(w.text()).not.toContain('预览方案')
    await router.push('/admin/dispatch?tab=compare&group=3')
    await flushPromises()
    expect(w.text()).toContain('尚未关联账号')
    expect(api.pilotPost).toHaveBeenCalledTimes(3)
    expect(w.find('.trial').exists()).toBe(false)
    w.unmount()
  })

  it('只有主动运行才调用试运行，模拟失败需确认，回报后重新读取结果', async () => {
    const { wrapper: w } = await open('&group=1')
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(false)
    expect(w.get('.trial').attributes('open')).toBeUndefined()
    await w.get('.trial select').setValue('failure')
    await w.get('.trial button').trigger('click')
    expect(confirm).toHaveBeenCalledTimes(1)
    expect(authorize).not.toHaveBeenCalled()
    expect(api.pilotPost).toHaveBeenCalledTimes(1)
    confirm.mockReturnValue(true)
    api.pilotPost.mockResolvedValueOnce({ id: 'account1', request_id: 'local-demo-1', outcome: 'failure' })
    await w.get('.trial button').trigger('click')
    await flushPromises()
    expect(api.pilotPost.mock.calls.map(([p]) => p)).toEqual(['compare', 'trial', 'compare'])
    expect(authorize).toHaveBeenCalledTimes(1)
    expect(w.text()).toContain('已回报失败')
    w.unmount()
  })
})
