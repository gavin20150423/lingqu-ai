import { mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { VueDraggable } from 'vue-draggable-plus'
import DispatchGroups from '../DispatchGroups.vue'

const groups = [
  { id: '1', name: '通用', platform: 'openai' },
  { id: '2', name: '推理', platform: 'gemini' },
  { id: '3', name: '对话', platform: 'anthropic' },
  { id: '4', name: 'Claude 备用', platform: 'anthropic' },
  { id: '5', name: 'GPT Plus', platform: 'openai' }
]
const props = {
  groups, counts: new Map([['1', 5], ['2', 24]]), modelValue: 'all', userId: 49
}
const storageKey = 'lingqu:pilot:group-order:49'
const open = (options = {}) => mount(DispatchGroups, { props: { ...props, ...options } })
const sectionIds = (wrapper: ReturnType<typeof open>, platform: string) => {
  const section = wrapper.find(`[data-platform-section="${platform}"]`)
  return section.exists() ? section.findAll('.dg-grid button').map(b => b.attributes('data-group-id')) : []
}
const allIds = (wrapper: ReturnType<typeof open>) =>
  wrapper.findAll('.dg-grid button').map(b => b.attributes('data-group-id'))
const sectionKeys = (wrapper: ReturnType<typeof open>) =>
  wrapper.findAll('.dg-section').map(s => s.attributes('data-platform-section'))

beforeEach(() => localStorage.clear())
afterEach(() => {
  vi.restoreAllMocks()
  localStorage.clear()
})

describe('调度分组按平台分类', () => {
  it('按平台归类并固定全部分组，平台顺序遵循平台清单，计数正确', () => {
    const wrapper = open()
    expect(sectionKeys(wrapper)).toEqual(['anthropic', 'openai', 'gemini'])
    expect(sectionIds(wrapper, 'openai')).toEqual(['1', '5'])
    expect(sectionIds(wrapper, 'anthropic')).toEqual(['3', '4'])
    expect(sectionIds(wrapper, 'gemini')).toEqual(['2'])
    expect(wrapper.get('[data-platform-section="openai"]').attributes('aria-label')).toBe('OpenAI 分组')
    expect(wrapper.get('[data-platform-section="openai"] .dg-section-count').text()).toBe('2')
    expect(wrapper.get('.dg-all-row [data-group-id="all"]').text()).toContain('全部分组')
    expect(wrapper.get('.dg-all .dg-count').text()).toBe('29')
    // 全部分组不在任何分类的拖拽容器内
    expect(wrapper.find('.dg-grid .dg-all').exists()).toBe(false)
    wrapper.unmount()
  })

  it('未收录平台独立成类，空平台归入末尾未分类，allowAll=false 时不显示全部分组', () => {
    const wrapper = open({
      allowAll: false,
      groups: [
        { id: '10', name: '神秘渠道', platform: 'acme_new' },
        { id: '11', name: '无平台', platform: '' },
        { id: '12', name: 'GPT', platform: 'openai' }
      ]
    })
    expect(sectionKeys(wrapper)).toEqual(['openai', 'acme_new', ''])
    expect(sectionIds(wrapper, 'acme_new')).toEqual(['10'])
    expect(sectionIds(wrapper, '')).toEqual(['11'])
    expect(wrapper.get('[data-platform-section=""] .dg-section-title').text()).toBe('未分类')
    expect(wrapper.get('[data-platform-section="acme_new"] .dg-section-title').text()).toBe('acme_new')
    expect(wrapper.find('.dg-all').exists()).toBe(false)
    wrapper.unmount()
  })

  it('按平台、名称和编号搜索后仍按平台分类，只保留有匹配的分类，清空后恢复全列表', async () => {
    const wrapper = open()
    const field = wrapper.get('input')
    await field.setValue('anthropic')
    expect(sectionKeys(wrapper)).toEqual(['anthropic'])
    expect(sectionIds(wrapper, 'anthropic')).toEqual(['3', '4'])
    expect(wrapper.get('.dg-all').exists()).toBe(true)

    await field.setValue('gpt plus')
    expect(sectionIds(wrapper, 'openai')).toEqual(['5'])
    expect(sectionIds(wrapper, 'anthropic')).toEqual([])

    await field.setValue('#2')
    expect(sectionKeys(wrapper)).toEqual(['gemini'])
    await field.trigger('keydown', { key: 'Enter' })
    expect(wrapper.emitted('update:modelValue')).toEqual([['2']])
    expect(sectionKeys(wrapper)).toEqual(['anthropic', 'openai', 'gemini'])

    await field.setValue('未匹配')
    expect(sectionKeys(wrapper)).toEqual([])
    expect(wrapper.get('.dg-empty').text()).toContain('没有匹配')
    await wrapper.get('.dg-empty button').trigger('click')
    expect(allIds(wrapper)).toHaveLength(5)
    wrapper.unmount()
  })

  it('只能在对应平台分类内排序（键盘与拖拽），不影响其他分类且持久化为兼容的扁平 ID 数组', async () => {
    const wrapper = open()
    // openai 分类内把 GPT Plus(5) 移到 通用(1) 前面；再把 通用(1) 往前移，不能跨进 anthropic
    await wrapper.get('[data-group-id="5"]').trigger('keydown', { altKey: true, key: 'ArrowLeft' })
    expect(sectionIds(wrapper, 'openai')).toEqual(['5', '1'])
    await wrapper.get('[data-group-id="5"]').trigger('keydown', { altKey: true, key: 'ArrowLeft' })
    expect(sectionIds(wrapper, 'openai')).toEqual(['5', '1'])
    expect(sectionIds(wrapper, 'anthropic')).toEqual(['3', '4'])
    expect(sectionIds(wrapper, 'gemini')).toEqual(['2'])
    expect(JSON.parse(localStorage.getItem(storageKey)!)).toEqual(['3', '4', '5', '1', '2'])

    // 通过 VueDraggable 模拟拖拽重排 anthropic 分类
    const draggables = wrapper.findAllComponents(VueDraggable)
    expect(draggables).toHaveLength(3)
    expect(draggables.every(d => d.props('group') === undefined)).toBe(true)
    const anthropicDrag = wrapper.get('[data-platform-section="anthropic"]').findComponent(VueDraggable)
    anthropicDrag.vm.$emit('update:modelValue', [
      { id: '4', name: 'Claude 备用', platform: 'anthropic' },
      { id: '3', name: '对话', platform: 'anthropic' }
    ])
    await wrapper.vm.$nextTick()
    expect(sectionIds(wrapper, 'anthropic')).toEqual(['4', '3'])
    expect(sectionIds(wrapper, 'openai')).toEqual(['5', '1'])
    expect(JSON.parse(localStorage.getItem(storageKey)!)).toEqual(['4', '3', '5', '1', '2'])
    expect(wrapper.emitted('update:modelValue')).toBeUndefined()
    expect(groups[0].id).toBe('1')
    wrapper.unmount()
  })

  it('拒绝跨平台混入或丢失分组的拖拽回调数据，也不会写入非本平台分组', async () => {
    const wrapper = open()
    const openaiDrag = wrapper.get('[data-platform-section="openai"]').findComponent(VueDraggable)
    // 模拟异常载荷：试图把 anthropic 的 3 塞进 openai，同时漏掉 1
    openaiDrag.vm.$emit('update:modelValue', [
      { id: '5', name: 'GPT Plus', platform: 'openai' },
      { id: '3', name: '对话', platform: 'anthropic' }
    ])
    await wrapper.vm.$nextTick()
    expect(sectionIds(wrapper, 'openai')).toEqual(['5', '1'])
    expect(sectionIds(wrapper, 'anthropic')).toEqual(['3', '4'])
    expect(JSON.parse(localStorage.getItem(storageKey)!)).toEqual(['3', '4', '5', '1', '2'])
    wrapper.unmount()
  })

  it('旧版平铺顺序缓存只在本平台内部生效，忽略已删除/重复 ID，新分组追加在本分类末尾', async () => {
    localStorage.setItem(storageKey, '["4","5","404","4","1",false]')
    const wrapper = open()
    expect(sectionIds(wrapper, 'anthropic')).toEqual(['4', '3'])
    expect(sectionIds(wrapper, 'openai')).toEqual(['5', '1'])
    await wrapper.setProps({
      groups: [
        groups[2], groups[0],
        { id: '4', name: 'Claude 备用', platform: 'anthropic' },
        { id: '17', name: 'Claude 新增', platform: 'anthropic' },
        { id: '18', name: 'Grok 新平台', platform: 'grok' }
      ]
    })
    expect(sectionIds(wrapper, 'anthropic')).toEqual(['4', '3', '17'])
    expect(sectionIds(wrapper, 'openai')).toEqual(['1'])
    expect(sectionIds(wrapper, 'grok')).toEqual(['18'])
    await wrapper.get('[data-group-id="17"]').trigger('click')
    expect(wrapper.emitted('update:modelValue')).toEqual([['17']])
    wrapper.unmount()
  })

  it('顺序偏好按管理员和演示环境隔离，恢复默认顺序清空本地存储', async () => {
    const wrapper = open()
    await wrapper.get('[data-group-id="5"]').trigger('keydown', { altKey: true, key: 'ArrowLeft' })
    expect(sectionIds(wrapper, 'openai')).toEqual(['5', '1'])
    await wrapper.setProps({ userId: 50 })
    expect(sectionIds(wrapper, 'openai')).toEqual(['1', '5'])
    await wrapper.setProps({ userId: 49, preview: true })
    expect(sectionIds(wrapper, 'openai')).toEqual(['1', '5'])
    expect(sectionIds(wrapper, 'anthropic')).toEqual(['3', '4'])
    await wrapper.get('[data-group-id="4"]').trigger('keydown', { altKey: true, key: 'ArrowLeft' })
    expect(sectionIds(wrapper, 'anthropic')).toEqual(['4', '3'])
    // preview 的调整不污染非 preview 的本地偏好
    expect(JSON.parse(localStorage.getItem(storageKey)!)).toEqual(['3', '4', '5', '1', '2'])
    wrapper.unmount()

    const again = open({ allowAll: false, modelValue: '1' })
    expect(sectionIds(again, 'openai')).toEqual(['5', '1'])
    expect(sectionIds(again, 'anthropic')).toEqual(['3', '4'])
    await again.get('.dg-reset').trigger('click')
    expect(sectionIds(again, 'anthropic')).toEqual(['3', '4'])
    expect(localStorage.getItem(storageKey)).toBeNull()
    again.unmount()
  })

  it('搜索中和禁用时禁止排序（含拖拽组件 disabled），禁用时不触发分组切换', async () => {
    const wrapper = open()
    await wrapper.get('input').setValue('#')
    await wrapper.get('[data-group-id="4"]').trigger('keydown', { altKey: true, key: 'ArrowLeft' })
    const openaiDrag = wrapper.get('[data-platform-section="openai"]').findComponent(VueDraggable)
    openaiDrag.vm.$emit('update:modelValue', [
      { id: '5', name: 'GPT Plus', platform: 'openai' },
      { id: '1', name: '通用', platform: 'openai' }
    ])
    await wrapper.vm.$nextTick()
    expect(sectionIds(wrapper, 'openai')).toEqual(['1', '5'])
    expect(localStorage.getItem(storageKey)).toBeNull()

    await wrapper.get('input').setValue('')
    expect(wrapper.findAllComponents(VueDraggable).every(d => d.props('disabled') === false)).toBe(true)
    await wrapper.setProps({ disabled: true })
    expect(wrapper.findAllComponents(VueDraggable).every(d => d.props('disabled') === true)).toBe(true)
    await wrapper.get('[data-group-id="2"]').trigger('click')
    expect(wrapper.emitted('update:modelValue')).toBeUndefined()
    wrapper.unmount()
  })

  it('可处理缓存损坏和无法写入偏好的场景', async () => {
    localStorage.setItem(storageKey, 'invalid')
    const wrapper = open()
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => { throw new Error('quota') })
    await wrapper.get('[data-group-id="5"]').trigger('keydown', { altKey: true, key: 'ArrowLeft' })
    expect(wrapper.get('[role=status]').text()).toContain('仅在此页生效')
    expect(sectionIds(wrapper, 'openai')).toEqual(['5', '1'])
    wrapper.unmount()
  })
})
