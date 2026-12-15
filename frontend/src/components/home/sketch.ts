// One edge map per selection. Scrubbing only changes a CSS clip, never the pixels.
export function traceArtwork(canvas: HTMLCanvasElement, source: HTMLImageElement) {
  const ctx = canvas.getContext('2d', { willReadFrequently: true })
  if (!ctx || !source.naturalWidth) return
  const w = canvas.width = Math.min(source.naturalWidth, 1152)
  const h = canvas.height = Math.round(w * source.naturalHeight / source.naturalWidth)
  ctx.drawImage(source, 0, 0, w, h)
  const pixels = ctx.getImageData(0, 0, w, h)
  const data = pixels.data
  const tone = new Float32Array(w * h)
  for (let i = 0; i < tone.length; i++) {
    const k = i * 4
    tone[i] = (.26 * data[k] + .58 * data[k + 1] + .16 * data[k + 2]) / 255
  }
  for (let y = 1; y < h - 1; y++) {
    for (let x = 1; x < w - 1; x++) {
      const i = y * w + x
      const a = i - w, b = i + w
      const dx = tone[a+1] + 2*tone[i+1] + tone[b+1] - tone[a-1] - 2*tone[i-1] - tone[b-1]
      const dy = tone[b-1] + 2*tone[b] + tone[b+1] - tone[a-1] - 2*tone[a] - tone[a+1]
      const line = Math.min(1, Math.sqrt(dx*dx + dy*dy) * .98)
      const hatch = (x + y) % 6 === 0 ? .08 : 0
      const light = tone[i] * (.34 + hatch)
      data[i * 4] = 5 + 169 * line + light * 85
      data[i * 4 + 1] = 19 + 204 * line + light * 180
      data[i * 4 + 2] = 36 + 214 * line + light * 224
    }
  }
  ctx.putImageData(pixels, 0, 0)
}
