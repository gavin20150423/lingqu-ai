import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { reactive } from 'vue'
import { mediaLibrary, type MediaAsset } from '../mediaLibrary'
import { videoHistory } from '../videoHistory'
import { cachedMediaBlob } from '../mediaCache'
import { mediaAccessError, mediaUsageRevision, pendingMediaAccess, type MediaAccessQuote } from '../mediaAccess'
import { flushPromises, mount } from '@vue/test-utils'
import MediaAccessDialog from '@/components/media/MediaAccessDialog.vue'

const mocks = vi.hoisted(() => ({
  get: vi.fn(), post: vi.fn(), put: vi.fn(), patch: vi.fn(), delete: vi.fn(),
}))
const auth = reactive<{ user: { id: number } | null; refreshUser: ReturnType<typeof vi.fn> }>({
  user: { id: 1 }, refreshUser: vi.fn(async () => {}),
})
vi.mock('@/stores/auth', () => ({ useAuthStore: () => auth }))
vi.mock('../client', () => ({ apiClient: mocks }))
vi.mock('../mediaThumbnail', () => ({ mediaThumbnail: vi.fn(async () => null) }))

const asset: MediaAsset = {
  id: 'entry', name: 'demo.mp4', kind: 'video', mime: 'video/mp4', size_bytes: 4, favorite: false, folder: '',
  source: 'video', job_id: 'job-1', prompt: '', has_thumbnail: true, created_at: '2026-01-01T00:00:00Z',
}
const job = { key_id: 5, job_id: 'job-1' }
const blob = new Blob(['demo'], { type: 'video/mp4' })
const quote: MediaAccessQuote = {
  access_id: 'allow-1', purpose: 'play', size_bytes: 4, free_bytes: 0, traffic_bytes: 4, remaining_bytes: 15,
  paid_bytes: 0, cost: 0, confirmed: false, expires_at: new Date(Date.now() + 300_000).toISOString(),
}
const dialog = () => mount(MediaAccessDialog, { global: { stubs: {
  Icon: true, MediaDialog: { template: '<div><slot /></div>' },
} } })
beforeEach(() => {
  auth.user = null
  auth.user = { id: 1 }
  vi.clearAllMocks()
  mocks.post.mockReset()
  mocks.post.mockImplementation(async (url, body) => url.endsWith('/content')
    ? { data: blob }
    : { data: { ...quote, purpose: body.purpose, free_bytes: 4, traffic_bytes: 0 } })
  mocks.get.mockResolvedValue({ data: blob })
})

