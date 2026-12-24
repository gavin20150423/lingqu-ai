import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import DispatchPanel from '../DispatchPanel.vue'
import { grade, mergeReports, type Channel } from '../DispatchData'

const { get, put, post } = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn(), post: vi.fn() }))
vi.mock('../api', () => ({ pilotGet: get, pilotPut: put, pilotPost: post }))
vi.mock('../usePilotAction', () => ({ usePilotAction: () => (action: () => Promise<unknown>) => action() }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ user: { id: 3 } }) }))
vi.mock('@/components/common/BaseDialog.vue', () => ({ default: { template: '<div><slot /></div>' } }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (s: string) => s }) }))

const group = { id: '4', name: '测试分组', platform: 'openai' }
const member: Channel = {
  id: '9', group, name: '测试账号', provider: 'openai', providerLabel: 'OpenAI', model: 'test',
  probeModel: 'test', enabled: true, request24h: 0, dispatchHealthGrade: 'healthy', manualPriority: 8
}
const decision = {
  requestId: 'demo', groupId: '4', platform: 'openai', model: 'test', selectedAccountId: '9',
  decision: 'selected', reason: 'sticky', createdAt: '2026-12-19T08:00:00Z'
}
const detail = {
  ...decision, scores: [{ AccountID: '9', Total: 19.15 }], skippedByReason: { concurrency_full: 2 },
  excludedAccounts: [{ AccountID: '16', reason: 'awaiting_probe_recovery' }]
}
const config = {
  _revision: 'v1', enabled: true, dispatch_strategy: 'stable_first', include_non_stream_usage: false,
  dispatch_adaptive_timeout: false, dispatch_tuning: { sticky_max_relative_premium: 0.05, future: 99 }
}
beforeEach(() => {
  vi.resetAllMocks()
  vi.spyOn(window, 'confirm').mockReturnValue(true)
  post.mockResolvedValue({
    candidates: [{ id: member.id, name: member.name, cost:0.6, inflight: 1, limit: 6, ttftMs: 180 }],
    results: ['stable_first','balanced','cost_first'].map(strategy => ({ strategy, id: member.id, reason:'highest_score' })),
    groupEnabled: true, dispatchEnabled: true
  })
  get.mockImplementation(async (path: string) => {
    switch (path) {
      case 'dashboard': return { groups: [group], channels: [member], recentDecisions: [detail] }
      case 'groups/4/config': return config
      case 'dispatch-records': return { records: [decision] }
      case 'channels/9/config': return {
        _revision: 'v9', enabled: true, client_type: 'normal', probe_model: 'test',
        max_concurrency: 2, manual_priority: 8, cost_cny_per_official_usd: 1.5
      }
      default: return {}
    }
  })
})
afterEach(() => vi.restoreAllMocks())

async function open(tab: string, writable = true) {
  const wrapper = mount(DispatchPanel, { props: { tab, writable, isolated: true, probeAllowed: false } })
  await flushPromises()
  return wrapper
}

