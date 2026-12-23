// Work with local files or an already requested blob only. The asset grid never
// downloads an original just to construct a poster.
export async function mediaThumbnail(file: Blob): Promise<Blob | null> {
  if (!/^(image|video)\//.test(file.type)) return null
  const url = URL.createObjectURL(file)
  const source = file.type.startsWith('video/') ? document.createElement('video') : new Image()
  let timeout: ReturnType<typeof setTimeout> | undefined
  try {
    await new Promise<void>((resolve, reject) => {
      timeout = setTimeout(reject, 6000)
      if (source instanceof HTMLVideoElement) {
        source.muted = true
        source.playsInline = true
        source.preload = 'auto'
        source.onloadeddata = () => resolve()
      } else {
        source.onload = () => resolve()
      }
      source.onerror = reject
      source.src = url
    })
    const width = source instanceof HTMLVideoElement ? source.videoWidth : source.naturalWidth
    const height = source instanceof HTMLVideoElement ? source.videoHeight : source.naturalHeight
    if (!width || !height) return null
    const canvas = document.createElement('canvas')
    const scale = Math.min(1, 640 / Math.max(width, height))
    canvas.width = Math.max(1, Math.round(width * scale))
    canvas.height = Math.max(1, Math.round(height * scale))
    const context = canvas.getContext('2d')
    if (!context) return null
    context.fillStyle = '#171c28'
    context.fillRect(0, 0, canvas.width, canvas.height)
    context.drawImage(source, 0, 0, canvas.width, canvas.height)
    for (const quality of [0.8, 0.54, 0.32]) {
      const result = await new Promise<Blob | null>(resolve => canvas.toBlob(resolve, 'image/jpeg', quality))
      if (result && result.size <= 128 * 1024) return result
    }
  } catch {
    // An unsupported local codec should not prevent saving a valid file.
  } finally {
    clearTimeout(timeout)
    source.removeAttribute('src')
    if (source instanceof HTMLVideoElement) source.load()
    URL.revokeObjectURL(url)
  }
  return null
}
