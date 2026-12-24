import { resolveBrandLogo } from '@/constants/brand'
import { sanitizeUrl } from '@/utils/url'

export function updateFavicon(logoUrl: string): void {
  const sanitizedLogoUrl = sanitizeUrl(resolveBrandLogo(logoUrl), {
    allowRelative: true,
    allowDataUrl: true,
  })
  if (!sanitizedLogoUrl) {
    return
  }

  let link = document.querySelector<HTMLLinkElement>('link[rel="icon"]')
  if (!link) {
    link = document.createElement('link')
    link.rel = 'icon'
    document.head.appendChild(link)
  }

  // Let the browser infer the MIME type for uploaded icons and signed image URLs.
  if (/\.svg(?:[?#]|$)/i.test(sanitizedLogoUrl) || /^data:image\/svg\+xml[;,]/i.test(sanitizedLogoUrl)) {
    link.type = 'image/svg+xml'
  } else {
    link.removeAttribute('type')
  }
  if (link.getAttribute('href') !== sanitizedLogoUrl) {
    link.href = sanitizedLogoUrl
  }
}
