import assets from './filmAssets.json'
import type { PublishedExample } from './published'
import { galleryOrigin, mediaOrigin } from '@/utils/publicMedia'

type Rendition = { source: string; play: string; hover: string }
const catalog: Record<string, Rendition> = assets
type FilmSource = { url: string; image?: boolean; timeoutMs: number }

export function filmSources(
  item: PublishedExample,
  mode: 'hover' | 'hero' | 'player',
  origin = galleryOrigin(),
): FilmSource[] {
  const sources: FilmSource[] = []
  const local = catalog[item.id]
  if (local?.source === item.video) {
    const path = '/assets/films/' + (mode === 'hover' ? local.hover : local.play)
    const host = mediaOrigin(origin)
    if (host && host !== window.location.origin) sources.push({ url: host + path, timeoutMs: 1800 })
    sources.push({ url: path, timeoutMs: 4500 })
  }
  // Hovering must never fetch a large original, even if a clip has not been encoded.
  if (mode === 'player') {
    const image = item.mediaType === 'animation'
    const originals = image ? [item.video, item.mirror] : [item.mirror, item.video]
    for (const url of originals) sources.push({ url, image, timeoutMs: 12000 })
  }
  return sources
}
