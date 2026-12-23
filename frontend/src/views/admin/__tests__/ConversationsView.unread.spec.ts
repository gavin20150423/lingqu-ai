import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { reactive } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import ConversationsView from '../ConversationsView.vue'

const route = reactive({ path: '/admin/conversations', query: { unread: '1' } })
const list = vi.fn()
const listMessages = vi.fn()
const markRead = vi.fn()
const inbox = {
  adminUnreadCount: 1,
  fetchUnreadCount: vi.fn(),
  refreshAfterAdminRead: vi.fn()
}
const thread = {
  id: 23, user_id: 5, subject: 'Account support', status: 'open', type: 'support',
  priority: 'normal', admin_unread: true, last_message_id: 82, last_message_at: '2026-12-01'
}
const newMessage = { id: 82, sender_type: 'user', content: 'new reply', created_at: '2026-12-01' }
vi.mock('@/api/admin', () => ({
  adminAPI: { conversations: {
    list: (...args: unknown[]) => list(...args),
    listMessages: (...args: unknown[]) => listMessages(...args),
    markRead: (...args: unknown[]) => markRead(...args)
  } }
}))
vi.mock('@/stores', () => ({
  useAppStore: () => ({ showError: vi.fn() }),
  useConversationNotificationStore: () => inbox
}))
vi.mock('vue-router', () => ({ useRoute: () => route, useRouter: () => ({ replace: vi.fn() }) }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<slot />' } }))
vi.mock('@/utils/format', () => ({ formatDateTime: () => '', formatRelativeTime: () => '' }))

function renderInbox() {
  return mount(ConversationsView, {
    global: { stubs: { Icon: true, Select: true, Pagination: true, BaseDialog: true, EmptyState: true } }
  })
}

enableAutoUnmount(afterEach)
beforeEach(() => {
  vi.useFakeTimers()
  vi.clearAllMocks()
  list.mockResolvedValue({ items: [thread], page: 1, total: 1, page_size: 20 })
  listMessages.mockResolvedValue({ items: [newMessage], total: 1 })
  markRead.mockResolvedValue({ ...thread, admin_unread: false, admin_last_read_message_id: 82 })
})
afterEach(() => {
  vi.restoreAllMocks()
  vi.useRealTimers()
})

describe('admin ticket inbox', () => {
  it('uses the unread link, acknowledges only fetched messages and keeps the reply draft while polling', async () => {
    const wrapper = renderInbox()
    await flushPromises()
    expect(list).toHaveBeenCalledWith(1, 20, expect.objectContaining({ unread_only: true }))
    expect(markRead).not.toHaveBeenCalled()
    await wrapper.get('button.group').trigger('click')
    await flushPromises()
    expect(markRead).toHaveBeenCalledWith(23, 82)
    expect(inbox.refreshAfterAdminRead).toHaveBeenCalledOnce()
    await wrapper.get('textarea').setValue('unsent reply')
    list.mockResolvedValue({ items: [], total: 0, page: 1, page_size: 20 })
    await vi.advanceTimersByTimeAsync(5000)
    expect(markRead).toHaveBeenCalledOnce()
    expect(wrapper.get('textarea').element.value).toBe('unsent reply')
  })

  it('never marks incoming messages as read while the tab is hidden', async () => {
    const wrapper = renderInbox()
    await flushPromises()
    const hidden = vi.spyOn(document, 'hidden', 'get').mockReturnValue(true)
    await wrapper.get('button.group').trigger('click')
    await flushPromises()
    await vi.advanceTimersByTimeAsync(10000)
    expect(markRead).not.toHaveBeenCalled()
    expect(listMessages).toHaveBeenCalledOnce()
    hidden.mockReturnValue(false)
    document.dispatchEvent(new Event('visibilitychange'))
    await flushPromises()
    expect(markRead).toHaveBeenCalledWith(23, 82)
  })
})
