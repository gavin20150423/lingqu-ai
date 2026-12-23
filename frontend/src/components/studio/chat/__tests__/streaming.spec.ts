import { mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import ChatMarkdown from '../ChatMarkdown.vue'
import { createReplyStream } from '../replyStream'

afterEach(() => {
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

describe('rendering streamed messages', () => {
  it('shows the first text immediately, batches a burst, and flushes before stopping', () => {
    const render = vi.fn()
    const schedule = vi.fn(() => 10)
    const cancel = vi.fn()
    vi.stubGlobal('requestAnimationFrame', schedule)
    vi.stubGlobal('cancelAnimationFrame', cancel)
    vi.spyOn(performance, 'now').mockReturnValue(125)
    const stream = createReplyStream(25, render)
    stream.append(' ')
    expect(stream.firstTextMs).toBeUndefined()
    stream.append('一')
    expect(stream.firstTextMs).toBe(100)
    expect(render.mock.calls).toEqual([[' 一']])
    stream.append('二')
    stream.append('三')
    expect(schedule).toHaveBeenCalledTimes(1)
    expect(render).toHaveBeenCalledTimes(1)
    stream.finish()
    stream.finish()
    expect(cancel).toHaveBeenCalledWith(10)
    expect(render.mock.calls).toEqual([[' 一'],['二三']])
  })

  it('renders Markdown as it arrives, sanitizing partial markup and restricting links', async () => {
    const panel = mount(ChatMarkdown, { props:{ content:'## 标题\n\n- **第一条**', streaming:true } })
    expect(panel.get('h2').text()).toBe('标题')
    expect(panel.get('li strong').text()).toBe('第一条')
    expect(panel.get('.markdown').classes()).toContain('streaming')
    const content = '<img src=x onerror="alert(0)">\n\n[来源](https://example.org/)\n\n~~~js\nconst x = 1'
    await panel.setProps({content})
    expect(panel.find('img').exists()).toBe(false)
    expect(panel.find('a').exists()).toBe(false)
    expect(panel.get('pre code').text()).toContain('const x = 1')
    await panel.setProps({ streaming:false, sources:[{url:'https://example.org/',title:'来源',snippet:''}] })
    expect(panel.get('a').attributes('rel')).toBe('noopener noreferrer')
    expect(panel.get('.markdown').classes()).not.toContain('streaming')
  })
})
