import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import OperationsPanel from '../OperationsPanel.vue'

const { pilotGet, pilotPost } = vi.hoisted(() => ({ pilotGet: vi.fn(), pilotPost: vi.fn() }))
vi.mock('../api', () => ({ pilotGet, pilotPost }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
const toast = vi.hoisted(() => ({ showError: vi.fn(), showWarning: vi.fn() }))
vi.mock('@/stores/app', () => ({ useAppStore: () => toast }))

function open(tab: string, probeAllowed = false) {
  return mount(OperationsPanel, {
    props: { tab, probeAllowed, writable: true, reportsAllowed: true },
    global: { stubs: { Icon: true, RouterLink: true } }
  })
}

const account = { id: 12, name: '上游 A', type: 'example', enabled: true, converted_balance: 100, unit: 'USD' }
const currency = { account_id: '12', model: 'clip', upstream_price: 2, local_price: 3, local_currency: 'USD', currency: 'USD', status: 'ok' }
const sample = {
  usage: 12, requests: 10, subscriptionUsage: 4, subscriptionRequests: 2, knownUsage: 0, knownCost: 0, knownRequests: 0,
  byModel: [{ model: 'model-1', requests: 10, usage: 12, knownCost: 0, knownRequests: 0 }]
}
beforeEach(() => {
  vi.resetAllMocks()
  pilotGet.mockResolvedValue({})
})
afterEach(() => {
  vi.useRealTimers()
  vi.restoreAllMocks()
})

describe('运营管理', () => {
  it('分开呈现订阅用量，未记录成本的请求不能计作零成本', async () => {
    pilotGet.mockImplementation((path: string) => path === 'settlement' ? sample : Promise.reject(new Error('remote-error')))
    const wrapper = open('profit')
    await flushPromises()
    expect(wrapper.text()).toContain('其中订阅消耗$4')
    expect(wrapper.text()).toContain('10 笔成本未知')
    expect(wrapper.text()).toContain('有记录的成本—')
    expect(wrapper.text()).toContain('model-1')
    expect(wrapper.text()).toContain('站内计费用量')
    expect(pilotGet.mock.calls.every(([path]) => path === 'settlement')).toBe(true)
    vi.spyOn(window, 'confirm').mockReturnValue(true)
    await wrapper.findAll('button').find(b => b.text().includes('核对调度报表'))!.trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('调度报表暂不可用')
    expect(wrapper.text()).not.toContain('remote-error')
    expect(pilotPost).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('可切换最近用量日期，旧的趋势轮询在组件销毁后停止', async () => {
    vi.useFakeTimers()
    pilotGet.mockImplementation((path: string) => {
      if (path === 'settlement') return { ...sample, requests: 0, latestDate: '2024-01-02', byModel: [] }
      return { aggregation_status: 'refreshing', retry_after_seconds: 2 }
    })
    const wrapper = open('profit')
    await flushPromises()
    const latest = wrapper.findAll('button').find(b => b.text().includes('最近有记录'))
    await latest!.trigger('click')
    await flushPromises()
    expect(pilotGet).toHaveBeenCalledWith('settlement', { date: '2024-01-02' })
    expect(pilotGet).toHaveBeenCalledWith('settlement', { date: '2024-01-02', trend: 7 })
    vi.spyOn(window, 'confirm').mockReturnValue(true)
    await wrapper.findAll('button').find(b => b.text().includes('核对调度报表'))!.trigger('click')
    await flushPromises()
    expect(pilotGet).toHaveBeenCalledWith('daily-profit/trend', { date: '2024-01-02', days: 7 })
    await vi.advanceTimersByTimeAsync(2000)
    expect(pilotGet.mock.calls.filter(([path]) => path === 'daily-profit/trend')).toHaveLength(2)
    wrapper.unmount()
    const calls = pilotGet.mock.calls.length
    await vi.advanceTimersByTimeAsync(8000)
    expect(pilotGet.mock.calls).toHaveLength(calls)
  })

  it('已移除上游订阅，不显示旧接口里的额度，未授权时不显示余额查询', async () => {
    const plan = { id: '1', name: '账号一', subscriptionQuota: {
      configured: true, plan: 'Plan Alpha', daily: { limit: 180000, available: 0, remaining: 180000 }
    } }
    pilotGet.mockImplementation((path: string) => path === 'dashboard' ? { channels: [plan, plan] } : { items: [account] })
    const wrapper = open('balances')
    await flushPromises()
    expect(wrapper.text()).not.toContain('Plan Alpha')
    expect(wrapper.text()).not.toContain('上游订阅额度')
    expect(wrapper.text()).not.toContain('查询余额')
    expect(pilotPost).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('查询已授权账号余额需确认', async () => {
    pilotGet.mockResolvedValue({ items: [account] })
    pilotPost.mockResolvedValue({ success: true })
    const confirm = vi.spyOn(window, 'confirm').mockReturnValueOnce(false).mockReturnValueOnce(true)
    const wrapper = open('balances', true)
    await flushPromises()
    const refresh = wrapper.get('td .op-action')
    await refresh.trigger('click')
    expect(pilotPost).not.toHaveBeenCalled()
    await refresh.trigger('click')
    await flushPromises()
    expect(confirm).toHaveBeenCalledTimes(2)
    expect(pilotPost).toHaveBeenCalledWith('channel-balances/accounts/12/refresh')
    expect(wrapper.text()).toContain('余额已更新')
    wrapper.unmount()
  })

  it('单个查询展示进度、失败提醒、重试结果，失败时保留原余额且不外显原始错误', async () => {
    pilotGet.mockResolvedValue({ items: [{ ...account, balance_updated_time: 1780000000, low_balance: true }] })
    let reject!: (e: unknown) => void
    pilotPost.mockReturnValueOnce(new Promise((_resolve, fail) => { reject = fail }))
    vi.spyOn(window, 'confirm').mockReturnValue(true)
    const wrapper = open('balances', true)
    await flushPromises()
    const refresh = wrapper.get('td .op-action')
    await refresh.trigger('click')
    expect(wrapper.get('tbody tr').attributes('aria-busy')).toBe('true')
    expect(wrapper.get('tbody').text()).toContain('正在查询')
    expect(refresh.attributes('disabled')).toBeDefined()
    reject({ status: 502, message: 'sensitive-value' })
    await flushPromises()
    expect(wrapper.get('[role=alert]').text()).toContain('「上游 A」 查询失败')
    expect(wrapper.text()).not.toContain('sensitive-value')
    expect(toast.showError).toHaveBeenCalledOnce()
    expect(wrapper.get('tbody').text()).toContain('100 USD')
    expect(wrapper.get('tbody').text()).toContain('余额不足')
    expect(refresh.text()).toBe('重新查询')
    pilotPost.mockResolvedValueOnce({ success: true })
    pilotGet.mockRejectedValueOnce(new Error())
    await refresh.trigger('click')
    await flushPromises()
    expect(wrapper.get('tbody').text()).toContain('查询成功')
    expect(wrapper.get('[role=alert]').text()).toContain('当前显示上次记录')
    expect(toast.showWarning).toHaveBeenCalledOnce()
    wrapper.unmount()
  })

  it('未同步的余额占位不计作余额不足，批量操作分别显示成功、失败和跳过', async () => {
    pilotGet.mockResolvedValue({
      summary: { total: 3, monitored: 3, alert_enabled: 1, low_balance: 2 },
      items: [
        { ...account, balance_updated_time: 0, low_balance: true },
        { ...account, id: 13, balance_updated_time: 1780000000, low_balance: true, alert_enabled: true, threshold: 200 },
        { ...account, id: 14, balance_updated_time: 1780000000 }
      ]
    })
    pilotPost.mockResolvedValueOnce({ success: true, succeeded: 1, failed: 1, skipped: 1, results: [
      { id: 12, skipped: true, success: false }, { id: 13, success: false }, { id: 14, success: true }
    ] })
    vi.spyOn(window, 'confirm').mockReturnValue(true)
    const wrapper = open('balances', true)
    await wrapper.setProps({ manage: true })
    await flushPromises()
    expect(wrapper.get('.balance-counts button[data-tone=bad]').text()).toContain('余额不足1')
    await wrapper.findAll('button').find(b => b.text() === '更新全部余额')!.trigger('click')
    await flushPromises()
    expect(wrapper.get('[role=alert]').text()).toContain('已更新 1 个，失败 1 个，跳过 1 个')
    expect(wrapper.findAll('tbody .query-state').map(n => n.text())).toEqual(['已跳过', '查询失败', '查询成功'])
    await wrapper.findAll('button').find(b => b.text() === '只看失败')!.trigger('click')
    expect(wrapper.findAll('tbody tr')).toHaveLength(1)
    expect(wrapper.get('tbody').text()).toContain('#13')
    wrapper.unmount()
  })

  it('本地演示不调用真实账号接口，也不允许编辑模拟账号', async () => {
    vi.useFakeTimers()
    const wrapper = mount(OperationsPanel, {
      props: { tab: 'balances', writable: true, probeAllowed: false, manage: true, isolated: true, preview: true },
      global: { stubs: { Icon: true, RouterLink: true } }
    })
    await flushPromises()
    expect(wrapper.text()).not.toContain('编辑')
    const problem = wrapper.findAll('tbody tr').find(r => r.text().includes('北辰网关'))!
    await problem.get('.op-action').trigger('click')
    await vi.advanceTimersByTimeAsync(1200)
    expect(problem.text()).toContain('查询失败')
    expect(pilotGet).not.toHaveBeenCalled()
    expect(pilotPost).not.toHaveBeenCalled()
    await wrapper.setProps({ preview: false })
    await flushPromises()
    expect(pilotGet).toHaveBeenCalledOnce()
    expect(wrapper.text()).not.toContain('北辰网关')
    expect(wrapper.text()).not.toContain('查询余额')
    wrapper.unmount()
  })

  it('兼容只有汇总的旧响应，取消二次授权时不报错，也不猜测单个账号状态', async () => {
    pilotGet.mockResolvedValue({ summary: { total: 1, monitored: 1 }, items: [account] })
    pilotPost.mockRejectedValueOnce({ code: 'STEP_UP_CANCELLED' })
      .mockResolvedValueOnce({ succeeded: 1, failed: 0 })
    vi.spyOn(window, 'confirm').mockReturnValue(true)
    const wrapper = open('balances', true)
    await wrapper.setProps({ manage: true })
    await flushPromises()
    await wrapper.get('td .op-action').trigger('click')
    await flushPromises()
    expect(wrapper.find('[role=alert]').exists()).toBe(false)
    expect(toast.showError).not.toHaveBeenCalled()
    await wrapper.findAll('button').find(b => b.text() === '更新全部余额')!.trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('已更新 1 个，失败 0 个')
    expect(wrapper.find('.query-state').exists()).toBe(false)
    wrapper.unmount()
  })

  it('视频与采购监控保持只读，不调用旧的自动改价接口', async () => {
    pilotGet.mockImplementation((path: string) => {
      if (path.startsWith('video-')) return { items: [currency, { ...currency, model: 'slow', status: 'above_config' }] }
      if (path === 'cost-management/history') return [{ account_name: '历史记录', success: true }]
      return { upstreams: [{ accounts: [{ account_name: '采购账号', status: 'ok' }] }] }
    })
    const wrapper = open('video', true)
    await flushPromises()
    await wrapper.get('select').setValue('risk')
    expect(wrapper.text()).toContain('slow')
    expect(wrapper.text()).not.toContain('clip')
    await wrapper.setProps({ tab: 'costs' })
    await flushPromises()
    expect(wrapper.text()).toContain('采购账号')
    expect(wrapper.text()).toContain('历史记录')
    expect(pilotPost).not.toHaveBeenCalled()
    expect(pilotGet.mock.calls.every(([path]) => !path.endsWith('/run'))).toBe(true)
    wrapper.unmount()
  })

  it('告警和诊断仅展示开关及统计信息，隐藏凭据和原始错误信息', async () => {
    pilotGet.mockResolvedValue({ bark_enabled: true, smtp_password: 'test-private', last_test_message: 'test-private',
      latestFailure: 'test-private', ready: true, group_count: 4,
      tasks: [{ task: 'retired', label: '旧任务', success: true, lastRunAt: 100 }] })
    const wrapper = open('alerts')
    await flushPromises()
    expect(wrapper.text()).toContain('Bark已开启')
    expect(wrapper.html()).not.toContain('test-private')
    await wrapper.setProps({ tab: 'diagnostics' })
    await flushPromises()
    expect(wrapper.text()).toContain('调度快照就绪')
    expect(wrapper.text()).not.toContain('旧任务')
    expect(wrapper.html()).toContain('/admin/upstreams?tab=tasks')
    expect(wrapper.html()).not.toContain('test-private')
    expect(pilotPost).not.toHaveBeenCalled()
    wrapper.unmount()
  })
})
