import { readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { flushPromises, mount, RouterLinkStub } from '@vue/test-utils'
import { nextTick, reactive } from 'vue'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { videoOptions } from '@/components/video/generator/catalog'
import { createPayload, exampleTemplates, operations, parseTopic, type Endpoint } from '@/components/video/videoApiReference'
import { codeParts, requestExample } from '@/components/video/videoApiExamples'
import VideoAPIDocsView from '../VideoAPIDocsView.vue'

const api = vi.hoisted(() => ({ get: vi.fn(), copy: vi.fn() }))
const account = reactive({ user: { id: 10 } })
const route = reactive({ hash: '' })
vi.mock('vue-router', () => ({ useRoute: () => route, useRouter: () => ({ push: vi.fn() }) }))
vi.mock('@/stores', () => ({ useAuthStore: () => account }))
vi.mock('@/api/client', () => ({ apiClient: { get: api.get } }))
vi.mock('@/composables/useClipboard', () => ({ useClipboard: () => ({ copyToClipboard: api.copy }) }))
vi.mock('@/components/layout/UserWorkspaceLayout.vue', () => ({ default: { template: '<div><slot /></div>' } }))

const model = {
  id: 'example-id', object: 'model' as const, owned_by: 'video', resolutions: ['540p'], durations: [4],
  aspect_ratios: ['9:16'], requires_start_frame: true, supports_start_frame: true,
}
const view = () => mount(VideoAPIDocsView, { global: { stubs: { RouterLink: RouterLinkStub } } })

beforeEach(() => {
  account.user.id = 10
  route.hash = ''
  vi.resetAllMocks()
})

describe('video API examples', () => {
  it('covers each documented operation with a matching path, success code and two authenticated examples', () => {
    const file = resolve(dirname(fileURLToPath(import.meta.url)), '../../../../public/video-api.openapi.json')
    const spec = JSON.parse(readFileSync(file, 'utf8'))
    expect(spec.components.schemas.VideoModel.properties.price_offers.type).toBe('array')
    expect(spec.paths['/v1/videos/jobs/{job_id}/content'].get.description).toContain('生成完成后 24 小时')
    expect(operations.download.note).toContain('已归档的成片和素材库副本不受此限制')
    const pricing = spec.components.schemas.VideoModel.properties.pricing_variants.items.properties
    expect(pricing.billing_unit.enum).toEqual(['per_second', 'per_request'])
    expect(pricing.reference_video_multiplier.minimum).toBe(1)
    expect(spec.components.schemas.Generation.properties.max_amount).toMatchObject({type:'number',minimum:0})
    expect(spec.paths['/v1/videos/generations'].post.responses['409'].description).toContain('VIDEO_PRICE_CHANGED')
    expect(spec.paths['/v1/videos/generations'].post.responses['503'].description).toContain('VIDEO_PRICING_UNAVAILABLE')
    const registered = Object.values(spec.paths).reduce<number>((sum, path) => sum + Object.keys(path as object).length, 0)
    expect(Object.keys(operations)).toHaveLength(registered)
    for (const [id, operation] of Object.entries(operations)) {
      const { path, method, status } = operation
      expect(spec.paths[path][method.toLowerCase()].responses[status]).toBeDefined()
      expect(parseTopic('#' + id)).toBe(id)
      for (const lang of ['cURL', 'Python'] as const) {
        const example = requestExample(id as Endpoint, lang, 'https://test.invalid', createPayload(undefined, '文生视频'))
        expect(example).toContain(path.replace('{job_id}', 'YOUR_JOB_ID').replace('{media_id}', 'YOUR_MEDIA_ID'))
        expect(example).toContain('VIDEO_API_KEY')
        expect(codeParts(example).map(part => part.value).join('')).toBe(example)
      }
    }
    expect(parseTopic('#constructor')).toBe('quickstart')
    expect(parseTopic('#references')).toBe('generate')
  })

  it('describes one charge per model and resolution, with separate reference and ceiling rules', () => {
    route.hash = '#billing'
    const wrapper = view()
    const text = wrapper.get('article').text()
    expect(text).toContain('统一单价')
    expect(text).toContain('1.125 美元')
    expect(text).toContain('per_request')
    expect(text).toContain('VIDEO_PRICE_CHANGED')
    expect(text).not.toMatch(/渠道|采购成本|上游/)
    expect(api.get).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it.each([0, 0.15])('copies the exact quoted cap for an example at %s USD per second', async (rate) => {
    const offer = { resolution: '540p', currency: 'USD', billing_unit: 'per_second', unit_price: String(rate), reference_video_multiplier: 1.5 }
    route.hash = '#generate'
    api.get.mockResolvedValue({ data: { data: [{...model, price_offers: [offer, offer]}] } })
    const wrapper = view()
    await wrapper.get('.catalog button').trigger('click')
    await flushPromises()
    expect(wrapper.get('.catalog strong').text()).toBe('$' + (rate * 4).toFixed(2))
    expect(wrapper.get('.catalog').text()).toContain('单价 $' + rate.toFixed(2) + '/秒 × 4 秒')
    expect(wrapper.get('aside pre').text()).toContain('"max_amount": ' + rate * 4)
    expect(api.get).toHaveBeenCalledOnce()
    wrapper.unmount()
  })

  it('uses supported template parameters while keeping frames and reference images separate', () => {
    const [option] = videoOptions([model])
    expect(exampleTemplates(option).map(item => item.name)).toEqual(['首帧'])
    expect(createPayload(option, '文生视频')).toMatchObject({
      model: model.id, resolution: '540p', duration: 4, aspect_ratio: '9:16', start_frame_url: expect.any(String),
    })
    const reference = createPayload(undefined, '图 + 音频')
    expect(reference?.guidances?.audio_reference).toHaveLength(1)
    expect(reference?.guidances?.image_reference).toHaveLength(1)
    expect(reference?.start_frame_url).toBeUndefined()
    expect(reference?.audio).toBeUndefined()
  })

  it('works without a key, switches steps and languages, and copies code without calling the gateway', async () => {
    const wrapper = view()
    expect(wrapper.get('aside pre').text()).toContain('/v1/models')
    await wrapper.findAll('.steps button')[1].trigger('click')
    expect(wrapper.get('aside pre').text()).toContain('/v1/videos/generations')
    await wrapper.findAll('.example header div button')[1].trigger('click')
    await wrapper.get('[aria-label="复制请求示例"]').trigger('click')
    expect(api.copy).toHaveBeenCalledWith(expect.stringContaining('requests.post'))
    expect(api.copy).toHaveBeenCalledWith(expect.stringContaining('VIDEO_REQUEST_ID'))
    expect(api.get).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('only reads models on demand through the authenticated session, and clears them when the user changes', async () => {
    route.hash = '#generate'
    api.get.mockResolvedValue({ data: { data: [model] } })
    const wrapper = view()
    await wrapper.get('.catalog button').trigger('click')
    await flushPromises()
    expect(api.get).toHaveBeenCalledWith('/video/models', { signal: expect.any(AbortSignal) })
    expect(wrapper.get('aside pre').text()).toContain('example-id')
    expect(wrapper.get('aside pre').text()).toContain('start_frame_url')
    account.user.id = 11
    await nextTick()
    expect(wrapper.text()).not.toContain('example-id')
    expect(wrapper.get('aside pre').text()).toContain('YOUR_MODEL_ID')
    wrapper.unmount()
  })

  it('keeps the reference accessible after an authorization error without leaking a raw failure', async () => {
    route.hash = '#models'
    api.get.mockRejectedValue({ status: 403, message: 'sensitive detail' })
    const wrapper = view()
    await wrapper.get('.catalog button').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('暂无可用的视频密钥')
    expect(wrapper.text()).not.toContain('sensitive detail')
    expect(wrapper.text()).toContain('max_references')
    wrapper.unmount()
  })
})
