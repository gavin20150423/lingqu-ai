import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import LoginView from '@/views/auth/LoginView.vue'

enableAutoUnmount(afterEach)

const { getPublicSettingsMock, pushMock, replaceMock, loginMock } = vi.hoisted(() => ({
  getPublicSettingsMock: vi.fn(),
  loginMock: vi.fn(),
  replaceMock: vi.fn(),
  pushMock: vi.fn()
}))

const publicSettings = {
  registration_enabled: true,
  turnstile_enabled: false,
  turnstile_site_key: '',
  tencent_captcha_enabled: false,
  tencent_captcha_app_id: '',
  aliyun_captcha_enabled: false,
  aliyun_captcha_scene_id: '',
  aliyun_captcha_prefix: '',
  linuxdo_oauth_enabled: false,
  dingtalk_oauth_enabled: false,
  wechat_oauth_enabled: false,
  backend_mode_enabled: false,
  oidc_oauth_enabled: false,
  oidc_oauth_provider_name: 'OIDC',
  github_oauth_enabled: false,
  google_oauth_enabled: false,
  password_reset_enabled: false,
  passkey_enabled: false,
  login_agreement_enabled: false,
  login_agreement_documents: []
}

vi.mock('vue-router', () => ({
  useRouter: () => ({
    push: pushMock,
    replace: replaceMock,
    currentRoute: { value: { query: {} } }
  })
}))

vi.mock('vue-i18n', () => ({
  createI18n: () => ({
    global: {
      t: (key: string) => key
    }
  }),
  useI18n: () => ({
    t: (key: string) => key
  })
}))

vi.mock('@/stores', () => ({
  useAuthStore: () => ({
    login: loginMock,
    loginWithPasskey: vi.fn(),
    login2FA: vi.fn()
  }),
  useAppStore: () => ({
    showError: vi.fn(),
    showSuccess: vi.fn(),
    showWarning: vi.fn()
  })
}))

vi.mock('@/api/auth', () => ({
  buildOAuthLoginStartURL: vi.fn(),
  getPublicSettings: (...args: unknown[]) => getPublicSettingsMock(...args),
  isTotp2FARequired: vi.fn(() => false),
  isWeChatWebOAuthEnabled: vi.fn(() => false),
  startOAuthLogin: vi.fn()
}))

function mountLogin(props: { loginEntry?: boolean, redirect?: string } = {}) {
  return mount(LoginView, {
    props,
    global: {
      stubs: {
        DingTalkOAuthSection: true,
        EmailOAuthButtons: true,
        Icon: true,
        LinuxDoOAuthSection: true,
        OidcOAuthSection: true,
        RouterLink: { template: '<a><slot /></a>' },
        TotpLoginModal: true,
        TurnstileWidget: true,
        WechatOAuthSection: true,
        transition: false
      }
    }
  })
}

describe('Homepage login dialog', () => {
  beforeEach(() => {
    getPublicSettingsMock.mockReset()
    pushMock.mockReset()
    replaceMock.mockReset()
    loginMock.mockReset()
    localStorage.removeItem('sub2api_login_agreement_consent')
    getPublicSettingsMock.mockResolvedValue(publicSettings)
  })

  it('honors a previous signup consent and prompts again only for a new revision', async () => {
    const key = 'sub2api_login_agreement_consent'
    localStorage.setItem(key, JSON.stringify({ revision: 'v1', accepted_at: '2026-01-01' }))
    const settings = {
      ...publicSettings,
      login_agreement_enabled: true,
      login_agreement_mode: 'modal',
      login_agreement_revision: 'v1',
      login_agreement_documents: [{ id: 'terms', title: 'Terms' }]
    }
    getPublicSettingsMock.mockResolvedValueOnce(settings)
    const original = mountLogin()
    await flushPromises()
    expect(original.get('#email').attributes('disabled')).toBeUndefined()
    expect(document.querySelector('.agreement-panel')).toBeNull()
    original.unmount()
    getPublicSettingsMock.mockResolvedValueOnce({ ...settings, login_agreement_revision: 'v2' })
    const wrapper = mountLogin()
    await flushPromises()
    expect(wrapper.get('#email').attributes('disabled')).toBeDefined()
    document.querySelector<HTMLButtonElement>('.agreement-actions button')!.click()
    await flushPromises()
    expect(localStorage.getItem(key)).toBeNull()
    expect(wrapper.get('[type="submit"]').attributes('disabled')).toBeDefined()
    await wrapper.get('.agreement-notice button').trigger('click')
    await flushPromises()
    document.querySelector<HTMLButtonElement>('.agreement-actions .agree')!.click()
    await flushPromises()
    expect(JSON.parse(localStorage.getItem(key)!).revision).toBe('v2')
    expect(wrapper.get('#email').attributes('disabled')).toBeUndefined()
  })

  it('keeps the form closed if settings or required terms are missing and provides a retry', async () => {
    getPublicSettingsMock.mockRejectedValueOnce(new Error('offline'))
    getPublicSettingsMock.mockResolvedValueOnce({ ...publicSettings, login_agreement_enabled: true })
    const wrapper = mountLogin()
    await flushPromises()
    for (let attempt = 0; attempt < 2; attempt++) {
      expect(wrapper.find('form').exists()).toBe(false)
      await wrapper.get('.settings-error button').trigger('click')
      await flushPromises()
    }
    expect(wrapper.get('#email').attributes('disabled')).toBeUndefined()
  })

  it('keeps errors in the dialog and retries the original action', async () => {
    loginMock.mockRejectedValueOnce(new Error('Try again')).mockResolvedValueOnce({})
    const wrapper = mountLogin({ redirect: '/images' })
    await flushPromises()
    expect(wrapper.get('[role="dialog"]').attributes('aria-modal')).toBe('true')
    await wrapper.get('#email').setValue('preview@example.test')
    await wrapper.get('#password').setValue('test-password')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toBeTruthy()
    expect(pushMock).not.toHaveBeenCalled()
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(pushMock).toHaveBeenCalledWith('/images')
  })

  it('closes in place, but replaces a direct login URL with the home URL', async () => {
    const wrapper = mountLogin()
    await wrapper.get('.signin-close').trigger('click')
    expect(wrapper.emitted('close')).toHaveLength(1)
    expect(replaceMock).not.toHaveBeenCalled()
    await wrapper.setProps({ loginEntry: true })
    await wrapper.get('.signin-overlay').trigger('click')
    expect(replaceMock).toHaveBeenCalledWith('/home')
  })

  it('shows the registration entry when registration is enabled', async () => {
    const wrapper = mountLogin()
    await flushPromises()

    expect(wrapper.text()).toContain('auth.signUp')
  })

  it('hides the registration entry when registration is disabled', async () => {
    getPublicSettingsMock.mockResolvedValueOnce({
      ...publicSettings,
      registration_enabled: false
    })

    const wrapper = mountLogin()
    await flushPromises()

    expect(wrapper.text()).not.toContain('auth.signUp')
  })
})