describe('private media delivery', () => {
  const ticket = {
    url: 'https://test-bucket.tos-s3-cn-beijing.volces.com/media/u1/entry?X-Amz-SignedHeaders=host%3Bif-match&X-Amz-Signature=test',
    if_match: '"etag-test"',
  }
  afterEach(() => vi.unstubAllGlobals())
  it('fetches the signed original only after approval and hands no site credentials to the bucket', async () => {
    const fetch = vi.fn().mockResolvedValue({ status: 200, blob: async () => blob })
    vi.stubGlobal('fetch', fetch)
    const view = dialog()
    mocks.post.mockResolvedValueOnce({ data: { ...quote, direct: true } }).mockResolvedValueOnce({ data: ticket })
    const read = mediaLibrary.content(asset, 'play')
    await flushPromises()
    expect(mocks.post).toHaveBeenCalledTimes(1)
    expect(fetch).not.toHaveBeenCalled()
    expect(view.text()).toContain('临时访问权限')
    await view.get('.ml-primary').trigger('click')
    expect(await read).toBe(blob)
    expect(await mediaLibrary.content(asset, 'download')).toBe(blob)
    expect(mocks.post).toHaveBeenCalledTimes(2)
    expect(mocks.post).toHaveBeenLastCalledWith('/media-library/entry/direct', null, expect.objectContaining({
      headers: { 'X-Media-Access': quote.access_id }, params: { purpose: 'play' },
    }))
    expect(fetch).toHaveBeenCalledOnce()
    expect(fetch).toHaveBeenCalledWith(ticket.url, {
      method: 'GET', headers: { 'If-Match': ticket.if_match }, signal: expect.anything(),
      credentials: 'omit', redirect: 'error', mode: 'cors', cache: 'no-store', referrerPolicy: 'origin',
    })
    view.unmount()
  })

  it('rejects foreign, unsigned or malformed tickets without trying the proxy', async () => {
    const fetch = vi.fn()
    vi.stubGlobal('fetch', fetch)
    for (const change of [
      { url: ticket.url.replace('https:', 'http:') },
      { url: ticket.url.replace('volces.com', 'volces.com.evil.test') },
      { url: ticket.url.replace('volces.com', 'ivolces.com') },
      { url: ticket.url.replace('test-bucket.', 'user@test-bucket.') },
      { url: ticket.url.replace('/u1/', '/u2/') },
      { url: ticket.url.replace('/entry?', '/other?') },
      { url: ticket.url.replace('host%3Bif-match', 'host') },
      { url: 'invalid' },
      { if_match: '*' },
    ]) {
      mocks.post.mockResolvedValueOnce({ data: { ...quote, confirmed: true, traffic_bytes: 0, direct: true } })
        .mockResolvedValueOnce({ data: { ...ticket, ...change } })
      await expect(mediaLibrary.content(asset, 'play')).rejects.toMatchObject({ code: 'MEDIA_DIRECT_READ_FAILED' })
    }
    expect(fetch).not.toHaveBeenCalled()
    expect(mocks.post.mock.calls.some(([url]) => url.endsWith('/content'))).toBe(false)
  })

  it('keeps credentials out of failures and never caches partial or failed transfers', async () => {
    const fetch = vi.fn()
      .mockRejectedValueOnce(new Error(ticket.url))
      .mockResolvedValueOnce({ status: 200, blob: async () => new Blob(['abc']) })
      .mockResolvedValueOnce({ status: 403, blob: async () => blob })
    vi.stubGlobal('fetch', fetch)
    const before = mediaUsageRevision.value
    for (let i = 0; i < 3; i++) {
      mocks.post.mockResolvedValueOnce({ data: { ...quote, purpose: 'download', direct: true, free_bytes: 4, traffic_bytes: 0 } })
        .mockResolvedValueOnce({ data: ticket })
      const error = await mediaLibrary.content(asset, 'download').catch(e => e)
      expect(error.code).toBe('MEDIA_DIRECT_READ_FAILED')
      expect(String(error)).not.toContain('Signature')
      expect(mediaAccessError(error)).toContain('5 分钟')
      expect(mediaLibrary.cached(asset)).toBe(false)
    }
    expect(mediaUsageRevision.value).toBe(before + 3)
    expect(mocks.post).toHaveBeenCalledTimes(6)
    expect(mediaAccessError({ status: 429 })).toContain('访问保护')
  })

  it('shares the private clip between playback, download and reference', async () => {
    const played = await mediaLibrary.content(asset, 'play')
    expect(await mediaLibrary.content(asset, 'download')).toBe(played)
    const file = await mediaLibrary.file(asset)
    expect(file.type).toBe('video/mp4')
    expect(file.name).toBe('demo.mp4')
    expect(mocks.post).toHaveBeenCalledTimes(2)
    expect(mocks.post).toHaveBeenCalledWith('/media-library/entry/access-quote', { purpose: 'play' }, expect.anything())
    expect(mocks.post).toHaveBeenCalledWith('/media-library/entry/content', null, expect.objectContaining({
      params: { purpose: 'play' }, headers: { 'X-Media-Access': 'allow-1' }, responseType: 'blob',
    }))
    expect(mocks.get).not.toHaveBeenCalled()
  })

  it('uploads privately and reuses the local file instead of issuing an authenticated download', async () => {
    const input = new File(['demo'], 'demo.mp4', { type: 'video/mp4' })
    mocks.post.mockResolvedValueOnce({ data: { ...asset, source: 'upload', job_id: undefined } })
    const saved = await mediaLibrary.upload(input, { folder: 'test' })
    const [url, form] = mocks.post.mock.calls[0]
    expect(url).toBe('/media-library')
    expect(form.get('folder')).toBe('test')
    expect(await mediaLibrary.content(saved, 'play')).toBe(input)
    expect(mocks.post).toHaveBeenCalledTimes(1)
    expect(mocks.get).not.toHaveBeenCalled()
  })

  it('evicts on deletion, account change and logout, including login as the same user', async () => {
    await mediaLibrary.content(asset, 'reference')
    expect(mocks.post).toHaveBeenCalledWith('/media-library/entry/content', null, expect.objectContaining({ params: { purpose: 'reference' } }))
    await mediaLibrary.remove(asset)
    expect(mediaLibrary.cached(asset)).toBe(false)
    await mediaLibrary.content(asset, 'download')
    auth.user = { id: 2 }
    expect(mediaLibrary.cached(asset)).toBe(false)
    await mediaLibrary.content(asset, 'play')
    auth.user = null
    await expect(mediaLibrary.content(asset, 'play')).rejects.toMatchObject({ name: 'AbortError' })
    auth.user = { id: 2 }
    await mediaLibrary.content(asset, 'play')
    expect(mocks.post).toHaveBeenCalledTimes(8)
  })

  it('coalesces paid reads and waits for a deliberate confirmation before handing over the ticket', async () => {
    const view = dialog()
    mocks.post.mockResolvedValueOnce({ data: { ...quote, traffic_bytes: 3, free_bytes: 1, paid_bytes: 2, remaining_bytes: 0, cost: 0.00000002 } })
    const before = mediaUsageRevision.value
    const read = mediaLibrary.content(asset, 'play')
    const duplicate = mediaLibrary.content(asset, 'play')
    await flushPromises()
    expect(mocks.post).toHaveBeenCalledTimes(1)
    expect(view.text()).toContain('demo.mp4')
    expect(view.text()).toContain('3 B')
    expect(view.text()).toContain('0 B')
    expect(view.text()).toContain('$0.00000002')
    expect(view.text()).toContain('5 分钟')
    expect(view.get('.ml-primary').text()).toBe('确认播放')
    await view.get('.ml-primary').trigger('click')
    await expect(read).resolves.toBe(blob)
    await expect(duplicate).resolves.toBe(blob)
    expect(mocks.post).toHaveBeenCalledTimes(2)
    expect(mediaUsageRevision.value).toBe(before + 1)
    expect(auth.refreshUser).toHaveBeenCalledOnce()
    expect(pendingMediaAccess.value).toBeUndefined()
    view.unmount()
  })

  it('never spends after canceling, an account change, an offline event or a closed caller', async () => {
    const view = dialog()
    const before = mediaUsageRevision.value
    for (const action of ['cancel', 'abort', 'offline', 'logout']) {
      const controller = new AbortController()
      mocks.post.mockResolvedValueOnce({ data: { ...quote, purpose: 'reference' } })
      const read = expect(mediaLibrary.file(asset, controller.signal)).rejects.toMatchObject({ name: 'AbortError' })
      await flushPromises()
      expect(view.text()).toContain('确认引用')
      if (action === 'cancel') await view.get('footer button').trigger('click')
      if (action === 'abort') controller.abort()
      if (action === 'offline') window.dispatchEvent(new Event('offline'))
      if (action === 'logout') auth.user = { id: 5 }
      await read
      expect(pendingMediaAccess.value).toBeUndefined()
    }
    expect(mocks.post.mock.calls.every(([url]) => url.endsWith('/access-quote'))).toBe(true)
    expect(mediaUsageRevision.value).toBe(before)
    expect(mediaAccessError(new DOMException('cancel', 'AbortError'))).toBe('')
    view.unmount()
  })

  it('re-quotes one stale read and requires another confirmation for the revised terms', async () => {
    const view = dialog()
    const first = { ...quote, purpose: 'download' }
    mocks.post.mockResolvedValueOnce({ data: first }).mockRejectedValueOnce({ status: 409 })
      .mockResolvedValueOnce({ data: { ...first, access_id: 'allow-2', remaining_bytes: 8 } })
    const read = mediaLibrary.content(asset, 'download')
    await flushPromises()
    expect(view.text()).toContain('确认下载')
    await view.get('.ml-primary').trigger('click')
    await flushPromises()
    expect(view.text()).toContain('8 B')
    expect(view.text()).toContain('重新') // renewal requires an explicit second action
    expect(mocks.post).toHaveBeenCalledTimes(3)
    await view.get('.ml-primary').trigger('click')
    await expect(read).resolves.toBe(blob)
    expect(mocks.post.mock.calls[3][2].headers).toEqual({ 'X-Media-Access': 'allow-2' })
    view.unmount()
  })

  it('reuses confirmed tickets without prompting, and refreshes quota even if the stream fails', async () => {
    const before = mediaUsageRevision.value
    mocks.post.mockResolvedValueOnce({ data: { ...quote, confirmed: true, traffic_bytes: 0 } })
      .mockRejectedValueOnce({ status: 0 })
    await expect(mediaLibrary.content(asset, 'play')).rejects.toMatchObject({ status: 0 })
    expect(mediaUsageRevision.value).toBe(before + 1)
    expect(pendingMediaAccess.value).toBeUndefined()
    mocks.post.mockRejectedValueOnce({ status: 402 })
    const err = await mediaLibrary.content(asset, 'play').catch(e => e)
    expect(mediaAccessError(err)).toContain('可用流量不足')
    expect(mocks.post).toHaveBeenCalledTimes(3)
    expect(mediaUsageRevision.value).toBe(before + 2)
  })

  it('does not use a malformed quote or one for another action', async () => {
    for (const invalid of [{ purpose: 'download' }, { traffic_bytes: 0 }, { size_bytes: 5 }, { access_id: '' }]) {
      mocks.post.mockResolvedValueOnce({ data: { ...quote, ...invalid } })
      await expect(mediaLibrary.content(asset, 'play')).rejects.toThrow('无法核对')
    }
    expect(mocks.post).toHaveBeenCalledTimes(4)
  })

  it('coalesces concurrent readers but cancels only the caller that closed', async () => {
    let finish!: (value: Blob) => void
    const load = vi.fn(() => new Promise<Blob>(resolve => { finish = resolve }))
    const controller = new AbortController()
    const first = cachedMediaBlob('entry', load, controller.signal)
    const second = cachedMediaBlob('entry', load)
    controller.abort()
    await expect(first).rejects.toMatchObject({ name: 'AbortError' })
    finish(blob)
    expect(await second).toBe(blob)
    expect(load).toHaveBeenCalledTimes(1)
  })

  it('discards an unfinished prior-account request even when its response arrives after logout', async () => {
    let finish!: (value: Blob) => void
    const first = cachedMediaBlob('video:job-1', () => new Promise(resolve => { finish = resolve }))
    auth.user = { id: 2 }
    finish(blob)
    await expect(first).rejects.toMatchObject({ name: 'AbortError' })
    expect(mediaLibrary.cached(asset)).toBe(false)
  })

  it('asks only for a direct link and rejects invalid identifiers', async () => {
    const controller = new AbortController()
    mocks.get.mockResolvedValueOnce({ data: { url: 'https://cdn.example.com/output.mp4' } })
    expect(await videoHistory.result(job, controller.signal)).toBe('https://cdn.example.com/output.mp4')
    expect(mocks.get).toHaveBeenCalledWith('/video/jobs/job-1/result', expect.objectContaining({ headers: { 'X-Video-Key-Id': '5' } }))
    await expect(mediaLibrary.content({ ...asset, id: '..' }, 'play')).rejects.toThrow()
    await expect(videoHistory.result({ ...job, key_id: 0 }, controller.signal)).rejects.toThrow()
    expect(mocks.get).toHaveBeenCalledTimes(1)
  })

  it('passes explicit price and spending consent to the backend', async () => {
    mocks.put.mockResolvedValue({ data: {} })
    await mediaLibrary.overage(true, 0.25, 10)
    expect(mocks.put).toHaveBeenCalledWith('/media-library/overage', { enabled: true, price_per_gb: 0.25, monthly_cap: 10 })
  })
})
