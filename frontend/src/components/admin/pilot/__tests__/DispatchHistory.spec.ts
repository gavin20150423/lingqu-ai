import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import DispatchPanel from '../DispatchPanel.vue'
import DispatchHistory from '../DispatchHistory.vue'

const { get, post } = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }))
vi.mock('../api', () => ({ pilotGet: get, pilotPost: post }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ user: { id: 7 } }) }))
vi.mock('@/components/common/BaseDialog.vue', () => ({ default: { template: '<div><slot /></div>' } }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (s: string) => s }) }))

const groups = ['1', '2'].map(id => ({ id, name: 'group' + id, platform: 'openai' }))
const first = { id: '3', name: 'test', provider: 'openai', group: groups[0], enabled: true, dispatchHealthGrade: 'healthy' }
const dashboard = { groups, channels: [first, { ...first, group: groups[1] }, { ...first, id: '4', enabled: false }] }
const point = { checkedAt: '2026-12-24T06:12:24Z', status: 'healthy', ttftMs: 234 }
const loaded = { accountId: '3', loaded: true, usageTimeline: [point], probeTimeline: [] }
const history = { channels: [loaded, { accountId: '4', loaded: true, probeTimeline: [{ ...point, status: 'failed' }] }] }

async function open() {
  const panel = mount(DispatchPanel, { props: { tab: 'overview', writable: true, probeAllowed: true } })
  await flushPromises()
  return panel
}
beforeEach(() => {
  vi.resetAllMocks()
  get.mockImplementation(async path => path === 'dashboard' ? { ...dashboard } : history)
})
afterEach(() => vi.restoreAllMocks())

describe('dispatch history', () => {
  it('shows each recent series with the latest on the right', async () => {
    const timeline = { ...loaded, usageTimeline: [...Array(62).fill(point), { ...point, status: 'degraded' }],
      probeTimeline: [{ status: 'failed', checkedAt: point.checkedAt, pingMs: 370 }] }
    const h = mount(DispatchHistory, { props: { timeline } })
    const rows = h.findAll('.dh-row')
    expect(rows[0].findAll('[data-state]')).toHaveLength(24)
    expect(rows[0].findAll('[data-state]')[23].attributes('title')).toContain('慢响应 · 首字 234 ms')
    expect(rows[1].get('[data-state]').attributes('title')).toContain('失败 · 延迟 370 ms')
    await h.setProps({ expanded: true })
    expect(h.get('.dh-row').findAll('[data-state]')).toHaveLength(60)
    h.unmount()
  })
  it('reads each group once and preserves paused history including in the dialog', async () => {
    const panel = await open()
    const paused = panel.get('tr[data-grade=paused]')
    expect(paused.get('.dp-probe').attributes('disabled')).toBeDefined()
    expect(paused.get('.dh-slot[data-state]').attributes('data-state')).toBe('failed')
    await paused.get('.dp-name').trigger('click')
    await flushPromises()
    expect(get).toHaveBeenCalledTimes(3)
    expect(post).not.toHaveBeenCalled()
    panel.unmount()
  })
  it('distinguishes unloaded data, retries the group, and caches during filtering', async () => {
    get.mockResolvedValueOnce(dashboard).mockResolvedValueOnce({ channels: [{ accountId: '3', loaded: false }] })
    const panel = await open()
    expect(panel.get('.dh-history').text()).toContain('读取失败')
    await panel.get('.dh-message button').trigger('click')
    await flushPromises()
    expect(panel.get('.dh-history').text()).toContain('暂无记录')
    await panel.get('[data-group-id="2"]').trigger('click')
    await panel.get('[data-group-id="all"]').trigger('click')
    await flushPromises()
    expect(get).toHaveBeenCalledTimes(4)
    panel.unmount()
  })
  it('guards duplicate probes and handles business errors without showing raw text', async () => {
    const confirm = vi.spyOn(window, 'confirm')
    let finish!: () => void
    post.mockImplementation(() => new Promise(resolve => {
      finish = () => resolve({ success: false, statusCode: 429, errorMessage: 'sensitive response' })
    }))
    const panel = await open()
    const buttons = panel.findAll('.dp-probe')
    await buttons[0].trigger('click')
    await buttons[1].trigger('click')
    expect(buttons[1].text()).toContain('探测中')
    expect(post).toHaveBeenCalledTimes(1)
    expect(confirm).not.toHaveBeenCalled()
    finish()
    await flushPromises()
    expect(panel.findAll('.dp-result.failed')).toHaveLength(2)
    expect(panel.text()).toContain('探测失败 · HTTP 429')
    expect(panel.text()).not.toContain('sensitive response')
    expect(get).toHaveBeenCalledTimes(6)
    panel.unmount()
  })
})
