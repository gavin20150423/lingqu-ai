import { enableAutoUnmount, mount, RouterLinkStub } from '@vue/test-utils'
import { nextTick, reactive, ref } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import AppSidebar from '../AppSidebar.vue'

const auth = reactive({ isAdmin: true, isSimpleMode: false, user: { id: 1 } })
const route = reactive({ path: '/admin/dashboard', query: { tab: '' } })
const mobile = ref(false)
const app = reactive({
  sidebarCollapsed: false, mobileOpen: false, sidebarScrollTop: 0,
  siteLogo: '', siteName: 'Console', siteVersion: 'v1',
  setSidebarCollapsed(value: boolean) { app.sidebarCollapsed = value },
  setMobileOpen(value: boolean) { app.mobileOpen = value },
})
const settings = reactive({
  customMenuItems: [{ visibility: 'admin', label: 'Cost report', id: 'cost', sort_order: 1 }],
  paymentEnabled: false, opsMonitoringEnabled: false, fetch: vi.fn(),
})
const push = vi.fn()
vi.mock('vue-router', () => ({
  useRoute: () => route,
  useRouter: () => ({ push }),
}))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@vueuse/core', () => ({ useMediaQuery: () => mobile }))
vi.mock('@/stores', () => ({
  useAppStore: () => app, useAuthStore: () => auth,
  useOnboardingStore: () => ({ isCurrentStep: () => false, isDriverActive: () => false }),
  useAdminSettingsStore: () => settings,
}))
vi.mock('@/composables/useBatchImageAccess', () => ({
  useBatchImageAccess: () => ({ canUseBatchImage: ref(false), refreshBatchImageAccess: vi.fn() }),
}))
vi.mock('@/utils/featureFlags', () => ({
  FeatureFlags: { channelMonitor: 'channelMonitor' },
  makeSidebarFlag: (flag: string) => () => flag !== 'channelMonitor',
}))
vi.mock('@/components/common/VersionBadge.vue', () => ({ default: { template: '<span />' } }))

function view(unread = ref(0)) {
  return mount(AppSidebar, {
    attachTo: document.body,
    props: { adminView: true },
    global: { provide: { adminTicketUnread: unread }, stubs: { RouterLink: RouterLinkStub, Icon: true } }
  })
}

enableAutoUnmount(afterEach)
beforeEach(() => {
  localStorage.clear()
  route.path = '/admin/dashboard'
  route.query.tab = ''
  auth.user.id = 1
  app.sidebarCollapsed = false
  app.mobileOpen = false
  mobile.value = false
  auth.isSimpleMode = false
  push.mockClear()
})