describe('智能调度', () => {
  it('sorts all matches by scheduling state before pagination and preserves server order for ties', async () => {
    const channels = [
      { ...member, id: 'paused', name: '已暂停', schedulable: false },
      { ...member, id: 'unsampled', healthDataAvailable: false },
      { ...member, id: 'recover', dispatchHealthGrade: 'unhealthy' },
      { ...member, id: 'slow', dispatchHealthGrade: 'degraded' },
      ...Array.from({length: 27}, (_, i) => ({ ...member, id: String(i), name: '正常 ' + i }))
    ]
    get.mockResolvedValueOnce({ groups: [group], channels })
    const wrapper = await open('overview')
    const rows = () => wrapper.findAll('.dp-list tbody tr')
    expect(rows().map(r => r.attributes('data-grade'))).toEqual([
      ...Array(27).fill('healthy'), 'degraded', 'unhealthy', 'unknown'
    ])
    expect(rows()[0].text()).toContain('正常 0')
    expect(rows()[26].text()).toContain('正常 26')
    await wrapper.get('.dp-footer button:last-child').trigger('click')
    expect(rows().map(r => r.attributes('data-grade'))).toEqual(['paused'])
    await wrapper.get('.dp-stats [data-grade="healthy"][type="button"]').trigger('click')
    expect(rows()).toHaveLength(27)
    expect(channels[0].id).toBe('paused')
    expect(get.mock.calls.filter(([path]) => path === 'dashboard')).toHaveLength(1)
    expect(post).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('searches by group platform and clears incompatible filters on group change', async () => {
    const next = { ...group, id: '19', name: '新分组', platform: 'gemini' }
    get.mockResolvedValueOnce({ groups: [group, next], channels: [
      member, { ...member, group: next, name: '另外一个账号', id: '42', schedulable: false, provider: 'gemini' }
    ] })
    const wrapper = await open('overview')
    await wrapper.get('.dp-stats button[data-grade="healthy"]').trigger('click')
    await wrapper.get('.dp-groups input[type=search]').setValue('gemini')
    const options = wrapper.findAll('.dg-grid button:not(.dg-all)')
    expect(options).toHaveLength(1)
    expect(options[0].text()).toContain('新分组')
    await options[0].trigger('click')
    await flushPromises()
    expect(wrapper.get('.dp-account').text()).toContain('另外一个账号')
    expect(wrapper.get('.dp-stats .dp-total').attributes('aria-pressed')).toBe('true')
    wrapper.unmount()
  })

  it('keeps the prior non-stream setting and submits only changed group fields with revision', async () => {
    const wrapper = await open('policy')
    expect(put).not.toHaveBeenCalled()
    await wrapper.get('input[value="balanced"]').setValue()
    await wrapper.get('form').trigger('submit')
    expect(put).toHaveBeenCalledWith('groups/4/config', {
      _revision: 'v1', dispatch_strategy: 'balanced', include_non_stream_usage: false
    })
    expect(window.confirm).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('shows the three choices first and previews all of them without saving the draft or allocating a lease', async () => {
    post.mockResolvedValueOnce({
      candidates: [{ id: '9', name: '测试账号', cost:0.6, inflight: 1, limit: 6, ttftMs: 180 }],
      groupEnabled: true, dispatchEnabled: true, results: [
        { strategy: 'stable_first', id: '9' }, { strategy: 'balanced', id: '9' }, { strategy: 'cost_first', id: '' }
      ]
    })
    const wrapper = await open('policy')
    expect(wrapper.findAll('input[name="strategy"]')).toHaveLength(3)
    expect(wrapper.findAll('details[open]')).toHaveLength(0)
    await wrapper.get('input[value="balanced"]').setValue()
    await flushPromises()
    expect(post).toHaveBeenCalledTimes(1)
    expect(post).toHaveBeenCalledWith('compare', { group: '4', model:'test', platform:'openai', exclude: [], client:'' })
    expect(wrapper.get('.chosen .dp-choice-result').text()).toContain('测试账号')
    expect(wrapper.findAll('.dp-choice-result')[2].text()).toContain('无可用账号')
    expect(wrapper.get('.chosen .dp-choice-result').text()).toContain('180 ms')
    expect(wrapper.get('.chosen .dp-choice-result').text()).toContain('0.6')
    expect(wrapper.get('.chosen .dp-choice-result').text()).toContain('1 / 6')
    expect(wrapper.find('a[href*="compare"]').exists()).toBe(false)
    expect(put).not.toHaveBeenCalled()
    expect(wrapper.get('button[type="submit"]').attributes()).not.toHaveProperty('disabled')
    wrapper.unmount()
  })

  it('opens a group from the comparison page and keeps its saved priority visible even with details closed', async () => {
    const alternate = { ...group, id: '11', name: '另一个组' }
    get.mockResolvedValueOnce({ groups: [group, alternate], channels: [member, { ...member, group: alternate }] })
      .mockResolvedValueOnce({ ...config, forced_account_id: '9' })
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/admin/dispatch', component: DispatchPanel }] })
    await router.push('/admin/dispatch?tab=policy&group=11')
    const wrapper = mount(DispatchPanel, {
      props: { tab: 'policy', writable: true, isolated: true, probeAllowed: false },
      global: { plugins: [router] }
    })
    await flushPromises()
    expect(get).toHaveBeenCalledWith('groups/11/config')
    expect(wrapper.text()).toContain('已指定「测试账号」')
    expect(post).toHaveBeenLastCalledWith('compare', expect.objectContaining({ group: '11' }))
    await router.push('/admin/dispatch?tab=policy&group=4')
    await flushPromises()
    expect(get).toHaveBeenCalledWith('groups/4/config')
    expect(post).toHaveBeenLastCalledWith('compare', expect.objectContaining({ group: '4' }))
    await wrapper.get('input[role="switch"]').setValue(false)
    vi.mocked(window.confirm).mockReturnValue(false)
    await wrapper.get('form').trigger('submit')
    expect(window.confirm).toHaveBeenCalled()
    expect(put).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('refuses to discard a conflicting draft when leaving without confirmation', async () => {
    const wrapper = await open('policy')
    put.mockRejectedValueOnce(new Error('conflict'))
    await wrapper.get('input[value="cost_first"]').setValue()
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toContain('保留当前草稿')
    vi.mocked(window.confirm).mockReturnValue(false)
    expect(wrapper.vm.canLeave()).toBe(false)
    wrapper.unmount()
  })

  it('retains the pending policy after cancelled verification or unsupported legacy values', async () => {
    const wrapper = await open('policy')
    await wrapper.get('input[value="cost_first"]').setValue()
    put.mockRejectedValueOnce({ code: 'STEP_UP_CANCELLED' }).mockRejectedValueOnce({ status: 422 })
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
    expect(wrapper.get('button[type="submit"]').attributes()).not.toHaveProperty('disabled')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toContain('旧配置含不兼容参数')
    expect(wrapper.get<HTMLInputElement>('input[value="cost_first"]').element.checked).toBe(true)
    wrapper.unmount()
  })

  it('locks the strategy during refresh and preserves the previous draft on failure', async () => {
    const wrapper = await open('policy')
    await wrapper.get('input[value="balanced"]').setValue()
    let fail!: () => void
    get.mockReturnValueOnce(new Promise((_, reject) => { fail = () => reject(new Error('offline')) }))
    await wrapper.findAll('button').find(button => button.text() === '刷新')!.trigger('click')
    expect(wrapper.get('fieldset').attributes()).toHaveProperty('disabled')
    expect(wrapper.get('button[type="submit"]').attributes()).toHaveProperty('disabled')
    await wrapper.get('form').trigger('submit')
    expect(put).not.toHaveBeenCalled()
    fail()
    await flushPromises()
    expect(wrapper.get('fieldset').attributes()).not.toHaveProperty('disabled')
    expect(wrapper.get<HTMLInputElement>('input[value="balanced"]').element.checked).toBe(true)
    expect(wrapper.get('button[type="submit"]').attributes()).not.toHaveProperty('disabled')
    wrapper.unmount()
  })

  it('blocks implicit truncation of legacy rules, even when changing only the strategy', async () => {
    const rules = Array.from({ length: 21 }, (_, i) => ({ pattern: 'model-' + i }))
    get.mockResolvedValueOnce({ groups: [group], channels: [member] })
      .mockResolvedValueOnce({ ...config, dispatch_model_policies: rules })
    const wrapper = await open('policy')
    expect(wrapper.findAll('.dp-model')).toHaveLength(21)
    await wrapper.get('input[value="balanced"]').setValue()
    expect(wrapper.get('[role="alert"]').text()).toContain('最多保存 20 条')
    await wrapper.get('form').trigger('submit')
    expect(put).not.toHaveBeenCalled()
    await wrapper.get('.dp-model button').trigger('click')
    expect(wrapper.findAll('.dp-model')).toHaveLength(20)
    expect(wrapper.get('details button.dp-btn').attributes()).toHaveProperty('disabled')
    expect(wrapper.get('button[type="submit"]').attributes()).not.toHaveProperty('disabled')
    await wrapper.get('form').trigger('submit')
    expect(put).toHaveBeenCalledWith('groups/4/config', expect.objectContaining({ dispatch_model_policies: rules.slice(1) }))
    wrapper.unmount()
  })

  it('prevents zero-valued tuning from being silently replaced by defaults', async () => {
    const wrapper = await open('policy')
    const field = wrapper.get('.dp-tuning .dp-fields input')
    await field.setValue('0')
    expect(wrapper.get('[role="alert"]').text()).toContain('应大于 0')
    await wrapper.get('form').trigger('submit')
    expect(put).not.toHaveBeenCalled()
    await field.setValue('1.5')
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
    expect(wrapper.get('button[type="submit"]').attributes()).not.toHaveProperty('disabled')
    wrapper.unmount()
  })

  it('shares a pending account config read when switching back and forth', async () => {
    const wrapper = await open('health')
    await wrapper.get('button.dp-name').trigger('click')
    await flushPromises()
    let finish!: () => void
    get.mockReturnValueOnce(new Promise(resolve => {
      finish = () => resolve({ _revision: 'v9', cost_cny_per_official_usd: 1, probe_prompt: 'original' })
    }))
    const tab = (label: string) => wrapper.findAll('button').find(button => button.text() === label)!
    await tab('账号设置').trigger('click')
    await tab('健康与探测').trigger('click')
    await tab('账号设置').trigger('click')
    expect(get.mock.calls.filter(([path]) => path === 'channels/9/config')).toHaveLength(1)
    finish()
    await flushPromises()
    await wrapper.get('textarea').setValue('new draft')
    await tab('健康与探测').trigger('click')
    await tab('账号设置').trigger('click')
    expect(wrapper.get<HTMLTextAreaElement>('textarea').element.value).toBe('new draft')
    expect(get.mock.calls.filter(([path]) => path === 'channels/9/config')).toHaveLength(1)
    wrapper.unmount()
  })

  it.each([1.5, 0, undefined])('saves only routing settings with a cost of %s', async (cost) => {
    const wrapper = await open('health')
    await wrapper.get('button.dp-name').trigger('click')
    get.mockResolvedValueOnce({ _revision: 'v9', enabled: true, manual_priority: 0, max_concurrency: 0,
      cost_cny_per_official_usd: cost, _can_edit_routing: true })
    const button = wrapper.findAll('button').find(b => b.text() === '账号设置')!
    await button.trigger('click')
    await flushPromises()
    expect(wrapper.get('fieldset').attributes('disabled')).toBeUndefined()
    await wrapper.get('textarea').setValue('test question')
    await wrapper.get('form').trigger('submit')
    expect(put).toHaveBeenCalledWith('channels/9/config', { _revision: 'v9', probe_prompt: 'test question' })
    expect(post).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it.each(['探测', '手动探测'])('runs %s in one click without prompting or probing on open', async label => {
    const wrapper = await open('health')
    await wrapper.setProps({ isolated: false, probeAllowed: true })
    if (label === '手动探测') await wrapper.get('button.dp-name').trigger('click')
    const probe = wrapper.findAll(label === '探测' ? '.dp-list tbody button' : 'button').find(b => b.text() === label)!
    expect(post).not.toHaveBeenCalled()
    post.mockResolvedValueOnce({ success: true, latencyMs: 75 })
    await probe.trigger('click')
    await flushPromises()
    expect(window.confirm).not.toHaveBeenCalled()
    expect(post).toHaveBeenCalledTimes(1)
    expect(post).toHaveBeenCalledWith('channels/9/probe', {})
    expect(wrapper.text()).toContain('探测成功 · 75 ms')
    wrapper.unmount()
  })

  it('shows recent exclusion details and keeps distinct attempts separate', async () => {
    const wrapper = await open('records')
    expect(get).toHaveBeenCalledWith('dispatch-records', {group_id: 'all', hours: 24})
    await wrapper.get('tbody button').trigger('click')
    expect(wrapper.text()).toContain('并发已满')
    expect(wrapper.text()).toContain('等待探测恢复')
    expect(wrapper.text()).toContain('19.15')
    const rows = mergeReports({ records: [{...decision, retryAttempt: 2}] }, [detail])
    expect(rows[0].scores).toBeUndefined()
    wrapper.unmount()
  })

  it('shows missing health data and suspended accounts separately', () => {
    expect(grade({ ...member, healthDataAvailable: false }, 0)).toBe('unknown')
    expect(grade({ ...member, quotaSuspendedUntilMs: 20 }, 10)).toBe('paused')
    expect(grade({ ...member, schedulable: false }, 10)).toBe('paused')
  })

  it('prevents edits without a write permission and never probes when opening health', async () => {
    const wrapper = await open('policy', false)
    expect(wrapper.get('fieldset').attributes()).toHaveProperty('disabled')
    expect(post.mock.calls.map(([path]) => path)).toEqual(['compare'])
    post.mockClear()
    await wrapper.setProps({ tab: 'health' })
    await wrapper.get('button.dp-name').trigger('click')
    expect(wrapper.text()).toContain('探测历史')
    expect(wrapper.text()).not.toContain('质量巡检')
    expect(wrapper.text()).not.toContain('手动探测将调用上游')
    expect(put).not.toHaveBeenCalled()
    expect(post).not.toHaveBeenCalled()
    wrapper.unmount()
  })
})
