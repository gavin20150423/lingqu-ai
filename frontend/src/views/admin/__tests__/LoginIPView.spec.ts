import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { ref } from 'vue'
import LoginIPView from '../LoginIPView.vue'
import type { IPEntry, LoginIPPage, LoginIPStatus } from '@/api/admin/loginIPs'

const { get, post, success } = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), success: vi.fn() }))
vi.mock('@/api/client', () => ({ apiClient: { get, post } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: success }) }))
vi.mock('@/i18n', () => ({ getLocale: () => 'zh-CN' }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ locale: ref('zh'), t: (key: string) => key }) }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<div><slot /></div>' } }))
vi.mock('@/components/auth/TotpStepUpDialog.vue', () => ({
  default: {
    props: ['controller'],
    template: '<button v-if="controller.visible.value" class="verify" @click="controller.onVerified()">Verify</button>'
  }
}))
vi.mock('@/composables/usePersistedPageSize', () => ({ getPersistedPageSize: () => 20 }))

const ip = '203.0.113.7'
const client = '192.0.2.9'
function entry(status: LoginIPStatus): IPEntry {
  return {
    ip, status, reason: '密码错误达到阈值', source: 'automatic', failures: 10,
    blocked_at: '2026-12-17T13:40:00Z',
    updated_at: '2026-12-18T14:10:00Z',
    operator_id: status === 'blocked' ? null : 42,
    note: status === 'blocked' ? '' : '已核实'
  }
}
function listing(status: LoginIPStatus = 'blocked', changes: Partial<LoginIPPage> = {}) {
  return {
    data: {
      items: [entry(status)], total: 48, page: 1, page_size: 20,
      counts: { blocked: 48, allowed: 2, released: 3 },
      threshold: 10, window_minutes: 10, client_ip: client, auto_protected: true, ...changes
    } satisfies LoginIPPage
  }
}
async function render() {
  const view = mount(LoginIPView, {
    global: {
      stubs: {
        teleport: true,
        transition: true,
        Pagination: {
          template: '<button class="next" @click="$emit(\'update:page\', 2)">Next</button>'
        }
      }
    }
  })
  await flushPromises()
  return view
}

enableAutoUnmount(afterEach)
beforeEach(() => {
  get.mockReset().mockImplementation((_path, { params }) => Promise.resolve(listing(params.status)))
  post.mockReset()
  success.mockClear()
})

