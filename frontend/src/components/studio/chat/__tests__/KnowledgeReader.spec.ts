import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import KnowledgeReader from '../KnowledgeReader.vue'

const doc = { name: '员工手册.txt', text: '第一章\n请假需提前三天。\n附录 A：API 文档\n附录 B：api 示例' }

function openReader(initialText?: string) {
  return mount(KnowledgeReader, { props: { doc, selected: false, canCite: true, initialText } })
}

describe('KnowledgeReader', () => {
  it('jumps to the referenced occurrence when a document repeats a passage', async () => {
    const reader = openReader('附录')
    await reader.setProps({ initialStart: doc.text.lastIndexOf('附录') })
    expect(reader.get('mark').element.previousSibling?.textContent).toContain('附录 A')
  })

  it('keeps the full text intact and restores the referenced passage after searching', async () => {
    const reader = openReader('请假需提前三天。')
    expect(reader.get('#reader-title').text()).toBe(doc.name)
    expect(reader.get('.document-text').element.textContent).toBe(doc.text)
    expect(reader.get('mark').text()).toBe('请假需提前三天。')
    await reader.get('input').setValue('附录')
    expect(reader.get('mark').text()).toBe('附录')
    await reader.get('.locate').trigger('click')
    expect(reader.get<HTMLInputElement>('input').element.value).toBe('')
    expect(reader.get('mark').text()).toBe('请假需提前三天。')
    expect(reader.get('.document-text').element.textContent).toBe(doc.text)
  })

  it('cycles through matches in either direction and resets the position on a new search', async () => {
    const reader = openReader()
    const input = reader.get('input')
    await input.setValue('api')
    expect(reader.get('.count').text()).toBe('1 / 2')
    expect(reader.get('mark').text()).toBe('API')
    await reader.get('[aria-label="下一个匹配"]').trigger('click')
    expect(reader.get('.count').text()).toBe('2 / 2')
    expect(reader.get('mark').text()).toBe('api')
    await input.trigger('keydown', { key: 'Enter' })
    expect(reader.get('.count').text()).toBe('1 / 2')
    await reader.get('[aria-label="上一个匹配"]').trigger('click')
    expect(reader.get('.count').text()).toBe('2 / 2')
    await input.setValue('请假')
    expect(reader.get('.count').text()).toBe('1 / 1')
    await input.setValue('不存在')
    expect(reader.get('.count').text()).toBe('未找到')
    expect(reader.find('mark').exists()).toBe(false)
    expect(reader.get<HTMLButtonElement>('[aria-label="下一个匹配"]').element.disabled).toBe(true)
  })

  it('uses literal search terms and displays HTML as plain text', async () => {
    const reader = openReader()
    const text = '<img src=x onerror="alert(1)">\n[.*](a)+?\n<script>alert(2)</script>'
    await reader.setProps({ doc: { name: 'example.html', text } })
    await reader.get('input').setValue('[.*](a)+?')
    expect(reader.get('mark').text()).toBe('[.*](a)+?')
    expect(reader.find('.document-text img, .document-text script').exists()).toBe(false)
    expect(reader.get('.document-text').element.textContent).toBe(text)
  })

  it('emits a cite request and reflects the selection supplied by the parent', async () => {
    const reader = openReader()
    expect(reader.get('.cite').text()).toBe('引用此资料')
    await reader.get('.cite').trigger('click')
    expect(reader.emitted('cite')).toEqual([[]])
    await reader.setProps({ selected: true })
    expect(reader.get('.cite').text()).toBe('取消引用')
    expect(reader.get('.cite').attributes('aria-pressed')).toBe('true')
    await reader.get('.cite').trigger('click')
    expect(reader.emitted('cite')).toHaveLength(2)
  })

  it('keeps a missing excerpt readable and offers navigation only in read-only mode', async () => {
    const reader = openReader('旧文档中的片段')
    await reader.setProps({ canCite: false })
    expect(reader.get('footer').text()).toContain('原片段未在当前文档中找到')
    expect(reader.get('.document-text').element.textContent).toBe(doc.text)
    expect(reader.find('mark').exists()).toBe(false)
    await reader.get('footer button').trigger('click')
    expect(reader.emitted('cite')).toBeUndefined()
    expect(reader.emitted('back')).toHaveLength(1)
    await reader.get('[aria-label="关闭预览"]').trigger('click')
    expect(reader.emitted('close')).toHaveLength(1)
  })
})
