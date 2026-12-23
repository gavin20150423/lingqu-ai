import { mount, RouterLinkStub } from '@vue/test-utils'
import { reactive, ref, nextTick } from 'vue'
import { describe, expect, it, vi } from 'vitest'
import { isUserMenuVisible, orderedUserMenu, resolveConfiguredNav } from '@/constants/userMenu'
import UserWorkspaceLayout from '../UserWorkspaceLayout.vue'

const route = reactive({ path: '/billing', meta: {}, query: { order_type: 'subscription' } })
const mobile = ref(false)
const auth = { user: { id: 1, email: 'me@example.test', balance: 10 }, isAdmin: false, refreshUser: vi.fn().mockResolvedValue(undefined) }
const app = reactive({
  publicSettingsLoaded: true,
  cachedPublicSettings: {
    mcp_enabled: false,
    user_menu_config: {
      order: ['chat', 'dashboard', 'model-center'],
      visibility: { dashboard: false, billing: false, keys: false, videos: false, images: false, monitor: false, 'subscription-plans': false }
    }
  }
})
vi.mock('vue-router', () => ({ useRoute: () => route, useRouter: () => ({}) }))
vi.mock('@/stores', () => ({ useAuthStore: () => auth, useAnnouncementStore: () => ({ announcements: [] }) }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => auth }))
vi.mock('@/stores/app', () => ({ useAppStore: () => app }))
vi.mock('@vueuse/core', () => ({ useMediaQuery: () => mobile }))

describe('configured user workspace menus', () => {
  it('keeps saved positions, ignores stale and duplicate keys and inserts missing sibling pages', () => {
    expect(orderedUserMenu(['subscription-plans', 'videos', 'videos', 'account-share', 'dashboard', 'purchase'])
      .slice(0, 6).map(i => i.id))
      .toEqual(['subscription-plans', 'videos', 'media-library', 'dashboard', 'model-center', 'purchase'])
    expect(orderedUserMenu(['purchase', 'chat']).slice(0, 3).map(i => i.id)).toEqual(['purchase', 'subscription-plans', 'chat'])
    expect(orderedUserMenu(['account-share'])).toEqual(orderedUserMenu())
  })

  it('respects old hidden creative menus and explicit library settings in the editor and sidebar', () => {
    const visibility = { 'account-share': false, images: false, videos: false }
    const ids = (overrides: Record<string, boolean>) => resolveConfiguredNav({
      user_menu_config: { visibility: { ...visibility, ...overrides }, order: [] }
    }).map(i => i.id)
    expect(isUserMenuVisible(visibility, 'media-library')).toBe(false)
    expect(ids({}).filter(id => ['account-share', 'images', 'videos', 'media-library'].includes(id))).toEqual([])
    expect(ids({ images: true })).toContain('media-library')
    expect(ids({ 'media-library': true })).toContain('media-library')
    expect(ids({ videos: true, 'media-library': false })).not.toContain('media-library')
  })

  it('does not reveal links to disabled features through explicit menu preferences', () => {
    const settings = {
      user_menu_config: { visibility: { monitor: true, purchase: true, 'subscription-plans': true }, order: [] },
      payment_enabled: false,
      channel_monitor_enabled: false
    }
    const ids = resolveConfiguredNav(settings).map(i => i.id)
    expect(ids).not.toContain('monitor')
    expect(ids).not.toContain('purchase')
    expect(ids).not.toContain('subscription-plans')
    expect(ids).toContain('subscriptions')
    expect(resolveConfiguredNav({ ...settings, subscription_enabled: false }).some(i => i.id === 'subscriptions')).toBe(false)
    expect(resolveConfiguredNav({ ...settings, payment_enabled: true }).some(i => i.id === 'subscription-plans')).toBe(true)
  })

  it('keeps affiliate opt-in and sorts only publicly configured custom pages', () => {
    const page = { label: 'Help', url: 'https://example.test/', visibility: 'user' as const, icon_svg: '' }
    const links = resolveConfiguredNav({ affiliate_enabled: true, custom_menu_items: [
      { ...page, id: 'second', sort_order: 2 }, { ...page, id: 'first', sort_order: 1 },
      { ...page, id: 'admin', sort_order: 0, visibility: 'admin' }
    ] }).map(i => i.path)
    expect(links).toContain('/affiliate')
    expect(links.filter(path => path.startsWith('/custom/'))).toEqual(['/custom/first', '/custom/second'])
    expect(resolveConfiguredNav().some(i => i.id === 'affiliate')).toBe(false)
    expect(resolveConfiguredNav({ affiliate_enabled: true, user_menu_config: { visibility: { affiliate: false }, order: [] } })
      .some(i => i.id === 'affiliate')).toBe(false)
  })

  it('applies the same configuration to the rail, mobile drawer, finder and header', async () => {
    const wrapper = mount(UserWorkspaceLayout, {
      global: { stubs: { RouterLink: RouterLinkStub, Icon: true, ThemeButton: true, StudioAnnouncementBar: true } }
    })
    try {
      const targets = () => wrapper.findAllComponents(RouterLinkStub).map(link => link.props('to'))
      const hidden = ['/dashboard', '/billing', '/orders', '/redeem', '/keys', '/keys?create=1', '/images', '/batch-image',
        '/videos', '/videos/history', '/docs/video-api', '/media-library', '/monitor', '/available-channels', '/settings/mcp']
      expect(wrapper.get('nav[aria-label="工作台导航"]').findAll('a').slice(0, 2).map(a => a.text())).toEqual(['智能体', '模型中心'])
      expect(wrapper.get('nav[aria-label="搜索结果"]').text()).toContain('智能体')
      expect(wrapper.find('.studio-sub').exists()).toBe(false)
      expect(wrapper.get('.studio-wallet').element.tagName).toBe('SPAN')
      await wrapper.get('.studio-account').trigger('click')
      expect(targets()).toContain('/profile')
      expect(targets().filter(to => hidden.includes(String(to)))).toEqual([])
      route.path = '/available-channels'
      mobile.value = true
      await nextTick()
      await wrapper.get('.studio-header button').trigger('click')
      expect(wrapper.get('.studio-shell').classes()).toContain('expanded')
      expect(wrapper.find('.studio-back').exists()).toBe(false)
      expect(targets().filter(to => hidden.includes(String(to)))).toEqual([])
      route.path = '/payment/result'
      await nextTick()
      expect(wrapper.find('.studio-back').exists()).toBe(false)
      Object.assign(app.cachedPublicSettings.user_menu_config.visibility, { videos: true, billing: true, 'subscription-plans': true })
      await nextTick()
      expect(wrapper.get('.studio-back').text()).toContain('订阅套餐')
      expect(targets()).toEqual(expect.arrayContaining(['/billing', '/orders', '/videos', '/media-library', '/videos/history', '/docs/video-api']))
    } finally {
      wrapper.unmount()
    }
  })
})
