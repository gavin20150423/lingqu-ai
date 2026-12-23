import { afterEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import PublicImage from '@/components/common/PublicImage.vue'
import { fetchArtwork, publicImage } from '../publicMedia'

afterEach(() => {
  vi.unstubAllEnvs()
  vi.unstubAllGlobals()
})

describe('public gallery images', () => {
  const local = '/brand/home/tide.webp'
  const origin = 'https://media.example.test'
  it('keeps customer content and unknown image paths unchanged', () => {
    vi.stubEnv('VITE_GALLERY_MEDIA_ORIGIN',origin)
    for (const value of ['blob:http://example/1', 'data:image/png;base64,AA', '/brand/home/other.webp',
      local+'?signed=1', '/api/user/image', 'https://example.test/brand/home/tide.webp']) {
      expect(publicImage(value)).toBe(value)
    }
    expect(publicImage(local)).toMatch(/^https:\/\/media\.example\.test\/assets\/images\/home\/tide-[a-f0-9]{12}\.webp$/)
  })

  it('loads a CORS-safe image, falls back once and retries CDN on the next image', async () => {
    vi.stubEnv('VITE_GALLERY_MEDIA_ORIGIN',origin)
    const image = mount(PublicImage, {props:{src:local}})
    expect(image.attributes('crossorigin')).toBe('anonymous')
    await image.trigger('error')
    expect(image.attributes('src')).toBe(local)
    expect(image.emitted('error')).toBeUndefined()
    await image.trigger('error')
    expect(image.emitted('error')).toHaveLength(1)
    await image.setProps({src:'/brand/home/sun.webp'})
    expect(image.attributes('src')).toContain(origin+'/assets/images/home/sun-')
    image.unmount()
  })

  it('keeps the same-origin source usable for the editor if the CDN is offline', async () => {
    vi.stubEnv('VITE_GALLERY_MEDIA_ORIGIN',origin)
    const fetcher = vi.fn().mockRejectedValueOnce(new TypeError('offline')).mockResolvedValueOnce({ok:true})
    vi.stubGlobal('fetch',fetcher)
    expect((await fetchArtwork(local)).ok).toBe(true)
    expect(fetcher).toHaveBeenNthCalledWith(1,publicImage(local),expect.objectContaining({credentials:'omit'}))
    expect(fetcher).toHaveBeenNthCalledWith(2,local)
  })
})
