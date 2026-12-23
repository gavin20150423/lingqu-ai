import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, mount, RouterLinkStub } from '@vue/test-utils'

import HomeView from '../HomeView.vue'

enableAutoUnmount(afterEach)

const { appStore, authStore } = vi.hoisted(() => ({
  appStore: {
    cachedPublicSettings: {} as Record<string, unknown>,
    siteName: 'Fallback site',
    siteLogo: '',
    docUrl: '',
    publicSettingsLoaded: true,
    fetchPublicSettings: vi.fn(),
  },
  authStore: {
    isAuthenticated: false,
    isAdmin: false,
    user: null as { email?: string } | null,
    checkAuth: vi.fn(),
  },
}))

vi.mock('@/stores', () => ({
  useAppStore: () => appStore,
  useAuthStore: () => authStore,
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => appStore,
}))

vi.mock('vue-i18n', async (importOriginal) => {
  const actual = await importOriginal<typeof import('vue-i18n')>()
  return {
    ...actual,
    useI18n: () => ({ t: (key: string) => key }),
  }
})

function mountHome(settings: Record<string, unknown> = {}, loginEntry = false) {
  appStore.cachedPublicSettings = {
    site_name: 'Test site',
    site_subtitle: 'Test subtitle',
    ...settings,
  }

  return mount(HomeView, {
    props: { loginEntry },
    global: {
      stubs: {
        teleport: true,
        LoginView: { props: ['redirect', 'loginEntry'], template: '<button class="login-test" :data-target="redirect" @click="$emit(\'close\')" />' },
        RegisterView: { props: ['redirect', 'registerEntry'], template: '<button class="register-test" :data-target="redirect" @click="$emit(\'switch\')" />' },
        RouterLink: RouterLinkStub,
        transition: { props: ['name', 'mode', 'appear'], template: '<slot />' },
        LocaleSwitcher: { template: '<div data-testid="locale-switcher" />' },
        Icon: { template: '<span data-testid="icon" />' },
        ModelOrbit: { props: ['running'], template: '<div data-testid="orbit" :data-running="running" />' },
      },
    },
  })
}

function compactDestination(wrapper: ReturnType<typeof mountHome>) {
  return wrapper.get('[data-testid="compact-home"]').findComponent(RouterLinkStub).props('to')
}

function modelPlazaDestination(wrapper: ReturnType<typeof mountHome>) {
  return wrapper
    .findAllComponents(RouterLinkStub)
    .find((link) => link.props('to') === '/model-plaza')
    ?.props('to')
}

