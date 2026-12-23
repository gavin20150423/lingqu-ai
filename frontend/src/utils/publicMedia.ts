import images from '@/assets/galleryImages.json'

const catalog: Record<string, string> = images
const defaultOrigin = 'https://media.gavinteam.online'

export function mediaOrigin(value?: string): string {
  if (!value) return ''
  try {
    const url = new URL(value)
    if (url.protocol === 'https:' && !url.username && !url.password &&
        url.pathname === '/' && !url.search && !url.hash) return url.origin
  } catch { /* Invalid configuration falls back to same-origin assets. */ }
  return ''
}

export function galleryOrigin(): string {
  if (import.meta.env.DEV && import.meta.env.MODE === 'studio' &&
      new URLSearchParams(window.location.search).get('media') === 'cdn') return defaultOrigin
  return mediaOrigin(import.meta.env.VITE_GALLERY_MEDIA_ORIGIN)
}

// Keep the original path in plans and imported data. Only exact matches in
// the public manifest are rewritten at display time, never user URLs or blobs.
export function publicImage(local: string, key?: string): string {
  const origin = galleryOrigin() || (location.origin === 'https://cdn.gavinteam.online' ? defaultOrigin : '')
  if (!origin) return local
  if (!key) {
    if (!local.startsWith('/brand/')) return local
    key = local.slice(7)
    if (!key.includes('/')) key = 'brand/' + key
  }
  return Object.prototype.hasOwnProperty.call(catalog, key)
    ? origin + '/assets/images/' + catalog[key]
    : local
}

export async function fetchArtwork(local: string) {
  const url = publicImage(local)
  if (url !== local) {
    try {
      const res = await fetch(url, { credentials: 'omit', signal: AbortSignal.timeout(4000) })
      if (res.ok && res.headers.get('content-type')?.startsWith('image/')) return res
    } catch { /* Original copy is available in the app. */ }
  }
  return fetch(local)
}
