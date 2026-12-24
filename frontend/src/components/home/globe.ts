// Coastlines sampled at 0.75° latitude from Natural Earth 1:110m land (public domain).
// Each row stores pairs of longitudes in degrees, from west to east, south pole first.
// https://www.naturalearthdata.com/downloads/110m-physical-vectors/110m-land/
import land from './land.json'

const radians = Math.PI / 180

function sampleEarth(compact: boolean) {
  const vertices: number[] = []
  const stride = compact ? 2 : 1
  for (let row = 0; row < land.length; row += stride) {
    const lat = ((row + 0.5) * 180 / land.length - 90) * radians
    const ring = Math.cos(lat)
    const spans = land[row]
    const count = Math.round(440 * ring / stride)
    let edge = 0
    for (let i = 0; i < count; i++) {
      const lng = (i + (row % (stride * 2) ? 0.5 : 0)) * 360 / count - 180
      while (edge < spans.length && spans[edge] < lng) edge++
      if (edge % 2) {
        vertices.push(ring * Math.sin(lng * radians), -Math.sin(lat), ring * Math.cos(lng * radians))
      }
    }
  }
  return new Float32Array(vertices)
}

// Orthographic projection. A single pixel buffer avoids thousands of tiny Canvas
// calls per frame. Interpolate coverage at each dot's edge for subpixel motion.
export function createGlobe(canvas: HTMLCanvasElement) {
  const ctx = canvas.getContext('2d')
  if (!ctx) return
  const compact = canvas.clientWidth < 540
  const vertices = sampleEarth(compact)
  let pixels: ImageData
  let colors: Uint32Array
  let daylightColors: Uint32Array
  let buffer: Uint32Array

  function resize(size: number, context: CanvasRenderingContext2D) {
    canvas.width = canvas.height = size
    pixels = context.createImageData(size, size)
    buffer = new Uint32Array(pixels.data.buffer)
    // The gradient is stationary as the globe rotates under the light.
    colors = new Uint32Array(size * 2)
    daylightColors = new Uint32Array(colors.length)
    for (let i = 0; i < colors.length; i++) {
      const t = Math.max(0, Math.min(1, (i / size - .14) / 1.22))
      colors[i] = Math.round(100 + 85 * t) | (Math.round(234 - 94 * t) << 8) | 0xff0000
      daylightColors[i] = Math.round(9 + 75 * t) | (Math.round(138 - 57 * t) << 8) | 0xdb0000
    }
  }

  return (angle: number, tilt: number, daylight: boolean) => {
    const width = canvas.clientWidth
    if (!width) return
    const size = Math.min(compact ? 960 : 1440, Math.round(width * Math.min(window.devicePixelRatio, 2)))
    if (!pixels || pixels.width !== size) resize(size, ctx)
    const palette = daylight ? daylightColors : colors
    const radius = size / 2
    const cos = Math.cos(angle)
    const sin = Math.sin(angle)
    const cosT = Math.cos(tilt)
    const sinT = Math.sin(tilt)
    const diameter = radius * (compact ? .009 : .0049)
    buffer.fill(0)
    for (let i = 0; i < vertices.length; i += 3) {
      const a = vertices[i]
      const b = vertices[i + 1]
      const c = vertices[i + 2]
      const depth = c * cos - a * sin
      const z = depth * cosT + b * sinT
      if (z < 0) continue
      const x = (1 + a * cos + c * sin) * radius
      const y = (1 + b * cosT - depth * sinT) * radius
      const half = diameter * (.32 + z * .23)
      const alpha = 255 * (.24 + (1 - z) * .68) * Math.min(1, z * 9)
      const color = palette[Math.floor(x + y * .5)]
      const left = Math.max(0, Math.floor(x - half))
      const right = Math.min(size, x + half)
      const bottom = Math.min(size, y + half)
      for (let py = Math.max(0, Math.floor(y - half)); py < bottom; py++) {
        const opacity = alpha * Math.min(1, py + 1 - y + half, y + half - py)
        for (let px = left; px < right; px++) {
          const index = py * size + px
          const coverage = opacity * Math.min(1, px + 1 - x + half, x + half - px)
          if (coverage > buffer[index] >>> 24) buffer[index] = color | (coverage << 24)
        }
      }
    }
    ctx.putImageData(pixels, 0, 0)
  }
}