describe('HomeView modes', () => {
  afterEach(() => {
    vi.useRealTimers()
    vi.restoreAllMocks()
  })
  beforeEach(() => {
    authStore.isAuthenticated = false
    authStore.isAdmin = false
    authStore.user = null
    authStore.checkAuth.mockClear()
    appStore.fetchPublicSettings.mockClear()
    localStorage.clear()
    vi.spyOn(window, 'matchMedia').mockReturnValue({ matches: false } as MediaQueryList)
  })

  it('rotates stories, pauses and honors a model selection until it is cleared', async () => {
    vi.useFakeTimers()
    const page = mountHome()
    const scene = () => page.get('.dots button[aria-current]').attributes('aria-label')
    await page.vm.$nextTick()
    const initial = scene()
    await page.get('.playback').trigger('click')
    expect(page.get('[data-testid="orbit"]').attributes('data-running')).toBe('false')
    await vi.advanceTimersByTimeAsync(8000)
    expect(scene()).toBe(initial)
    await page.get('.playback').trigger('click')
    await vi.advanceTimersByTimeAsync(6550)
    expect(scene()).not.toBe(initial)
    await page.get('.focus-model').trigger('click')
    await vi.advanceTimersByTimeAsync(8000)
    expect(page.get('h1').text()).toBe('Claude')
    await page.get('.actions button').trigger('click')
    expect(page.get('.dots button:nth-child(2)').attributes('aria-current')).toBe('true')
  })

  it('starts paused with reduced motion and allows manual changes', async () => {
    vi.mocked(window.matchMedia).mockReturnValue({ matches: true } as MediaQueryList)
    const page = mountHome()
    await page.get('.dots button:last-child').trigger('click')
    expect(page.get('[data-testid="orbit"]').attributes('data-running')).toBe('false')
    expect(page.get('.dots button:last-child').attributes('aria-current')).toBe('true')
    await page.get('.actions button').trigger('click')
    expect(page.get('.cinema').attributes('aria-hidden')).toBe('false')
  })

  it('uses configured docs and sends visitors through login to their chosen studio', () => {
    const page = mountHome({ doc_url: 'https://example.com/docs' })
    expect(page.find('header [data-testid="locale-switcher"]').exists()).toBe(false)
    expect(page.get('nav a[target="_blank"]').attributes('href')).toBe('https://example.com/docs')
    expect(page.get('.actions').getComponent(RouterLinkStub).props('to')).toBe('/login?redirect=/images')
    expect(page.get('nav').getComponent(RouterLinkStub).props('to')).toBe('/login')
  })

  it('opens sign-in in place, pauses the globe and preserves the chosen destination', async () => {
    const page = mountHome()
    await page.get('.dots button:nth-child(2)').trigger('click')
    await page.get('.actions .primary').trigger('click')
    expect(page.get('.login-test').attributes('data-target')).toBe('/videos')
    expect(page.get('[data-testid="orbit"]').attributes('data-running')).toBe('false')
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowDown' }))
    await page.get('.login-test').trigger('click')
    expect(page.find('.login-test').exists()).toBe(false)
    expect(page.get('[data-testid="orbit"]').attributes('data-running')).toBe('true')
    expect(page.get('.hero').attributes('aria-hidden')).toBe('false')
    expect(page.get('.dots button:nth-child(2)').attributes('aria-current')).toBe('true')
  })

  it('preserves the story and destination when switching to signup and back', async () => {
    const page = mountHome()
    await page.get('.actions .primary').trigger('click')
    page.getComponent('.login-test').vm.$emit('switch')
    await page.vm.$nextTick()
    expect(page.get('.register-test').attributes('data-target')).toBe('/images')
    expect(page.get('[data-testid="orbit"]').attributes('data-running')).toBe('false')
    await page.get('.register-test').trigger('click')
    expect(page.get('.login-test').attributes('data-target')).toBe('/images')
    await page.get('.login-test').trigger('click')
    expect(page.get('[data-testid="orbit"]').attributes('data-running')).toBe('true')
  })

  it('preserves the active artwork when login is opened from the header', async () => {
    const page = mountHome()
    await page.get('.mode').trigger('click')
    await page.get('.ticks button:nth-child(3)').trigger('click')
    await page.get('nav .login').trigger('click')
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
    await page.get('.login-test').trigger('click')
    expect(page.get('.cinema').attributes('aria-hidden')).toBe('false')
    expect(page.get('.counter span').text()).toBe('03')
  })

  it('displays the login dialog on a direct login visit with a custom home', () => {
    const page = mountHome({ home_content: '<p>Home</p>' }, true)
    expect(page.get('p').text()).toBe('Home')
    expect(page.find('.login-test').exists()).toBe(true)
  })

  it('honors custom branding and admin entry and sends members to the studio directly', () => {
    authStore.isAuthenticated = true
    authStore.isAdmin = true
    const page = mountHome({ site_logo: '/custom.svg' })
    expect(page.get('.brand img').attributes('src')).toBe('/custom.svg')
    expect(page.get('nav').getComponent(RouterLinkStub).props('to')).toBe('/admin/dashboard')
    expect(page.get('.actions').getComponent(RouterLinkStub).props('to')).toBe('/images')
  })

  it('consumes one vertical gesture per section and keeps the chosen artwork when reversing', async () => {
    const page = mountHome()
    const wheel = async (deltaY: number, timeStamp: number, ctrlKey = false) => {
      const event = new WheelEvent('wheel', { bubbles: true, cancelable: true, deltaY, ctrlKey })
      Object.defineProperty(event, 'timeStamp', { value: timeStamp })
      page.get('.lingqu-home').element.dispatchEvent(event)
      await page.vm.$nextTick()
      return event.defaultPrevented
    }
    const frame = () => page.get('.counter span').text()
    expect(await wheel(150, 0, true)).toBe(false)
    expect(page.get('.hero').attributes('aria-hidden')).toBe('false')
    expect(await wheel(110, 50)).toBe(true)
    for (let i = 1; i <= 9; i++) await wheel(55 - i * 4, 50 + i * 95)
    expect(frame()).toBe('01')
    expect(page.get('[data-testid="orbit"]').attributes('data-running')).toBe('false')
    await page.get('.ticks button:nth-child(3)').trigger('click')
    await wheel(120, 1200)
    expect(page.get('.studio').attributes('aria-hidden')).toBe('false')
    expect(page.get('.compare img').attributes('src')).toContain('crane.webp')
    await wheel(120, 1900)
    expect(page.get('.gateway').attributes('aria-hidden')).toBe('false')
    await wheel(120, 2600)
    expect(page.get('.lingqu-home').attributes('data-screen')).toBe('4')
    await wheel(-120, 3300)
    await wheel(-120, 4000)
    expect(page.get('.cinema').attributes('aria-hidden')).toBe('false')
    expect(frame()).toBe('03')
    await wheel(-120, 4700)
    expect(page.get('.hero').attributes('aria-hidden')).toBe('false')
    expect(page.get('[data-testid="orbit"]').attributes('data-running')).toBe('true')
  })

  it('uses left and right to cycle artwork while up and down move between sections', async () => {
    const page = mountHome()
    const current = () => page.get('.frame.current img').attributes('src')
    const key = async (key: string) => {
      window.dispatchEvent(new KeyboardEvent('keydown', { key }))
      await page.vm.$nextTick()
    }
    await page.get('.mode').trigger('click')
    expect(current()).toContain('tide.webp')
    await page.get('.frame.current + button').trigger('click')
    expect(current()).toContain('sun.webp')
    await page.get('.ticks button:last-child').trigger('click')
    await key('ArrowRight')
    expect(current()).toContain('tide.webp')
    await key('ArrowLeft')
    expect(current()).toContain('spire.webp')
    await key('PageDown')
    await key('ArrowLeft')
    expect(page.get('.compare img').attributes('src')).toContain('bloom.webp')
    await key('PageUp')
    expect(current()).toContain('bloom.webp')
    await key('Escape')
    expect(page.get('.cinema').attributes('aria-hidden')).toBe('true')
    await key('ArrowDown')
    expect(current()).toContain('bloom.webp')
    await page.get('.brand').trigger('click')
    expect(current()).toContain('tide.webp')
    expect(page.get('.hero').attributes('aria-hidden')).toBe('false')
  })

  it('supports direct navigation, per-section login and return without losing the preview', async () => {
    const page = mountHome({ api_base_url: 'https://gateway.example/' })
    const chapters = page.findAll('.chapters button')
    expect(chapters).toHaveLength(4)
    await chapters[2].trigger('click')
    await page.get('.film button:nth-child(4)').trigger('click')
    const range = page.get('.compare input')
    await range.setValue('71')
    await range.trigger('keydown', { key: 'ArrowLeft' })
    expect(page.get('.compare img').attributes('src')).toContain('bloom.webp')
    await page.get('.studio .cta').trigger('click')
    expect(page.get('.login-test').attributes('data-target')).toBe('/images')
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'PageDown' }))
    await page.get('.login-test').trigger('click')
    expect(chapters[2].attributes('aria-current')).toBe('page')
    expect((range.element as HTMLInputElement).value).toBe('71')
    await page.get('.mode').trigger('click')
    expect(chapters[3].attributes('aria-current')).toBe('page')
    expect(page.get('.endpoint').text()).toContain('https://gateway.example')
    await page.get('.providers button:nth-child(2)').trigger('click')
    expect(page.get('.identity h3').text()).toBe('Claude')
    await page.get('.gateway .cta').trigger('click')
    expect(page.get('.login-test').attributes('data-target')).toBe('/keys')
    await page.get('.login-test').trigger('click')
    expect(page.get('.identity h3').text()).toBe('Claude')
    await page.get('.mode').trigger('click')
    expect(chapters[0].attributes('aria-current')).toBe('page')
  })

  it('keeps vertical swipes separate from the artwork slider', async () => {
    const page = mountHome()
    await page.get('.chapters button:nth-child(3)').trigger('click')
    const panel = page.get('.compare').element
    vi.spyOn(panel, 'getBoundingClientRect').mockReturnValue({ width: 500, left: 0 } as DOMRect)
    const swipe = async (x: number, y: number) => {
      for (const type of ['pointerdown', 'pointermove', 'pointerup']) {
        const event = new MouseEvent(type, {
          bubbles: true, clientX: type === 'pointerdown' ? 200 : x, clientY: type === 'pointerdown' ? 200 : y
        })
        Object.defineProperties(event, { isPrimary: { value: true }, pointerId: { value: 1 } })
        panel.dispatchEvent(event)
      }
      await page.vm.$nextTick()
    }
    await swipe(400, 198)
    const input = page.get('.compare input').element as HTMLInputElement
    expect(input.value).toBe('80')
    expect(page.get('.lingqu-home').attributes('data-screen')).toBe('3')
    await swipe(205, 60)
    expect(input.value).toBe('80')
    expect(page.get('.lingqu-home').attributes('data-screen')).toBe('4')
  })

  it('opens the selected model on the API screen and links members directly to the tools', async () => {
    authStore.isAuthenticated = true
    const page = mountHome()
    await page.get('.focus-model.gemini').trigger('click')
    await page.get('.chapters button:last-child').trigger('click')
    expect(page.get('.identity h3').text()).toBe('Gemini')
    expect(page.get('.gateway').getComponent(RouterLinkStub).props('to')).toBe('/keys')
    await page.get('.chapters button:nth-child(3)').trigger('click')
    expect(page.get('.studio').getComponent(RouterLinkStub).props('to')).toBe('/images')
  })

  it('renders custom HTML ahead of compact mode', () => {
    const wrapper = mountHome({
      compact_home_enabled: true,
      home_content: '<section id="custom-home">Custom home</section>',
    })

    expect(wrapper.get('#custom-home').text()).toBe('Custom home')
    expect(wrapper.find('[data-testid="compact-home"]').exists()).toBe(false)
  })

  it('renders custom URL content ahead of compact mode', () => {
    const wrapper = mountHome({
      compact_home_enabled: true,
      home_content: ' https://example.com/home ',
    })

    expect(wrapper.get('iframe').attributes('src')).toBe('https://example.com/home')
    expect(wrapper.find('[data-testid="compact-home"]').exists()).toBe(false)
  })

  it('treats whitespace-only custom content as empty and selects compact mode', () => {
    const wrapper = mountHome({ compact_home_enabled: true, home_content: ' \n\t ' })

    expect(wrapper.get('[data-testid="compact-home"]').text()).toContain('Test site')
    expect(wrapper.find('header [data-testid="locale-switcher"]').exists()).toBe(false)
  })

  it.each([undefined, false])('selects the default home when compact mode is %s', (enabled) => {
    const settings = enabled === undefined ? {} : { compact_home_enabled: enabled }
    const wrapper = mountHome(settings)

    expect(wrapper.find('[data-testid="compact-home"]').exists()).toBe(false)
    expect(wrapper.find('.lingqu-home').exists()).toBe(true)
  })

  it('links unauthenticated visitors to login', () => {
    expect(compactDestination(mountHome({ compact_home_enabled: true }))).toBe('/login')
  })

  it('links authenticated users to their dashboard', () => {
    authStore.isAuthenticated = true

    expect(compactDestination(mountHome({ compact_home_enabled: true }))).toBe('/dashboard')
  })

  it('links administrators to the admin dashboard', () => {
    authStore.isAuthenticated = true
    authStore.isAdmin = true

    const wrapper = mountHome({ compact_home_enabled: true })
    expect(compactDestination(wrapper)).toBe('/admin/dashboard')
    expect(authStore.checkAuth).toHaveBeenCalledOnce()
    expect(appStore.fetchPublicSettings).not.toHaveBeenCalled()
  })

  it('shows the model plaza link to anonymous visitors when public access is enabled', () => {
    const wrapper = mountHome({
      compact_home_enabled: true,
      model_plaza_enabled: true,
      model_plaza_require_auth: false,
    })

    expect(modelPlazaDestination(wrapper)).toBe('/model-plaza')
  })

  it('hides the model plaza link from anonymous visitors when sign-in is required', () => {
    const wrapper = mountHome({
      compact_home_enabled: true,
      model_plaza_enabled: true,
      model_plaza_require_auth: true,
    })

    expect(modelPlazaDestination(wrapper)).toBeUndefined()
  })

  it('shows the model plaza link to authenticated visitors when sign-in is required', () => {
    authStore.isAuthenticated = true

    const wrapper = mountHome({
      compact_home_enabled: true,
      model_plaza_enabled: true,
      model_plaza_require_auth: true,
    })

    expect(modelPlazaDestination(wrapper)).toBe('/model-plaza')
  })

  it('shows the model plaza link in the default home header', () => {
    const wrapper = mountHome({
      model_plaza_enabled: true,
      model_plaza_require_auth: false,
    })

    expect(modelPlazaDestination(wrapper)).toBe('/model-plaza')
  })

  it('hides the model plaza link when the feature is disabled', () => {
    const wrapper = mountHome({
      compact_home_enabled: true,
      model_plaza_enabled: false,
      model_plaza_require_auth: false,
    })

    expect(modelPlazaDestination(wrapper)).toBeUndefined()
  })
})
