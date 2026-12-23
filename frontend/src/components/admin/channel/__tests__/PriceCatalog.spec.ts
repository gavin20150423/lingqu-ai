import { enableAutoUnmount, flushPromises, shallowMount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { ChannelModelPricing } from '@/api/admin/channels'
import type { SourceQuote } from '@/api/admin/priceCenter'
import PriceCatalog from '../PriceCatalog.vue'

const { post, locale } = vi.hoisted(() => ({ post: vi.fn(), locale: { value: 'zh-CN' } }))
vi.mock('@/api/client', () => ({ apiClient: { post } }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ locale }) }))
enableAutoUnmount(afterEach)

const select = '[data-testid="catalog-select"]'
const all = '[data-testid="catalog-all"]'
const next = '[data-testid="catalog-next"]'
const refresh = '[data-testid="catalog-refresh"]'
const provider = '[data-testid="catalog-provider"]'
const endpoint = '/admin/price-center/catalog'
function price(model: string, overrides: Partial<ChannelModelPricing> = {}): ChannelModelPricing {
  return {
    models: [model], platform: 'openai', billing_mode: 'token',
    input_price: 1.5e-7, output_price: 6e-7, cache_read_price: 3e-9, cache_write_price: null,
    image_input_price: null, image_output_price: null, per_request_price: null, intervals: [], time_pricing: null,
    ...overrides,
  }
}
function quote(model: string, currency = 'USD', issue?: string): SourceQuote {
  return { provider: 'deepseek', currency, model, price: price(model), issue }
}
function response(items: SourceQuote[], total = items.length, current = 'deepseek', fetched = '2026-09-01T08:00:00Z') {
  return { data: { providers: ['deepseek', 'zai'], provider: current, items, total, fetched_at: fetched } }
}
async function render(entries: ChannelModelPricing[] = []) {
  const wrapper = shallowMount(PriceCatalog, { props: { platform: 'openai', entries } })
  await flushPromises()
  return wrapper
}

