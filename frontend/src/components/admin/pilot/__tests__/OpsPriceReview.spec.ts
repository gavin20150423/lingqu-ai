import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import OpsPriceReview from '../OpsPriceReview.vue'

const { pilotGet, pilotPost } = vi.hoisted(() => ({ pilotGet: vi.fn(), pilotPost: vi.fn() }))
vi.mock('../api', () => ({ pilotGet, pilotPost }))

const target = { id: 'revision', name: '测试', account_id: '9', unit: 'per_request', model: 'local-demo-video', resolution: '720p', cost: 0.5 }
const pending = { id: 'proposal', target, after: 0.55, status: 'pending', source: 'example', created: 100 }
const view = { targets: [target], items: [pending], settings: { alert_enabled: false, interval_minutes: 0 } }
beforeEach(() => {
  vi.resetAllMocks()
  vi.spyOn(window, 'confirm').mockReturnValue(true)
  pilotGet.mockResolvedValue(view)
  pilotPost.mockResolvedValue({ success: true })
})
afterEach(() => { vi.restoreAllMocks() })

describe('价格变动审核', () => {
  it('限制检查范围到已启用的上游，切回全部后不发送账号参数', async () => {
    pilotGet.mockImplementation((path: string) => path === 'price-review' ? view : { items: [
      { id: 7, name: '上游 A', enabled: true, cost_sync_enabled: true },
      { id: 8, name: '上游 B', enabled: false, cost_sync_enabled: true },
      { id: 9, name: '上游 C', enabled: true, cost_sync_enabled: false }
    ] })
    pilotPost.mockResolvedValue({ success: true, observed: 5, failures: 1, added: 3 })
    const wrapper = mount(OpsPriceReview, { props: { kind: 'costs', probeAllowed: true } })
    await flushPromises()
    const scope = wrapper.get('select[aria-label="检查范围"]')
    expect(scope.findAll('option')).toHaveLength(2)
    await scope.setValue('7')
    await wrapper.get('button.accent').trigger('click')
    await flushPromises()
    expect(pilotPost).toHaveBeenCalledWith('price-review', { kind: 'costs', action: 'scan', balance_account_id: 7 })
    expect(wrapper.text()).toContain('已检查 5 项，失败 1 项，新增 3 条待确认报价')
    await scope.setValue('0')
    await wrapper.get('button.accent').trigger('click')
    await flushPromises()
    expect(pilotPost).toHaveBeenLastCalledWith('price-review', { kind: 'costs', action: 'scan' })
    wrapper.unmount()
  })

  it('手动检查与任务中心冲突时，提示正在执行', async () => {
    pilotPost.mockRejectedValue({ status: 409 })
    const wrapper = mount(OpsPriceReview, { props: { kind: 'video', probeAllowed: true } })
    await flushPromises()
    expect(wrapper.find('select[aria-label="检查范围"]').exists()).toBe(false)
    await wrapper.get('button.accent').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('报价检查正在执行')
    expect(wrapper.emitted('changed')).toBeUndefined()
    wrapper.unmount()
  })

  it('隔离示例只提交候选，确认应用仅发送候选 ID', async () => {
    const wrapper = mount(OpsPriceReview, { props: { kind: 'video', isolated: true, probeAllowed: true } })
    await flushPromises()
    expect(wrapper.text()).not.toContain('检查上游报价')
    await wrapper.findAll('button').find(b => b.text() === '试用示例')!.trigger('click')
    await flushPromises()
    expect(pilotPost).toHaveBeenCalledTimes(1)
    expect(pilotPost).toHaveBeenCalledWith('price-review', { kind: 'video', action: 'propose', example: true, target: 'revision', after: 0.55 })
    await wrapper.findAll('button').find(b => b.text() === '确认应用')!.trigger('click')
    await flushPromises()
    expect(pilotPost).toHaveBeenLastCalledWith('price-review', { kind: 'video', action: 'approve', id: 'proposal' })
    expect(wrapper.emitted('changed')).toHaveLength(2)
    wrapper.unmount()
  })

  it('失效报价仅可拒绝，点击拒绝不再弹原生确认直接提交', async () => {
    pilotGet.mockResolvedValue({ ...view, targets: [{ ...target, locked: true }] })
    const wrapper = mount(OpsPriceReview, { props: { kind: 'video' } })
    await flushPromises()
    expect(wrapper.text()).not.toContain('试用示例')
    expect(wrapper.text()).not.toContain('确认应用')
    expect(wrapper.text()).toContain('配置已变或已锁定')
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(false)
    await wrapper.findAll('button').find(b => b.text() === '拒绝')!.trigger('click')
    await flushPromises()
    expect(confirm).not.toHaveBeenCalled()
    expect(pilotPost).toHaveBeenCalledWith('price-review', { kind: 'video', action: 'reject', id: 'proposal' })
    wrapper.unmount()
  })
})
