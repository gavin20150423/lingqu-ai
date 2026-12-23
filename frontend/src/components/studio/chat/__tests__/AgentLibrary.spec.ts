import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import AgentLibrary from '../AgentLibrary.vue'
import { presets } from '../agents/catalog'
import type { SavedAgent } from '../agents/types'

vi.mock('@/composables/useClipboard', () => ({
  useClipboard: () => ({ copied: ref(false), copyToClipboard: vi.fn() })
}))

const saved = { name: '我的助手', prompt: '按时间顺序列出要点。' }
function open(active: SavedAgent = { name: '', prompt: '' }, agents: SavedAgent[] = [], favorites: string[] = []) {
  return mount(AgentLibrary, { props: { active, agents, favorites } })
}

describe('AgentLibrary', () => {
  it('navigates previews from search without applying or hijacking input composition', async () => {
    const panel = open()
    const search = panel.get('.search-wrap input')
    await search.trigger('keydown', { key: 'ArrowDown', isComposing: true })
    expect(panel.get('.instruction').text()).toBe(presets[0].prompt)
    await search.trigger('keydown', { key: 'ArrowDown' })
    expect(panel.get('.instruction').text()).toBe(presets[1].prompt)
    await search.trigger('keydown', { key: 'ArrowUp' })
    await search.trigger('keydown', { key: 'Enter' })
    expect(panel.get('.instruction').text()).toBe(presets[0].prompt)
    expect(panel.emitted('apply')).toBeUndefined()
  })

  it('keeps previews separate from applying an agent and prefilling an example', async () => {
    const panel = open()
    await panel.findAll('.pick-agent')[1].trigger('click')
    const { name, prompt, example } = presets[1]
    expect(panel.get('.instruction').text()).toBe(prompt)
    expect(panel.emitted('apply')).toBeUndefined()
    await panel.get('.example').trigger('click')
    expect(panel.emitted('apply')).toEqual([[{ name, prompt }, example]])
    expect(panel.emitted('library')).toBeUndefined()
  })

  it('keeps the conversation snapshot if the original preset changed', async () => {
    const snapshot = { name: presets[0].name, prompt: '旧版本的提示词' }
    const panel = open(snapshot)
    expect(panel.get('.picked').text()).toContain('使用中')
    expect(panel.get('.instruction').text()).toBe(snapshot.prompt)
    expect(panel.find('.picked .favorite').exists()).toBe(false)
    await panel.get('.hub-footer .text-action').trigger('click')
    expect(panel.emitted('apply')).toEqual([[{ name: '', prompt: '' }, undefined]])
  })

  it('filters by category and updates the favorite list without applying a prompt', async () => {
    const panel = open()
    const tab = (name: string) => panel.findAll('nav button').find(button => button.text().includes(name))!
    await tab('数据分析').trigger('click')
    expect(panel.findAll('.pick-agent')).toHaveLength(8)
    await panel.get('.search-wrap input').setValue('MySQL 窗口函数')
    await panel.get('.favorite').trigger('click')
    expect(panel.emitted('library')).toEqual([[[], ['data-sql']]])
    await panel.setProps({ favorites: ['data-sql'] })
    await tab('我的收藏').trigger('click')
    expect(panel.findAll('.pick-agent')).toHaveLength(1)
    expect(panel.get('.picked').text()).toContain('SQL 助手')
    await panel.get('.favorite').trigger('click')
    await panel.setProps({ favorites: [] })
    expect(panel.find('.preview').exists()).toBe(false)
    expect(panel.emitted('apply')).toBeUndefined()
  })

  it('creates an editable copy, validates names and keeps the original intact', async () => {
    const panel = open()
    const original = { ...presets[0] }
    await panel.findAll('.section-heading button')[1].trigger('click')
    expect(panel.get<HTMLTextAreaElement>('#instruction').element.value).toBe(original.prompt)
    await panel.get('#agent-name').setValue(original.name)
    await panel.get('#instruction').setValue(saved.prompt)
    await panel.get('.editor .primary').trigger('click')
    expect(panel.get('[role="alert"]').text()).toContain('名称已存在')
    expect(panel.emitted('library')).toBeUndefined()
    await panel.get('#agent-name').setValue(saved.name)
    await panel.get('.editor .primary').trigger('click')
    expect(panel.emitted('library')).toEqual([[[saved], []]])
    expect(panel.emitted('apply')).toEqual([[saved, undefined]])
    expect(presets[0]).toEqual(original)
  })

  it('supports using a one-off instruction without adding it to the saved library', async () => {
    const panel = open()
    await panel.get('.create').trigger('click')
    await panel.get('.editor .text-action').trigger('click')
    expect(panel.get('[role="alert"]').text()).toContain('请输入系统提示词')
    await panel.get('#instruction').setValue(saved.prompt)
    await panel.get('.editor .text-action').trigger('click')
    expect(panel.emitted('apply')).toEqual([[{ name: '自定义', prompt: saved.prompt }, undefined]])
    expect(panel.emitted('library')).toBeUndefined()
  })

  it('retains favorite status when a saved agent is renamed', async () => {
    const panel = open(saved, [saved], ['dev-engineer', 'custom:' + saved.name])
    await panel.findAll('.section-heading button')[1].trigger('click')
    await panel.get('#agent-name').setValue('新名称')
    await panel.get('.editor .primary').trigger('click')
    expect(panel.emitted('library')).toEqual([[[{ ...saved, name: '新名称' }], ['dev-engineer', 'custom:新名称']]])
  })

  it('requires confirmation for deletion and clears a deleted active agent', async () => {
    const panel = open(saved, [saved], ['custom:' + saved.name])
    await panel.get('[aria-label="删除智能体"]').trigger('click')
    await panel.get('.delete-confirm .secondary').trigger('click')
    expect(panel.emitted('library')).toBeUndefined()
    await panel.get('[aria-label="删除智能体"]').trigger('click')
    await panel.get('.danger').trigger('click')
    expect(panel.emitted('library')).toEqual([[[], []]])
    expect(panel.emitted('apply')).toEqual([[{ name: '', prompt: '' }, undefined]])
  })
})
