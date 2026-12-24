// Rotate a cloud of dust around the same axis as the globe. The trail length
// follows the angular velocity, including the short impulse after a drag.
export function createDust(canvas: HTMLCanvasElement) {
  const ctx = canvas.getContext('2d')
  if (!ctx) return
  const count = innerWidth < 780 ? 180 : 480
  const dots = Array.from({ length: count }, (_, i) => {
    const y = (i + .5) * 2 / count - 1
    const radius = Math.sqrt(1 - y * y)
    const a = i * 2.399963
    const h = 1.02 + Math.pow((i * 373 % count) / count, 2) * .92
    return { x: h * radius * Math.sin(a), z: h * radius * Math.cos(a), y: h * y, u: 0, v: 0 }
  })
  let width = 0
  let height = 0
  let last = 0
  let wake = -Infinity
  let originX = 0
  let originY = 0
  function pulse(x: number, y: number) {
    wake = performance.now()
    originX = x
    originY = y
  }
  function resize(w: number, h: number) {
    if (!ctx) return
    width = w
    height = h
    const dpr = Math.min(1.5, devicePixelRatio)
    canvas.width = Math.round(w * dpr)
    canvas.height = Math.round(h * dpr)
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0)
    last = 0
  }
  function draw(angle: number, tilt: number, r: number, px: number, py: number, moving: boolean, daylight: boolean) {
    if (!ctx) return
    const now = performance.now()
    const elapsed = (now - wake) / 970
    const streak = last && moving ? Math.min(2.7, 44 / Math.max(1, now - last)) : 0
    last = now
    const sin = Math.sin(angle), cos = Math.cos(angle)
    const sinT = Math.sin(tilt), cosT = Math.cos(tilt)
    ctx.clearRect(0, 0, width, height)
    ctx.lineCap = 'round'
    const primary = daylight ? '#588de6' : '#baedff'
    const secondary = daylight ? '#9171ed' : '#bbafff'
    dots.forEach((p, i) => {
      const depth = p.z * cos - p.x * sin
      const z = depth * cosT + p.y * sinT
      const u = p.x * cos + p.z * sin
      const v = p.y * cosT - depth * sinT
      let x = width / 2 + r * u
      let y = height / 2 + r * v
      const dx = x - px, dy = y - py
      const push = Math.max(0, 1 - (dx*dx + dy*dy) / 18000)
      x += dx * push * push * .85
      y += dy * push * push * .85
      let glow = 0
      if (elapsed < 1 && moving) {
        const sx = x - originX, sy = y - originY
        const d = Math.sqrt(sx*sx + sy*sy)
        glow = Math.max(0, 1 - Math.abs(d - r * 2.8 * elapsed) / 110) * (1 - elapsed)
        x += sx * glow * .21
        y += sy * glow * .21
      }
      const alpha = (.34 + .13 * z + glow + push * .65) * Math.min(1, Math.max(0, (u*u + v*v - .78) * 4))
      if (alpha > 0 && y > 0 && y < height) {
        ctx.globalAlpha = Math.min(1, alpha)
        ctx.strokeStyle = i % 4 ? primary : secondary
        ctx.lineWidth = .7 + (i % 5) * .25 + glow
        ctx.beginPath()
        ctx.moveTo(x, y)
        ctx.lineTo(x - (x - p.u) * streak - .2, y - (y - p.v) * streak)
        ctx.stroke()
      }
      p.u = x
      p.v = y
    })
  }
  return { pulse, resize, draw }
}