describe('PriceCatalog', () => {
  beforeEach(() => {
    post.mockReset()
    locale.value = 'zh-CN'
  })

  it('compares per-million prices and displays current tier and source peak rules without changing stored amounts', async () => {
    const source = quote('deepseek-flash', 'CNY')
    source.price.time_pricing = { timezone: 'Asia/Shanghai', weekdays_only: true,
      periods: [{ start_time: '09:00:00', end_time: '12:00:00', multiplier: 2 }] }
    const current = price('DeepSeek-Flash', { input_price: 2e-7, intervals: [
      { min_tokens: 200000, max_tokens: null } as ChannelModelPricing['intervals'][number],
    ] })
    post.mockResolvedValue(response([source]))
    const wrapper = await render([current, price('*', { platform: 'gemini' })])
    expect(post.mock.calls[0].slice(0, 2)).toEqual([endpoint, {
      source: { kind: 'basellm' }, provider: 'deepseek', search: '', page: 1, refresh: false,
    }])
    expect(wrapper.get('del').text()).toBe('0.2')
    expect(wrapper.get('.amount span').text()).toBe('0.15')
    expect(wrapper.text()).toContain('0.003')
    expect(wrapper.text()).toContain('CNY')
    expect(wrapper.text()).toContain('已有 · 阶梯 > 200,000')
    expect(wrapper.text()).toContain('来源 · 峰谷 Asia/Shanghai 周一至五 09:00–12:00 ×2')
    await wrapper.get('tbody input').setValue(true)
    await wrapper.get(select).trigger('click')
    expect(wrapper.emitted('select')).toEqual([[{ kind: 'basellm' }, [source]]])
    expect(source.price.input_price).toBe(1.5e-7)
    expect(current.input_price).toBe(2e-7)
  })

  it('blocks wildcard, non-token and invalid rows and keeps only one currency per selected model', async () => {
    const usd = quote('model-a')
    const cny = quote('model-a', 'CNY')
    const second = quote('model-b')
    post.mockResolvedValue(response([usd, cny, second, quote('blocked-v2'), quote('image'), quote('invalid', 'USD', 'reasoning')]))
    const wrapper = await render([price('blocked-*'), price('image', { billing_mode: 'image' })])
    expect(wrapper.findAll('tbody input:disabled')).toHaveLength(3)
    expect(wrapper.text()).toContain('推理单独计价')
    expect(wrapper.text()).toContain('通配规则')
    await wrapper.get('.currency').setValue('CNY')
    await wrapper.get(all).setValue(true)
    expect(wrapper.findAll('tbody input:checked')).toHaveLength(2)
    await wrapper.get(select).trigger('click')
    expect(wrapper.emitted('select')?.[0][1]).toEqual([cny, second])
    await wrapper.get('input[aria-label="model-a USD"]').setValue(true)
    await wrapper.get(select).trigger('click')
    expect(wrapper.emitted('select')?.[1][1]).toEqual([usd, second])
    await wrapper.setProps({ platform: 'gemini' })
    expect(wrapper.get(select).attributes('disabled')).toBeDefined()
  })

  it('keeps picks across pages of the same snapshot and discards them on refresh or expiry', async () => {
    const a = quote('a'), b = quote('b')
    post.mockResolvedValueOnce(response([a], 31)).mockResolvedValueOnce(response([b], 31))
      .mockResolvedValueOnce(response([a], 31)).mockResolvedValueOnce(response([b], 31, 'deepseek', '2026-09-01T08:11:00Z'))
    const wrapper = await render()
    await wrapper.get(all).setValue(true)
    await wrapper.get(next).trigger('click')
    await flushPromises()
    expect(post.mock.calls[1][1]).toMatchObject({ page: 2, refresh: false })
    expect(wrapper.text()).toContain('其他页已选 1')
    await wrapper.get(all).setValue(true)
    await wrapper.get(select).trigger('click')
    expect(wrapper.emitted('select')?.[0][1]).toEqual([a, b])
    await wrapper.get(refresh).trigger('click')
    await flushPromises()
    expect(post.mock.calls[2][1]).toMatchObject({ page: 1, refresh: true })
    expect(wrapper.get(select).attributes('disabled')).toBeDefined()
    await wrapper.get(all).setValue(true)
    await wrapper.get(next).trigger('click')
    await flushPromises()
    expect(wrapper.get(select).attributes('disabled')).toBeDefined()
  })

  it('ignores late responses, sends provider and search filters to the server and shows an empty page', async () => {
    let finish!: (value: ReturnType<typeof response>) => void
    post.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
      .mockResolvedValueOnce(response([quote('latest')]))
      .mockResolvedValueOnce(response([quote('glm')], 1, 'zai'))
      .mockResolvedValueOnce(response([], 0, 'zai'))
    const wrapper = await render()
    await wrapper.get('[data-testid="catalog-models"]').trigger('click')
    finish(response([quote('obsolete')]))
    await flushPromises()
    expect(post.mock.calls[0][2].signal.aborted).toBe(true)
    expect(wrapper.text()).toContain('latest')
    expect(wrapper.text()).not.toContain('obsolete')
    await wrapper.get(provider).setValue('zai')
    await flushPromises()
    await wrapper.get('input[type=search]').setValue(' other ')
    await wrapper.get('input[type=search]').trigger('keydown.enter')
    await flushPromises()
    expect(post.mock.calls[3][1]).toEqual({
      source: { kind: 'models' }, provider: 'zai', search: 'other', page: 1, refresh: false,
    })
    expect(wrapper.text()).toContain('没有匹配的模型')
  })

  it.each([['newapi', '/api/pricing'], ['ratio', '/api/ratio_config']])('only forwards a public origin for %s', async (kind, path) => {
    const item = quote('public-model')
    post.mockResolvedValue(response([item]))
    const wrapper = await render()
    await wrapper.get('[data-testid="catalog-' + kind + '"]').trigger('click')
    const input = wrapper.get('input[type=url]')
    for (const bad of ['https://user:pass@example.com', 'https://example.com/?key=sample', 'https://example.com/#fragment',
      'http://example.com', 'https://localhost', 'https://127.0.0.1', 'https://example.com/private']) {
      await input.setValue(bad)
      await input.trigger('keydown.enter')
      expect(wrapper.find('[role=alert]').exists()).toBe(true)
    }
    expect(post).toHaveBeenCalledTimes(1)
    await input.setValue('https://example.com' + path)
    await wrapper.get('.origin button').trigger('click')
    await flushPromises()
    const source = { kind, url: 'https://example.com' }
    expect(post.mock.calls[1].slice(0, 2)).toEqual([endpoint, { source, provider: '', search: '', page: 1, refresh: false }])
    await wrapper.get(all).setValue(true)
    await wrapper.get(select).trigger('click')
    expect(wrapper.emitted('select')?.[0]).toEqual([source, [item]])
    await input.setValue('https://different.example')
    expect(wrapper.find(select).exists()).toBe(false)
  })

  it('shows a localized retry action without exposing upstream errors', async () => {
    locale.value = 'en-US'
    post.mockResolvedValueOnce(response([])).mockRejectedValueOnce(new Error('private upstream detail'))
      .mockResolvedValueOnce(response([quote('deepseek/model')]))
    const wrapper = await render()
    await wrapper.get('[data-testid="catalog-openrouter"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[role=alert]').text()).toContain('Cannot load prices')
    expect(wrapper.text()).not.toContain('private upstream detail')
    await wrapper.get('[role=alert] button').trigger('click')
    await flushPromises()
    expect(post.mock.calls[2][1]).toMatchObject({ source: { kind: 'openrouter' }, refresh: true })
    expect(wrapper.text()).toContain('deepseek/model')
  })
})
