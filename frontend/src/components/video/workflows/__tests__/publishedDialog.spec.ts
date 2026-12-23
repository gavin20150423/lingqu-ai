import { afterAll, beforeAll, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import PublishedDialog from '../PublishedDialog.vue'
import { published, type PublishedExample } from '../published'

// jsdom 24 provides the dialog element but not its modal methods.
const dialog = HTMLDialogElement.prototype
const missing = (['showModal', 'close'] as const).filter(name => !dialog[name])
beforeAll(() => {
  for (const name of missing) dialog[name] = vi.fn()
})
afterAll(() => {
  for (const name of missing) Reflect.deleteProperty(dialog, name)
})

function open(item: PublishedExample) {
  return mount(PublishedDialog, {
    props: { item },
    global: { stubs: { Teleport: true, PublishedFilm: true } },
  })
}

describe('published video details', () => {
  it('omits the empty material row and keeps the workflow and remix actions', async () => {
    const item = published.find(row => row.sourceKind === 'thinni')!
    const wrapper = open(item)
    expect(wrapper.get('footer p').text()).toBe(item.category)
    expect(wrapper.find('.inputs').exists()).toBe(false)
    expect(wrapper.find('a').exists()).toBe(false)
    const actions = wrapper.findAll('footer button')
    expect(actions.map(button => button.text())).toEqual(['查看工作流', '做同款'])
    await actions[0].trigger('click')
    await actions[1].trigger('click')
    expect(wrapper.emitted('open')).toHaveLength(1)
    expect(wrapper.emitted('remix')).toHaveLength(1)
    wrapper.unmount()
  })

  it('links only the attached files and clears them when switching to a text-only example', async () => {
    const item = published.find(row => row.inputs.length > 1)!
    const wrapper = open(item)
    expect(wrapper.get('footer p').text()).toBe(`${item.category} · ${item.inputs.length} 份输入素材`)
    expect(wrapper.findAll('a').map(link => link.attributes('href'))).toEqual(item.inputs.map(file => file.url))
    const text = published.find(row => row.remix.mode === 't2v' && !row.inputs.length)!
    await wrapper.setProps({ item: text })
    expect(wrapper.get('footer p').text()).toBe(`${text.category} · 文本输入`)
    expect(wrapper.find('.inputs').exists()).toBe(false)
    wrapper.unmount()
  })
})