describe('admin navigation', () => {
  it('starts with just daily sections open and remembers changes separately for each administrator', async () => {
    const wrapper = view()
    const button = (section: string) => wrapper.get(`button[aria-controls="rail-${section}"]`)
    for (const section of ['overview', 'resources', 'users']) {
      expect(button(section).attributes('aria-expanded')).toBe('true')
    }
    for (const section of ['business', 'security', 'system', 'links']) {
      expect(button(section).attributes('aria-expanded')).toBe('false')
    }
    await button('business').trigger('click')
    await button('resources').trigger('click')
    auth.user.id = 2
    await nextTick()
    expect(wrapper.get('#rail-business').isVisible()).toBe(false)
    expect(wrapper.get('#rail-resources').isVisible()).toBe(true)
    auth.user.id = 1
    await nextTick()
    expect(wrapper.get('#rail-business').isVisible()).toBe(true)
    expect(wrapper.get('#rail-resources').isVisible()).toBe(false)
    wrapper.unmount()
    expect(view().get('#rail-business').isVisible()).toBe(true)
  })

  it('opens the current section during navigation without overriding preferences or leaking them into search', async () => {
    const wrapper = view()
    const search = wrapper.get('input[type=search]')
    expect(wrapper.get('#rail-security').isVisible()).toBe(false)
    await search.setValue('login-ips')
    expect(wrapper.get('#rail-security').isVisible()).toBe(true)
    expect(wrapper.find('.rail-caption button').exists()).toBe(false)
    await search.setValue('')
    expect(wrapper.get('#rail-security').isVisible()).toBe(false)
    route.path = '/admin/login-ips'
    await nextTick()
    expect(wrapper.get('#rail-security').isVisible()).toBe(true)
    await wrapper.get('button[aria-controls="rail-security"]').trigger('click')
    expect(wrapper.get('#rail-security').isVisible()).toBe(false)
    expect(wrapper.get('.rail-caption .has-current').isVisible()).toBe(true)
    route.path = '/admin/dashboard'
    await nextTick()
    expect(wrapper.get('#rail-security').isVisible()).toBe(false)
    app.sidebarCollapsed = true
    await nextTick()
    expect(wrapper.get('#rail-security').isVisible()).toBe(true)
    app.sidebarCollapsed = false
    await nextTick()
    expect(wrapper.get('#rail-security').isVisible()).toBe(false)
  })

  it('moves the ticket count to the section heading when users and support are folded', async () => {
    const unread = ref(0)
    const wrapper = view(unread)
    const button = wrapper.get('button[aria-controls="rail-users"]')
    await button.trigger('click')
    unread.value = 8
    await nextTick()
    expect(button.get('.rail-unread [aria-hidden]').text()).toBe('8')
    expect(wrapper.findAll('.rail-unread')).toHaveLength(1)
    await button.trigger('click')
    expect(wrapper.get('#rail-users .rail-unread').text()).toBe('8')
    expect(button.find('.rail-unread').exists()).toBe(false)
  })

  it('reveals a link pushed below the fold when permissions arrive late', async () => {
    const wrapper = view()
    await nextTick()
    const nav = wrapper.get('.sidebar-nav').element as HTMLElement
    const active = wrapper.get('.sidebar-link-active').element
    Object.defineProperty(nav, 'clientHeight', { value: 400 })
    vi.spyOn(nav, 'getBoundingClientRect').mockReturnValue(new DOMRect(0, 100, 210, 400))
    vi.spyOn(active, 'getBoundingClientRect').mockReturnValue(new DOMRect(0, 492, 210, 34))
    nav.scrollTop = 0
    try {
      settings.paymentEnabled = true
      await nextTick()
      expect(nav.scrollTop).toBeGreaterThanOrEqual(26)
    } finally {
      settings.paymentEnabled = false
      vi.restoreAllMocks()
    }
  })

  it('shows the live ticket badge even when collapsed and clears it on read', async () => {
    const unread = ref(2)
    const wrapper = view(unread)
    expect(wrapper.get('.rail-unread').text()).toBe('2')
    app.sidebarCollapsed = true
    unread.value = 127
    await nextTick()
    expect(wrapper.get('.rail-unread').text()).toBe('99+')
    unread.value = 0
    await nextTick()
    expect(wrapper.find('.rail-unread').exists()).toBe(false)
  })

  it('highlights only the task center when switching between upstream tabs', async () => {
    route.path = '/admin/upstreams'
    route.query.tab = 'tasks'
    const wrapper = view()
    expect(wrapper.findAll('.sidebar-link-active')).toHaveLength(1)
    expect(wrapper.get('.sidebar-link-active').text()).toContain('nav.pilotTasks')
    route.query.tab = 'diagnostics'
    await nextTick()
    expect(wrapper.get('.sidebar-link-active').text()).toContain('nav.pilotUpstreams')
    const search = wrapper.get('input[type=search]')
    await search.setValue('pilotTasks')
    await search.trigger('keydown.enter')
    expect(push).toHaveBeenLastCalledWith('/admin/upstreams?tab=tasks')
  })

  it('searches permitted subpages and configured links, respecting disabled features', async () => {
    const wrapper = view()
    const search = wrapper.get('input[type=search]')
    for (const term of ['orders', 'channels/monitor', 'ops']) {
      await search.setValue(term)
      await search.trigger('keydown.enter')
      expect(wrapper.findAll('.sidebar-nav .sidebar-link')).toHaveLength(0)
    }
    expect(push).not.toHaveBeenCalled()
    await search.setValue('channels/pricing')
    await search.trigger('keydown.enter')
    expect(push).toHaveBeenLastCalledWith('/admin/channels/pricing')
    await search.setValue('price-center')
    await search.trigger('keydown.enter')
    expect(push).toHaveBeenLastCalledWith('/admin/price-center')
    await search.setValue('Cost report')
    await search.trigger('keydown.enter')
    expect(push).toHaveBeenLastCalledWith('/custom/cost')
    auth.isSimpleMode = true
    await search.setValue('users')
    expect(wrapper.findAll('.sidebar-nav .sidebar-link')).toHaveLength(0)
    expect(wrapper.find('.rail-footer a').exists()).toBe(false)
  })

  it('keeps all authorized destinations directly accessible, including in the collapsed rail', async () => {
    app.sidebarCollapsed = true
    const wrapper = view()
    expect(wrapper.find('.sidebar-nav button[aria-expanded]').exists()).toBe(false)
    expect(wrapper.get('[aria-label="nav.channelPricing"]').attributes('title')).toBe('nav.channelPricing')
    expect(wrapper.get('#rail-resources [aria-label="nav.priceCenter"]').attributes('title')).toBe('nav.priceCenter')
    expect(wrapper.find('[aria-label="nav.adminMenu.loginIPs"]').exists()).toBe(true)
    app.sidebarCollapsed = false
    await nextTick()
    const search = wrapper.get('input[type=search]')
    await search.setValue('missing page')
    await search.trigger('keydown.esc')
    expect(wrapper.get('.sidebar-nav').text()).toContain('nav.channelPricing')
  })

  it('focuses menu search from the keyboard, including when the mobile drawer is closed', async () => {
    mobile.value = true
    app.sidebarCollapsed = true
    const wrapper = view()
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'k', ctrlKey: true }))
    await nextTick()
    await nextTick()
    expect(app.mobileOpen).toBe(true)
    expect(document.activeElement).toBe(wrapper.get('input[type=search]').element)
    await wrapper.get('input[type=search]').trigger('keydown.esc')
    expect(app.mobileOpen).toBe(false)
    expect(app.sidebarCollapsed).toBe(true)
  })
})
