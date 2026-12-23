// Static URL imports let Vite fingerprint each still separately. No image is
// requested until a gallery card uses the URL. Regenerate with cache-video-posters.cjs.
const covers = import.meta.glob<string>('../../../assets/video-posters/*.webp', {
  eager: true, query: '?url', import: 'default',
})

export function posterFor(id: string, hero = false): string | undefined {
  if (hero) {
    const banner = covers['../../../assets/video-posters/hero-' + id + '.webp']
    if (banner) return banner
  }
  return covers['../../../assets/video-posters/' + id + '.webp']
}
