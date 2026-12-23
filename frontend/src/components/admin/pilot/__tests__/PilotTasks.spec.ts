import { enableAutoUnmount, flushPromises, mount, RouterLinkStub } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import PilotTasks from '../PilotTasks.vue'
import type { PilotTask, PilotTaskCenter, PilotTaskRun } from '../api'
import { pilotAction } from '../usePilotAction'

const { get, post } = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }))
vi.mock('../api', () => ({ pilotGet: get, pilotPost: post }))
const sensitive = vi.fn((action: () => Promise<unknown>) => action())

const latest: PilotTaskRun = {
  status: 'partial', checked: 9, attempted: 5, succeeded: 3, failed: 2, skipped: 4,
  started_at: 1704067201, finished_at: 1704067208, message: '两个账号未收到响应'
}
function task(overrides: Partial<PilotTask> = {}): PilotTask {
  return {
    id: 'balance', label: '余额更新', description: '更新上游余额', available: true, reason: '',
    can_run: true, can_toggle: true, can_edit_interval: true, enabled: true, running: false,
    interval_minutes: 30, min_minutes: 5, max_minutes: 1440, next_at: 1704069000, history: [],
    ...overrides
  }
}
function center(...tasks: PilotTask[]): PilotTaskCenter {
  return { isolated: false, embedded: true, gateway_dispatch: true, background: true, tasks }
}
async function render(data: PilotTaskCenter) {
  get.mockResolvedValue(data)
  const wrapper = mount(PilotTasks, {
    global: { provide: { [pilotAction]: sensitive }, stubs: { Icon: true, RouterLink: RouterLinkStub } }
  })
  await flushPromises()
  return wrapper
}

enableAutoUnmount(afterEach)
beforeEach(() => {
  vi.clearAllMocks()
  vi.spyOn(window, 'confirm').mockReturnValue(true)
})
afterEach(() => {
  vi.useRealTimers()
  vi.restoreAllMocks()
})

