import { enableAutoUnmount, mount } from '@vue/test-utils'
import { nextTick, ref } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { UserAnnouncement } from '@/types'
import StudioAnnouncementBar from '../StudioAnnouncementBar.vue'

const reduced = ref(false)
vi.mock('@vueuse/core', () => ({ useMediaQuery: () => reduced }))

function item(id = 1, props: Partial<UserAnnouncement> = {}): UserAnnouncement {
  return {
    id, title: '公告 ' + id, content: '已上线', notify_mode: 'silent',
    created_at: '2026-01-01T10:00:00Z', updated_at: '2026-01-01T10:00:00Z', ...props
  }
}

const view = (items: UserAnnouncement[], userId = 3) => mount(StudioAnnouncementBar, {
  props: { items, userId, dialogOpen: false }
})

enableAutoUnmount(afterEach)
beforeEach(() => {
  sessionStorage.clear()
  reduced.value = false
  vi.useFakeTimers()
  vi.setSystemTime(new Date('2026-01-01T11:00:00Z'))
})
afterEach(() => {
  vi.useRealTimers()
  vi.restoreAllMocks()
})

describe('studio announcement bar', () => {
  it('does not reserve space for empty or expired items and retires an expiring item', async () => {
    const wrapper = view([])
    expect(wrapper.find('.studio-announcement').exists()).toBe(false)
    await wrapper.setProps({ items: [
      item(1, { ends_at: '2026-01-01T10:59:00Z' }),
      item(2, { ends_at: '2026-01-01T11:00:01Z' })
    ] })
    expect(wrapper.get('strong').text()).toBe('公告 2')
    await vi.advanceTimersByTimeAsync(1000)
    expect(wrapper.find('.studio-announcement').exists()).toBe(false)
  })

  it('shows a plain text preview and passes the intact notice to the existing detail dialog', async () => {
    const announcement = item(2, {
      content: '**新功能** [快速开始](/guide) <img src="x" onerror="alert(1)"><script>doNotRun()</script>'
    })
    const wrapper = view([announcement])
    expect(wrapper.get('.message').text()).toContain('新功能 快速开始')
    expect(wrapper.find('.message img, .message a, .message script').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('doNotRun')
    await wrapper.get('.message').trigger('click')
    await wrapper.get('.detail').trigger('click')
    expect(wrapper.emitted('open')).toEqual([[announcement], [announcement]])
  })

  it('keeps a single short notice static with only detail and close actions', async () => {
    const wrapper = view([item(1, { content: '公告 1' })])
    await nextTick()
    expect(wrapper.get('.tag').text()).toBe('公告')
    expect(wrapper.get('.copy').text()).toBe('公告 1')
    expect(wrapper.find('.scrolling').exists()).toBe(false)
    expect(wrapper.findAll('button')).toHaveLength(2)
    expect(wrapper.get('.message').attributes('aria-haspopup')).toBe('dialog')
  })

  it('dismisses the visible batch for this user and tab, without altering read status', async () => {
    const items = [item(1), item(2)]
    const wrapper = view(items)
    await wrapper.get('[aria-label="暂时关闭公告栏"]').trigger('click')
    expect(wrapper.emitted('open')).toBeUndefined()
    expect(items.every(a => !a.read_at)).toBe(true)
    expect(wrapper.find('.studio-announcement').exists()).toBe(false)
    wrapper.unmount()
    const restored = view(items)
    expect(restored.find('.studio-announcement').exists()).toBe(false)
    expect(view(items, 4).get('strong').text()).toBe('公告 1')
    await restored.setProps({ items: [...items, item(3)] })
    expect(restored.get('strong').text()).toBe('公告 3')
    await restored.setProps({ items: [item(2, { updated_at: '2026-01-01T12:00:00Z' })] })
    expect(restored.get('strong').text()).toBe('公告 2')
  })

  it('deduplicates and cycles short notices unless paused or a detail is open', async () => {
    const wrapper = view([item(), item(), item(2)])
    expect(wrapper.get('.position').text()).toBe('1/2')
    await vi.advanceTimersByTimeAsync(8000)
    expect(wrapper.get('strong').text()).toBe('公告 2')
    await wrapper.get('[aria-label="暂停播放公告"]').trigger('click')
    await vi.advanceTimersByTimeAsync(8000)
    expect(wrapper.get('strong').text()).toBe('公告 2')
    await wrapper.get('.next').trigger('click')
    expect(wrapper.get('strong').text()).toBe('公告 1')
    await wrapper.setProps({ dialogOpen: true })
    await wrapper.get('[aria-label="继续播放公告"]').trigger('click')
    await vi.advanceTimersByTimeAsync(8000)
    expect(wrapper.get('strong').text()).toBe('公告 1')
  })

  it('wraps both ways with buttons or arrow keys and opens the selected notice', async () => {
    const items = [item(), item(2), item(3)]
    const wrapper = view(items)
    await wrapper.get('[aria-label="上一条公告"]').trigger('click')
    expect(wrapper.get('.position').text()).toBe('3/3')
    await wrapper.get('[aria-label="下一条公告"]').trigger('click')
    expect(wrapper.get('.position').text()).toBe('1/3')
    await wrapper.get('.message').trigger('keydown', { key: 'ArrowLeft' })
    expect(wrapper.get('strong').text()).toBe('公告 3')
    await wrapper.get('.detail').trigger('click')
    expect(wrapper.emitted('open')).toEqual([[items[2]]])
    await wrapper.get('.message').trigger('keydown', { key: 'ArrowRight' })
    expect(wrapper.get('strong').text()).toBe('公告 1')
  })

  it('only scrolls overflowing text and waits for a full pass before changing', async () => {
    const wrapper = view([item(), item(2)])
    await nextTick()
    expect(wrapper.find('.scrolling').exists()).toBe(false)
    const width = vi.spyOn(HTMLElement.prototype, 'offsetWidth', 'get').mockReturnValue(540)
    vi.spyOn(Element.prototype, 'clientWidth', 'get').mockReturnValue(300)
    window.dispatchEvent(new Event('resize'))
    await nextTick()
    expect(wrapper.get('.scrolling').findAll('.copy')).toHaveLength(2)
    await vi.advanceTimersByTimeAsync(8000)
    expect(wrapper.get('strong').text()).toBe('公告 1')
    await wrapper.get('[aria-label="暂停播放公告"]').trigger('click')
    expect(wrapper.get('.scrolling').classes()).toContain('paused')
    await wrapper.get('.scrolling').trigger('animationiteration')
    expect(wrapper.get('strong').text()).toBe('公告 1')
    await wrapper.get('[aria-label="继续播放公告"]').trigger('click')
    await wrapper.get('.scrolling').trigger('animationiteration')
    expect(wrapper.get('strong').text()).toBe('公告 2')
    width.mockReturnValue(210)
    window.dispatchEvent(new Event('resize'))
    await nextTick()
    expect(wrapper.find('.scrolling').exists()).toBe(false)
  })

  it('starts rotating after a second notice appears and resets to the latest batch', async () => {
    const first = item(1)
    const wrapper = view([first])
    await wrapper.setProps({ items: [first, item(2)] })
    await vi.advanceTimersByTimeAsync(8000)
    expect(wrapper.get('strong').text()).toBe('公告 2')
    await wrapper.setProps({ items: [item(3), first, item(2)] })
    expect(wrapper.get('strong').text()).toBe('公告 3')
  })

  it('allows manual navigation without motion for reduced-motion users', async () => {
    reduced.value = true
    vi.spyOn(HTMLElement.prototype, 'offsetWidth', 'get').mockReturnValue(540)
    const wrapper = view([item(), item(2)])
    await vi.advanceTimersByTimeAsync(9000)
    expect(wrapper.find('.scrolling').exists()).toBe(false)
    expect(wrapper.find('[aria-label="暂停播放公告"]').exists()).toBe(false)
    expect(wrapper.get('strong').text()).toBe('公告 1')
    await wrapper.get('.next').trigger('click')
    expect(wrapper.get('strong').text()).toBe('公告 2')
  })
})