describe('admin login IP management', () => {
  it('displays actual protection settings, source, failures, reason and proxy guidance', async () => {
    get.mockResolvedValueOnce(listing('blocked', { threshold: 12, window_minutes: 8, auto_protected: false }))
    const view = await render()
    expect(get).toHaveBeenCalledWith('/admin/login-ips', {
      params: { status: 'blocked', search: '', page: 1, page_size: 20 }, signal: expect.any(AbortSignal)
    })
    expect(view.text()).toContain('8 分钟')
    expect(view.text()).toContain('12 次')
    expect(view.text()).toContain('可信代理')
    expect(view.text()).toContain(client)
    expect(view.text()).toContain('密码错误达到阈值')
    expect(view.text()).toContain('自动封禁')
    expect(view.text()).toContain('10')
    expect(view.get('[data-status=blocked]').text()).toContain('48')
    expect(post).not.toHaveBeenCalled()
  })

  it('keeps IP search on page changes and cancels obsolete results when switching status', async () => {
    const view = await render()
    let finish!: (response: ReturnType<typeof listing>) => void
    get.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    await view.get('input[type=search]').setValue(' 203.0.113 ')
    await view.get('form[role=search]').trigger('submit')
    const stale = get.mock.calls[1][1]
    expect(stale.params.search).toBe('203.0.113')
    await view.get('[data-status=allowed]').trigger('click')
    await flushPromises()
    expect(stale.signal.aborted).toBe(true)
    finish(listing())
    await flushPromises()
    expect(view.find('[data-action=remove_allow]').exists()).toBe(true)
    expect(view.find('[data-action=block]').exists()).toBe(false)
    await view.get('.next').trigger('click')
    await flushPromises()
    expect(get.mock.lastCall?.[1].params).toEqual({ page: 2, page_size: 20, status: 'allowed', search: '203.0.113' })
  })

  it.each([
    ['blocked', 'unblock', 'released'],
    ['blocked', 'allow', 'allowed'],
    ['allowed', 'remove_allow', 'released'],
    ['released', 'allow', 'allowed'],
    ['released', 'block', 'blocked']
  ] as const)('confirms %s → %s and refreshes the list', async (status, action, next) => {
    post.mockResolvedValueOnce({ data: entry(next) })
    const view = await render()
    await view.get('[data-status=' + status + ']').trigger('click')
    await flushPromises()
    const calls = get.mock.calls.length
    await view.get('[data-action=' + action + ']').trigger('click')
    expect(post).not.toHaveBeenCalled()
    expect(view.get<HTMLInputElement>('[name=ip]').element.readOnly).toBe(true)
    await view.get('[name=note]').setValue(' 已核实 ')
    await view.get('#ip-change-form').trigger('submit')
    await flushPromises()
    expect(post).toHaveBeenCalledWith('/admin/login-ips', { action, ip, note: '已核实' })
    expect(get).toHaveBeenCalledTimes(calls + 1)
    expect(success).toHaveBeenCalledTimes(1)
  })

  it('requires one address and a reason, prevents self-block and confirms before changing', async () => {
    const view = await render()
    await view.get('[data-add=block]').trigger('click')
    const input = view.get('[name=ip]')
    const form = view.get('#ip-change-form')
    await input.setValue(ip)
    await view.get('[name=note]').setValue('   ')
    expect(view.get<HTMLButtonElement>('[data-submit]').element.disabled).toBe(true)
    await view.get('[name=note]').setValue('恶意尝试')
    for (const value of [client, '::ffff:' + client, '::1', '127.0.0.1', '127.1', 'not-an-ip', ip + '/8', '2001:db8::1/64', '10.10.10.500']) {
      await input.setValue(value)
      expect(view.get<HTMLButtonElement>('[data-submit]').element.disabled).toBe(true)
      await form.trigger('submit')
    }
    await input.setValue('::ffff:1:2:3')
    await form.trigger('submit')
    expect(view.get<HTMLInputElement>('[name=ip]').element.value).toBe('::ffff:1:2:3')
    await view.get('.ip-dialog-actions button:nth-child(2)').trigger('click')
    await input.setValue('2001:db8:0::1')
    await form.trigger('submit')
    expect(post).not.toHaveBeenCalled()
    expect(view.get<HTMLInputElement>('[name=ip]').element.readOnly).toBe(true)
    post.mockRejectedValueOnce({ message: '地址已在白名单中' })
    await form.trigger('submit')
    await flushPromises()
    expect(post).toHaveBeenCalledWith('/admin/login-ips', { action: 'block', ip: '2001:db8::1', note: '恶意尝试' })
    expect(success).not.toHaveBeenCalled()
    expect(view.get('[role=alert]').text()).toContain('地址已在白名单中')
    expect(view.get<HTMLInputElement>('[name=ip]').element.readOnly).toBe(false)
  })

  it('prevents double submit and shows the new allowlist after a manual addition', async () => {
    const view = await render()
    await view.get('[data-add=allow]').trigger('click')
    await view.get('[name=ip]').setValue(ip)
    const form = view.get('#ip-change-form')
    await form.trigger('submit')
    expect(post).not.toHaveBeenCalled()
    post.mockResolvedValueOnce({ data: entry('allowed') })
    await Promise.all([form.trigger('submit'), form.trigger('submit')])
    await flushPromises()
    expect(post).toHaveBeenCalledTimes(1)
    expect(post).toHaveBeenCalledWith('/admin/login-ips', { ip, action: 'allow' })
    expect(view.get('[data-status=allowed]').attributes('aria-pressed')).toBe('true')
    expect(view.text()).toContain('管理员 #42')
  })

  it('separates failures from an empty list and supports retry', async () => {
    get.mockRejectedValueOnce({ message: '服务暂不可用' })
    const view = await render()
    expect(view.get('[role=alert]').text()).toContain('服务暂不可用')
    get.mockResolvedValueOnce(listing('blocked', { items: [], total: 0 }))
    await view.get('[role=alert] button').trigger('click')
    await flushPromises()
    expect(view.text()).toContain('目前没有被封禁的 IP')
  })

  it('defers the retry until the administrator passes step-up verification', async () => {
    const view = await render()
    post.mockRejectedValueOnce({ reason: 'STEP_UP_REQUIRED' })
    post.mockResolvedValueOnce({ data: entry('released') })
    await view.get('[data-action=unblock]').trigger('click')
    await view.get('#ip-change-form').trigger('submit')
    await flushPromises()
    expect(view.find('#ip-change-form').exists()).toBe(false)
    expect(post).toHaveBeenCalledTimes(1)
    await view.get('.verify').trigger('click')
    await flushPromises()
    expect(post).toHaveBeenCalledTimes(2)
    expect(post.mock.calls[1]).toEqual(post.mock.calls[0])
    expect(success).toHaveBeenCalledTimes(1)
  })
})
