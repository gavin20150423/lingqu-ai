import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { reactive } from 'vue'
import DashboardView from '../DashboardView.vue'

const { list, snapshot } = vi.hoisted(() => ({ list: vi.fn(), snapshot: vi.fn() }))
const app = reactive({
  publicSettingsLoaded: true,
  cachedPublicSettings: {
    channel_monitor_mode: 'v2',
    channel_monitor_enabled: true,
    user_menu_config: { visibility: { monitor: true } }
  },
  fetchPublicSettings: vi.fn()
})
const auth = reactive({ isAdmin: false, refreshUser: vi.fn() })
vi.mock('@/stores/auth', () => ({ useAuthStore: () => auth }))
vi.mock('@/stores/app', () => ({ useAppStore: () => app }))
vi.mock('@/api/channelMonitor', () => ({ channelMonitorUserAPI: { list } }))
vi.mock('@/api/channelMonitorV2', () => ({ getSnapshot: snapshot }))
vi.mock('@/api/usage', () => ({
  usageAPI: {
    getDashboardStats: async () => ({}),
    getDashboardSnapshotV2: async () => ({}),
    query: async () => ({ items: [] })
  }
}))
vi.mock('@/components/layout/UserWorkspaceLayout.vue', () => ({ default: { template: '<div><slot /></div>' } }))
vi.mock('@/components/studio/StudioOverview.vue', () => ({
  default: {
    props: ['health', 'status', 'failed'],
    template: '<div :data-health="health" :data-failed="failed">{{ status }}</div>'
  }
}))

enableAutoUnmount(afterEach)
beforeEach(() => {
  auth.isAdmin = false
  app.publicSettingsLoaded = true
  app.cachedPublicSettings.channel_monitor_mode = 'v2'
  app.cachedPublicSettings.channel_monitor_enabled = true
  app.cachedPublicSettings.user_menu_config.visibility.monitor = true
  list.mockReset().mockResolvedValue({ items: [{ primary_status: 'operational' }] })
  snapshot.mockReset().mockResolvedValue({ health: { overall: 'healthy' }, coverage: {}, metrics: { request_count: 0 } })
})

describe('user dashboard service status', () => {
  it.each([false, true])('uses the unfiltered V2 endpoint for the current role (admin = %s)', async admin => {
    auth.isAdmin = admin
    const view = mount(DashboardView)
    await flushPromises()
    expect(snapshot).toHaveBeenCalledWith(
      { range: '90m', platforms: [], models: [], groupIds: [] }, admin, expect.any(AbortSignal)
    )
    expect(list).not.toHaveBeenCalled()
    expect(view.text()).toContain('近 90 分钟 · 服务运行正常')
    expect(view.get('[data-health]').attributes('data-health')).toBe('healthy')
  })

  it.each([
    ['warning', false, '服务出现波动'],
    ['critical', false, '服务表现异常'],
    ['unknown', true, '正在汇总服务数据'],
    ['unknown', false, '调用样本不足']
  ])('uses V2 health %s and the current bootstrap state (%s)', async (overall, active, label) => {
    snapshot.mockResolvedValueOnce({ health: { overall }, coverage: { bootstrap: { active } } })
    const view = mount(DashboardView)
    await flushPromises()
    expect(view.text()).toContain(label)
  })

  it('loads neither mode before settings arrive or when visibility/monitoring is disabled', async () => {
    app.publicSettingsLoaded = false
    const view = mount(DashboardView)
    await flushPromises()
    expect(app.fetchPublicSettings).toHaveBeenCalled()
    app.cachedPublicSettings.channel_monitor_enabled = false
    app.publicSettingsLoaded = true
    await flushPromises()
    app.cachedPublicSettings.channel_monitor_enabled = true
    app.cachedPublicSettings.user_menu_config.visibility.monitor = false
    await flushPromises()
    expect(view.text()).toBe('')
    expect(snapshot).not.toHaveBeenCalled()
    expect(list).not.toHaveBeenCalled()
    app.cachedPublicSettings.user_menu_config.visibility.monitor = true
    await flushPromises()
    expect(snapshot).toHaveBeenCalledOnce()
  })

  it('discards the last V2 result when the mode changes back to V1', async () => {
    let complete!: (snapshot: unknown) => void
    snapshot.mockImplementationOnce(() => new Promise(resolve => { complete = resolve }))
    list.mockResolvedValueOnce({ items: [{ primary_status: 'failed' }] })
    const view = mount(DashboardView)
    await flushPromises()
    app.cachedPublicSettings.channel_monitor_mode = 'v1'
    await flushPromises()
    expect(list).toHaveBeenCalledOnce()
    expect(snapshot.mock.calls[0][2].aborted).toBe(true)
    complete({ health: { overall: 'healthy' }, coverage: {} })
    await flushPromises()
    expect(view.text()).toContain('部分服务异常')
  })

  it('does not treat failed V2 reads as empty V1 data or interrupt the usage dashboard', async () => {
    snapshot.mockRejectedValueOnce(new Error('Failed to load'))
    const view = mount(DashboardView)
    await flushPromises()
    expect(list).not.toHaveBeenCalled()
    expect(view.text()).toContain('暂时无法更新服务状态')
    expect(view.get('[data-failed]').attributes('data-failed')).toBe('false')
  })
})
