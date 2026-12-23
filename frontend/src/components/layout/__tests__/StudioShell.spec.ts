import { mount, RouterLinkStub } from '@vue/test-utils'
import { nextTick, reactive, ref } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import StudioShell from '../StudioShell.vue'
import { initAppearance } from '@/composables/useAppearance'

const route = reactive({ path: '/chat' })
const auth = reactive({ user: { id: 1, email: 'user@example.test' }, isAdmin: false, isAuthenticated: true })
const fetchAnnouncements = vi.fn()
const mobile = ref(false)
vi.mock('vue-router', () => ({ useRoute: () => route, useRouter: () => ({}) }))
vi.mock('@/stores', () => ({ useAuthStore: () => auth, useAnnouncementStore: () => ({ announcements: [], fetchAnnouncements }) }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({}) }))
vi.mock('@vueuse/core', () => ({ useMediaQuery: () => mobile }))

function view() {
  return mount(StudioShell, {
    props: { items: [], title: '智能体', siteName: '灵渠AI', siteLogo: '/logo.svg', parent: null },
    global: { stubs: { RouterLink: RouterLinkStub, Icon: true } }
  })
}

describe('studio sidebar', () => {
  beforeEach(() => {
    localStorage.clear()
    auth.user.id = 1
    route.path = '/chat'
    mobile.value = false
  })
  afterEach(() => {
    vi.restoreAllMocks()
    vi.useRealTimers()
  })

  it('does not force dark mode when reentering a creative page', async () => {
    const dispose = initAppearance()
    const shell = view()
    await shell.get('header .theme-button').trigger('click')
    expect(localStorage.getItem('lingqu:appearance')).toBe('light')
    shell.unmount()
    route.path = '/images'
    const next = view()
    expect(document.documentElement.classList.contains('dark')).toBe(false)
    expect(next.get('header .theme-button').attributes('aria-label')).toBe('切换到深色模式')
    await next.get('header .theme-button').trigger('click')
    expect(localStorage.getItem('lingqu:appearance')).toBe('dark')
    next.unmount()
    dispose()
    document.documentElement.classList.remove('dark')
  })

  it('checks for new announcements only while the workspace is visible and mounted', async () => {
    vi.useFakeTimers()
    const hidden = vi.spyOn(document, 'hidden', 'get').mockReturnValue(true)
    const wrapper = view()
    await vi.advanceTimersByTimeAsync(120_000)
    expect(fetchAnnouncements).not.toHaveBeenCalled()
    hidden.mockReturnValue(false)
    await vi.advanceTimersByTimeAsync(60_000)
    expect(fetchAnnouncements).toHaveBeenCalledTimes(1)
    wrapper.unmount()
    await vi.advanceTimersByTimeAsync(120_000)
    expect(fetchAnnouncements).toHaveBeenCalledTimes(1)
  })

  it('starts compact and remembers either desktop toggle across creation pages and remounts', async () => {
    const shell = view()
    expect(shell.classes()).toContain('compact')
    const rail = shell.get('.studio-rail-toggle')
    expect(rail.text()).toBe('展开')
    await rail.trigger('click')
    expect(shell.classes()).not.toContain('compact')
    expect(rail.text()).toBe('收起')
    shell.unmount()
    for (const path of ['/images', '/videos', '/videos/history', '/docs/video-api']) {
      route.path = path
      const next = view()
      expect(next.get('.studio-header button').attributes('aria-expanded')).toBe('true')
      next.unmount()
    }
    const next = view()
    await next.get('.studio-header button').trigger('click')
    expect(next.get('.studio-rail-toggle').attributes('aria-expanded')).toBe('false')
    next.unmount()
    route.path = '/chat'
    const again = view()
    expect(again.classes()).toContain('compact')
    again.unmount()
  })

  it('keeps preferences separate by user and leaves the dashboard expanded', async () => {
    const shell = view()
    await shell.get('.studio-rail-toggle').trigger('click')
    auth.user.id = 2
    await nextTick()
    expect(shell.classes()).toContain('compact')
    route.path = '/dashboard'
    await nextTick()
    expect(shell.classes()).not.toContain('compact')
    route.path = '/images'
    auth.user.id = 1
    await nextTick()
    expect(shell.classes()).not.toContain('compact')
    shell.unmount()
  })

  it('keeps the mobile drawer independent and removes the scrim on resize', async () => {
    const shell = view()
    await shell.get('.studio-rail-toggle').trigger('click')
    mobile.value = true
    await nextTick()
    const header = shell.get('.studio-header button')
    expect(header.attributes('aria-expanded')).toBe('false')
    await header.trigger('click')
    expect(shell.find('.studio-scrim').exists()).toBe(true)
    await shell.get('.studio-rail-toggle').trigger('click')
    expect(shell.find('.studio-scrim').exists()).toBe(false)
    await header.trigger('click')
    mobile.value = false
    await nextTick()
    expect(shell.find('.studio-scrim').exists()).toBe(false)
    expect(shell.classes()).not.toContain('compact')
    shell.unmount()
  })
})
