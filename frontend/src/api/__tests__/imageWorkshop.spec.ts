import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { ApiKey } from '@/types'
import { generateArtwork, imageJobs, listImageModels, renderImage } from '../imageWorkshop'

const params = { model:'gpt-image-2', size:'1024x1024', prompt:'a ringed planet', quality:'low' }
const fetchMock = vi.fn()
const references = ['a', 'b'].map(data => new Blob([data], { type: 'image/png' }))
const dataUrls = ['data:image/png;base64,YQ==', 'data:image/png;base64,Yg==']
const imageResult = () => Response.json({ data: [{ b64_json: 'iVBORw==' }] })
const key = (platform: string, enabled = true) => ({
  status: 'active', key: 'example', group: { platform, status: 'active', allow_image_generation: enabled }
} as ApiKey)
beforeEach(() => {
  vi.stubGlobal('fetch', fetchMock)
  vi.stubGlobal('createImageBitmap', vi.fn().mockResolvedValue({close:vi.fn()}))
})
afterEach(() => {
  imageJobs.clear()
  vi.resetAllMocks()
  vi.unstubAllGlobals()
})

describe('image workshop requests', () => {
  it('does not expose transport exceptions in image feedback', async () => {
    fetchMock.mockRejectedValueOnce(new Error('internal transport details'))
    await generateArtwork(42, 'demo', params)
    expect(imageJobs.get(42)?.error).toContain('核对使用记录')
    expect(imageJobs.get(42)?.error).not.toContain('internal')
  })

  it.each([403, 429, 200])('uses a customer-facing error for an unavailable image (%s)', async status => {
    fetchMock.mockResolvedValueOnce(Response.json({ message: '上游渠道 provider error' }, { status }))
    await generateArtwork(42, 'demo', params)
    expect(imageJobs.get(42)?.error).toBeTruthy()
    expect(imageJobs.get(42)?.error).not.toMatch(/第三方|渠道|上游|provider/)
  })

  it('only lists supported image IDs advertised by the active group', async () => {
    const { signal } = new AbortController()
    await expect(listImageModels(key('openai', false), signal)).resolves.toEqual([])
    expect(fetchMock).not.toHaveBeenCalled()
    const data = ['gpt-image-2','gpt-image-2','gemini-3-pro-image-preview','grok-imagine-video','other'].map(id => ({ id }))
    fetchMock.mockResolvedValueOnce(Response.json({ data }))
    expect(await listImageModels(key('openai'), signal)).toEqual(['gpt-image-2','gemini-3-pro-image-preview'])
    fetchMock.mockResolvedValueOnce(Response.json({ data }))
    expect(await listImageModels(key('grok'), signal)).toEqual([])
  })

  it('reads native Gemini model pages and excludes methods other than generateContent', async () => {
    fetchMock.mockResolvedValueOnce(Response.json({
      models: [{ name: 'models/gemini-3-pro-image-preview', supportedGenerationMethods: ['countTokens'] }],
      nextPageToken: 'a/b'
    })).mockResolvedValueOnce(Response.json({
      models: [{ name: 'models/gemini-2.5-flash-image', supportedGenerationMethods: ['generateContent'] }],
      nextPageToken: 'a/b'
    }))
    expect(await listImageModels(key('gemini'), new AbortController().signal)).toEqual(['gemini-2.5-flash-image'])
    expect(fetchMock.mock.calls.map(call => call[0])).toEqual(['/v1beta/models', '/v1beta/models?pageToken=a%2Fb'])
  })

  it('uses ordered multipart image[] entries and a single mask for GPT edits', async () => {
    fetchMock.mockResolvedValueOnce(imageResult())
    await renderImage('key', { ...params, references, mask: references[0] })
    const [, { body }] = fetchMock.mock.calls[0]
    expect(body.getAll('image[]').map((item: File) => item.name)).toEqual(['reference-1.png', 'reference-2.png'])
    expect(body.has('image')).toBe(false)
    expect(body.getAll('mask')).toHaveLength(1)
  })

  it('submits Grok edits with exactly one of image or images', async () => {
    const grok = { ...params, model: 'grok-imagine-image', platform: 'grok', quality: '2k', size: '16:9' }
    fetchMock.mockResolvedValueOnce(imageResult()).mockResolvedValueOnce(imageResult())
    await renderImage('key', { ...grok, references })
    await renderImage('key', { ...grok, references: references.slice(0, 1) })
    const [multi, single] = fetchMock.mock.calls.map(call => JSON.parse(call[1].body))
    expect(fetchMock.mock.calls[0][0]).toBe('/v1/images/edits')
    expect(multi).toMatchObject({ aspect_ratio: '16:9', resolution: '2k', images: dataUrls.map(url => ({ url })) })
    expect(multi.image).toBeUndefined()
    expect(single.image.url).toBe(dataUrls[0])
    expect(single.images).toBeUndefined()
  })

  it('uses native Gemini inlineData and ignores thought images', async () => {
    fetchMock.mockResolvedValueOnce(Response.json({
      candidates: [{content:{parts:[
        { thought: true, inlineData: { data: '/w==' } }, { text: 'Done' }, { inlineData: { data: 'iVBORw==' } }
      ]}}]
    }))
    const result = await renderImage('key', {
      ...params, model: 'gemini-3.1-flash-image-preview', platform: 'gemini', quality: '2K', size: '4:1', references
    })
    const [endpoint, init] = fetchMock.mock.calls[0]
    expect(endpoint).toBe('/v1beta/models/gemini-3.1-flash-image-preview:generateContent')
    const body = JSON.parse(init.body)
    expect(body.contents[0].parts).toEqual([
      { text: params.prompt },
      { inlineData: { mimeType: 'image/png', data: 'YQ==' } },
      { inlineData: { mimeType: 'image/png', data: 'Yg==' } }
    ])
    expect(body.generationConfig.imageConfig).toEqual({ aspectRatio: '4:1', imageSize: '2K' })
    expect(result.type).toBe('image/png')
  })

  it('converts Gemini resolution to pixels for the compatible endpoint and omits unsupported quality', async () => {
    fetchMock.mockResolvedValueOnce(imageResult())
    await renderImage('key', { ...params, model: 'gemini-3-pro-image-preview', quality: '2K', size: '16:9' })
    const [endpoint, init] = fetchMock.mock.calls[0]
    expect(endpoint).toBe('/v1/images/generations')
    const body = JSON.parse(init.body)
    expect(body.size).toBe('2752x1536')
    expect(body.quality).toBeUndefined()
  })

  it.each(['doubao-seedream-4-5-251128', 'qwen-image-2.1-pro'])('sends %s references to generations', async model => {
    fetchMock.mockResolvedValueOnce(imageResult())
    await renderImage('key', { ...params, model, quality: '2K', size: '1:1', references })
    const [endpoint, init] = fetchMock.mock.calls[0]
    expect(endpoint).toBe('/v1/images/generations')
    expect(JSON.parse(init.body)).toEqual({
      model, prompt: params.prompt, size: '2048x2048', response_format: 'b64_json', image: dataUrls
    })
  })

  it('fails before submission if settings no longer match the model or group', async () => {
    const base = { ...params, model: 'grok-imagine-edit', quality: '1k', size: '1:1' }
    for (const input of [
      { ...params, platform: 'gemini' }, { ...params, size: 'toString' }, { ...params, quality: 'max' },
      { ...params, mask: references[0] }, { ...params, reference: references[0], references },
      base, { ...base, references, mask: references[0] }, { ...base, references: Array(6).fill(references[0]) },
      { ...base, model: 'doubao-seedream-3-0-t2i-250415', quality: '', references }
    ]) await expect(renderImage('key', input)).rejects.toThrow()
    expect(fetchMock).not.toHaveBeenCalled()
  })

  it('submits one image to the signed-in gateway and decodes the result', async () => {
    fetchMock.mockResolvedValue(Response.json({ data:[{ b64_json:'iVBORw==' }] }))
    const result = await renderImage('local-key', params)
    const [url, init] = fetchMock.mock.calls[0]
    expect(url).toBe('/v1/images/generations')
    expect(init.headers.get('Authorization')).toBe('Bearer local-key')
    expect(init.redirect).toBe('error')
    expect(JSON.parse(init.body)).toEqual({ ...params, n:1 })
    expect(result.type).toBe('image/png')
  })

  it('sends reference and mask as distinct PNG parts on the edits endpoint', async () => {
    fetchMock.mockResolvedValue(Response.json({ data:[{ b64_json:'iVBORw==' }] }))
    const reference = new Blob(['source'], {type:'image/png'})
    const mask = new Blob(['mask'], {type:'image/png'})
    await renderImage('local-key', { ...params,reference,mask })
    const [url,init] = fetchMock.mock.calls[0]
    expect(url).toBe('/v1/images/edits')
    expect(init.headers.has('content-type')).toBe(false)
    expect(init.body.get('image').name).toBe('reference.png')
    expect(init.body.get('mask').name).toBe('mask.png')
    expect(init.body.get('prompt')).toBe(params.prompt)
  })

  it('does not forward credentials to an image download URL',async()=>{
    fetchMock.mockResolvedValueOnce(Response.json({ data:[{url:'https://files.example/test.png'}] }))
      .mockResolvedValueOnce(new Response('image',{headers:{'Content-Type':'image/png'}}))
    await renderImage('local-key',params)
    const [,init]=fetchMock.mock.calls[1]
    expect(init.credentials).toBe('omit')
    expect(init.headers).toBeUndefined()
  })

  it('guards against double submissions and avoids retrying on billing errors',async()=>{
    fetchMock.mockResolvedValue(new Response('',{status:402}))
    await Promise.all([generateArtwork(2,'key',params),generateArtwork(2,'key',params)])
    expect(fetchMock).toHaveBeenCalledTimes(1)
    expect(imageJobs.get(2)?.error).toContain('余额')
    expect(imageJobs.get(1)).toBeUndefined()
  })

  it('keeps the submitted settings across navigation without retaining image inputs or the key value', async () => {
    fetchMock.mockResolvedValue(new Response('',{status:503}))
    const pending=generateArtwork(2,'not-persisted',{...params,reference:new Blob(),mask:new Blob()},17)
    expect(imageJobs.get(2)?.pending).toEqual({...params,keyId:17,editing:true})
    await pending
    expect(imageJobs.get(2)?.pending).toBeUndefined()
  })
})