describe('后台任务中心', () => {
  it('分别展示环境、开关、最近真实结果与历史，支持固定周期和按计划管理', async () => {
    const wrapper = await render({
      ...center(
        task({ available: false, reason: '暂停访问上游', can_run: false, last: latest, history: [
          latest, { ...latest, status: 'skipped', attempted: 0, succeeded: 0, failed: 0, message: '无匹配账号' }
        ] }),
        task({ id: 'snapshot', label: '调度快照', can_edit_interval: false, interval_minutes: 0, can_toggle: false }),
        task({ id: 'pelican', label: '鹈鹕骑车', can_run: false, can_edit_interval: false, can_toggle: false,
          href: '/admin/channels/monitor?tab=quality' })
      ), isolated: true, background: false
    })
    expect(get).toHaveBeenCalledWith('tasks')
    expect(wrapper.text()).toContain('隔离预览')
    const balance = wrapper.get('[data-task="balance"]')
    expect(balance.get('[role=switch]').attributes('aria-checked')).toBe('true')
    expect(balance.text()).toContain('环境暂停')
    expect(balance.text()).toContain('暂停访问上游')
    expect(balance.text()).not.toContain('立即执行')
    expect(balance.text()).not.toContain('下次')
    for (const label of ['部分完成', '检查 9', '尝试 5', '成功 3', '失败 2', '跳过 4', '两个账号未收到响应']) {
      expect(balance.text()).toContain(label)
    }
    await balance.get('[aria-expanded]').trigger('click')
    const history = balance.get('.history')
    expect(history.text()).toContain('08:00:08')
    expect(history.text()).toContain('已跳过')
    expect(history.text()).toContain('尝试 0')
    expect(history.text()).toContain('无匹配账号')
    expect(wrapper.get('[data-task="snapshot"]').text()).toContain('每 8 秒')
    expect(wrapper.get('[data-task="pelican"]').text()).toContain('暂无执行记录')
    expect(wrapper.findAllComponents(RouterLinkStub).map(link => link.props('to'))).toContain('/admin/channels/monitor?tab=quality')
    expect(post).not.toHaveBeenCalled()
  })

  it('显示秒级间隔与执行来源，按权限允许单次刷新尚未开启定时调度的余额', async () => {
    const wrapper = await render(center(
      task({ id: 'probe', label: '健康探测', interval_seconds: 90, interval_minutes: 1 }),
      task({ id: 'snapshot', label: '快照', interval_seconds: 12, interval_minutes: 0 }),
      task({ id: 'balance', label: '余额同步', enabled: false, can_edit_interval: false,
        last: { ...latest, manual: true }, history: [{ ...latest, manual: false }] }),
      task({ id: 'pelican', label: '鹈鹕骑车', last: { ...latest, manual: false, started_at: 0 }, can_run: false })
    ))
    expect(wrapper.get('[data-task="probe"]').text()).toContain('每 90 秒')
    expect(wrapper.get('[data-task="snapshot"]').text()).toContain('每 12 秒')
    expect(wrapper.get('[data-task="pelican"]').text()).toContain('完成于')
    expect(wrapper.get('[data-task="pelican"] .latest').text()).not.toContain('定时')
    const balance = wrapper.get('[data-task="balance"]')
    expect(balance.get('.latest').text()).toContain('手动')
    await balance.get('[aria-expanded]').trigger('click')
    expect(balance.get('.history').text()).toContain('定时')
    await balance.get('.actions button.op-btn').trigger('click')
    await flushPromises()
    expect(window.confirm).toHaveBeenCalledWith(expect.stringContaining('会查询上游余额'))
    expect(post).toHaveBeenCalledWith('tasks/balance', { action: 'run', confirm: true })
  })

  it('确认后通过二次验证提交执行请求，重新加载结果，不把请求成功当成执行成功', async () => {
    const wrapper = await render(center(task({ id: 'retention', label: '清理记录' })))
    const button = wrapper.get('.actions button.op-btn')
    vi.mocked(window.confirm).mockReturnValueOnce(false)
    await button.trigger('click')
    expect(window.confirm).toHaveBeenCalledWith(expect.stringContaining('无法撤销'))
    expect(post).not.toHaveBeenCalled()
    get.mockResolvedValueOnce(center(task({ id: 'retention', label: '清理记录',
      last: { ...latest, status: 'failed', succeeded: 0, message: '清理未完成' } })))
    await button.trigger('click')
    await flushPromises()
    expect(sensitive).toHaveBeenCalledOnce()
    expect(post).toHaveBeenCalledWith('tasks/retention', { action: 'run', confirm: true })
    expect(get).toHaveBeenCalledTimes(2)
    expect(wrapper.text()).toContain('清理未完成')
    expect(wrapper.text()).not.toContain('执行成功')
  })

  it('只修改选中任务的指定设置，按服务端范围校验分钟数，失败保留草稿', async () => {
    const wrapper = await render(center(task(), task({ id: 'probe', label: '自动探测', enabled: false })))
    await wrapper.get('[data-task="probe"] [role=switch]').trigger('click')
    await flushPromises()
    expect(window.confirm).toHaveBeenCalledWith(expect.stringContaining('可能产生费用'))
    expect(post).toHaveBeenCalledWith('tasks/probe', { action: 'configure', enabled: true, confirm: true })
    await wrapper.get('[aria-label="修改余额更新间隔"]').trigger('click')
    const input = wrapper.get<HTMLInputElement>('input')
    for (const value of ['4', '5.5', '1441', '', '30']) {
      await input.setValue(value)
      await wrapper.get('form').trigger('submit')
    }
    expect(post).toHaveBeenCalledTimes(1)
    await input.setValue('15')
    post.mockRejectedValueOnce({ status: 409 })
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(wrapper.text()).toContain('任务状态已变更')
    expect(input.element.value).toBe('15')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(post).toHaveBeenLastCalledWith('tasks/balance', { action: 'configure', interval_minutes: 15, confirm: true })
    expect(wrapper.find('form').exists()).toBe(false)
  })

  it('后台刷新保留展开内容和编辑状态，更新失败保留旧数据并阻止过期操作', async () => {
    vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
    const wrapper = await render(center(task({ running: true })))
    expect(wrapper.get('.actions button.op-btn').attributes()).toHaveProperty('disabled')
    expect(wrapper.get('[role=switch]').attributes()).toHaveProperty('disabled')
    get.mockResolvedValueOnce(center(task()))
    await wrapper.get('header button').trigger('click')
    await flushPromises()
    await wrapper.get('[aria-expanded]').trigger('click')
    await wrapper.get('[aria-label="修改余额更新间隔"]').trigger('click')
    await wrapper.get('input').setValue('60')
    get.mockRejectedValueOnce(new Error('offline'))
    await vi.advanceTimersByTimeAsync(10000)
    await flushPromises()
    expect(wrapper.get('[role=alert]').text()).toContain('上次记录')
    expect(wrapper.get('[role=switch]').attributes()).toHaveProperty('disabled')
    expect(wrapper.get('.history').text()).toContain('暂无历史记录')
    get.mockResolvedValueOnce(center(task({ last: latest, history: [latest] })))
    await vi.advanceTimersByTimeAsync(10000)
    await flushPromises()
    expect(wrapper.find('[role=alert]').exists()).toBe(false)
    expect(wrapper.get('.history').text()).toContain('部分完成')
    expect(wrapper.get<HTMLInputElement>('input').element.value).toBe('60')
    expect(post).not.toHaveBeenCalled()
    wrapper.unmount()
    await vi.advanceTimersByTimeAsync(10000)
    expect(get).toHaveBeenCalledTimes(4)
  })

  it('未连接内置引擎仍可查看鹈鹕计划，空列表不虚构执行记录', async () => {
    const wrapper = await render({ ...center(), embedded: false, background: false })
    expect(wrapper.text()).toContain('当前没有可展示的任务')
    get.mockResolvedValueOnce({ ...center(task({
      id: 'pelican', label: '鹈鹕骑车', can_run: false, can_toggle: false, can_edit_interval: false
    })), embedded: false })
    await wrapper.get('header button').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('鹈鹕骑车')
    expect(wrapper.text()).toContain('暂无执行记录')
    expect(post).not.toHaveBeenCalled()
  })
})
