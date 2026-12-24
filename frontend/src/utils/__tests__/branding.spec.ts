import { beforeEach, describe, expect, it } from 'vitest'
import { updateFavicon } from '@/utils/branding'
import mark from '@/components/home/mark.svg'

describe('updateFavicon', () => {
  beforeEach(() => {
    document.head.innerHTML = '<link rel="icon" type="image/svg+xml" href="/logo.svg">'
  })

  it('replaces the default favicon with the configured logo', () => {
    updateFavicon('https://example.com/custom-logo.png')

    const link = document.querySelector<HTMLLinkElement>('link[rel="icon"]')
    expect(link?.href).toBe('https://example.com/custom-logo.png')
    expect(link?.hasAttribute('type')).toBe(false)
  })

  it.each(['', '/logo.png', '/logo.svg', '/brand/lingqu-ai-logo.svg'])('uses the current mark for the default or legacy logo %s', (logo) => {
    updateFavicon('/uploads/custom.png')
    updateFavicon(logo)
    const links = document.querySelectorAll<HTMLLinkElement>('link[rel="icon"]')
    expect(links).toHaveLength(1)
    expect(links[0].getAttribute('href')).toBe(mark)
    expect(links[0].type).toBe('image/svg+xml')
  })

  it('keeps configured SVG query parameters and fragments', () => {
    document.head.innerHTML = ''
    updateFavicon('/uploads/custom.svg?v=2#mark')
    const link = document.querySelector<HTMLLinkElement>('link[rel="icon"]')
    expect(link?.getAttribute('href')).toBe('/uploads/custom.svg?v=2#mark')
    expect(link?.type).toBe('image/svg+xml')
  })

  it('ignores unsafe logo URLs', () => {
    updateFavicon('javascript:alert(1)')

    const link = document.querySelector<HTMLLinkElement>('link[rel="icon"]')
    expect(link?.getAttribute('href')).toBe('/logo.svg')
  })
})
