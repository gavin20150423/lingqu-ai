import { mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import DispatchGroups from '../DispatchGroups.vue'

const groups = [
  { id: '1', name: '通用', platform: 'openai' },
  { id: '2', name: '推理', platform: 'gemini' },
  { id: '3', name: '对话', platform: 'anthropic' }
]
const props = {
  groups, counts: new Map([['1', 5], ['2', 24]]), modelValue: 'all', userId: 49
}
const storageKey = 'lingqu:pilot:group-order:49'
const open = (options = {}) => mount(DispatchGroups, { props: { ...props, ...options } })
const ids = (wrapper: ReturnType<typeof open>) =>
  wrapper.findAll('.dg-grid button').map(b => b.attributes('data-group-id'))

beforeEach(() => localStorage.clear())
afterEach(() => {
  vi.restoreAllMocks()
  localStorage.clear()
})

describe('调度分组平铺', () => {
  it('固定全部分组并按平台、名称和编号快速定位，切换后恢复全列表', async () => {
    const wrapper = open()
    expect(ids(wrapper)).toEqual(['all', '1', '2', '3'])
    expect(wrapper.get('.dg-all .dg-count').text()).toBe('29')
    const field = wrapper.get('input')
    for (const q of ['gemINI', '推理', '#2']) {
      await field.setValue(q)
      expect(ids(wrapper)).toEqual(['all', '2'])
    }
    await field.trigger('keydown', { key: 'Enter' })
    expect(wrapper.emitted('update:modelValue')).toEqual([['2']])
    expect(ids(wrapper)).toEqual(['all', '1', '2', '3'])
    await field.setValue('未匹配')
    expect(wrapper.get('.dg-empty').text()).toContain('没有匹配')
    await wrapper.get('.dg-empty button').trigger('click')
    expect(ids(wrapper)).toHaveLength(4)
    wrapper.unmount()
  })

  it('调整顺序只改本机偏好，按管理员和演示环境隔离，重新打开可恢复默认', async () => {
    const wrapper = open()
    const first = wrapper.get('[data-group-id="1"]')
    await first.trigger('keydown', { altKey: true, key: 'ArrowLeft' })
    expect(ids(wrapper)[0]).toBe('all')
    await first.trigger('keydown', { altKey: true, key: 'ArrowRight' })
    expect(ids(wrapper)).toEqual(['all', '2', '1', '3'])
    expect(JSON.parse(localStorage.getItem(storageKey)!)).toEqual(['2', '1', '3'])
    expect(wrapper.emitted('update:modelValue')).toBeUndefined()
    expect(groups[0].id).toBe('1')
    await wrapper.setProps({ userId: 50 })
    expect(ids(wrapper)).toEqual(['all', '1', '2', '3'])
    await wrapper.setProps({ userId: 49, preview: true })
    expect(ids(wrapper)).toEqual(['all', '1', '2', '3'])
    wrapper.unmount()

    const again = open({ allowAll: false, modelValue: '1' })
    expect(ids(again)).toEqual(['2', '1', '3'])
    await again.get('.dg-reset').trigger('click')
    expect(ids(again)).toEqual(['1', '2', '3'])
    expect(localStorage.getItem(storageKey)).toBeNull()
    again.unmount()
  })

  it('只展示当前可见组，忽略已删除和重复的 ID，新分组追加在末尾', async () => {
    localStorage.setItem(storageKey, '["2","404","2","1",false]')
    const wrapper = open()
    expect(ids(wrapper)).toEqual(['all', '2', '1', '3'])
    await wrapper.setProps({ groups: [groups[2], groups[0], { id: '17', name: '新增', platform: 'grok' }] })
    expect(ids(wrapper)).toEqual(['all', '1', '3', '17'])
    await wrapper.get('[data-group-id="17"]').trigger('click')
    expect(wrapper.emitted('update:modelValue')).toEqual([['17']])
    wrapper.unmount()
  })

  it('搜索中和禁用时禁止排序，禁用时不触发分组切换', async () => {
    const wrapper = open()
    await wrapper.get('input').setValue('#')
    await wrapper.get('[data-group-id="1"]').trigger('keydown', { altKey: true, key: 'ArrowRight' })
    expect(ids(wrapper)).toEqual(['all', '1', '2', '3'])
    await wrapper.get('input').setValue('')
    await wrapper.setProps({ disabled: true })
    await wrapper.get('[data-group-id="2"]').trigger('click')
    expect(wrapper.emitted('update:modelValue')).toBeUndefined()
    expect(localStorage.getItem(storageKey)).toBeNull()
    wrapper.unmount()
  })

  it('可处理缓存损坏和无法写入偏好的场景', async () => {
    localStorage.setItem(storageKey, 'invalid')
    const wrapper = open()
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => { throw new Error('quota') })
    await wrapper.get('[data-group-id="1"]').trigger('keydown', { altKey: true, key: 'ArrowRight' })
    expect(wrapper.get('[role=status]').text()).toContain('仅在此页生效')
    expect(ids(wrapper)).toEqual(['all', '2', '1', '3'])
    wrapper.unmount()
  })
})
