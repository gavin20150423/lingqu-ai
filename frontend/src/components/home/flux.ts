// Radial waves and two strands of light share a clock. A selection changes
// the wave's shape gradually, without resetting its phase or camera position.
export function createFlux(canvas: HTMLCanvasElement) {
  const ctx = canvas.getContext('2d')
  if (!ctx) return
  let width = 0, height = 0
  let time = 0, shape = 0
  let x = 0, y = 0
  let targetX = 0, targetY = 0
  const tau = 2 * Math.PI
  const color = [121, 233, 244]
  const accent = [121, 233, 244]
  const dust = Array.from({ length: 425 }, (_, i) => ({
    x: (i * .61803399) % 1, y: (i * .324718) % 1,
    size: .35 + .62 * Math.sin(i * 1.17) ** 4
  }))

  function resize() {
    if (!ctx) return
    const dpr = Math.min(devicePixelRatio, 1.6, 2600 / Math.max(1, canvas.clientWidth))
    width = canvas.clientWidth
    height = canvas.clientHeight
    canvas.width = Math.round(width * dpr)
    canvas.height = Math.round(height * dpr)
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0)
  }

  function draw(dt: number, index: number, hex: string) {
    if (!ctx || !width || !height) return
    const ease = dt ? 1 - Math.exp(-dt * 4.5) : 1
    time += dt
    shape += (index - shape) * ease
    x += (targetX - x) * ease
    y += (targetY - y) * ease
    for (let c = 0; c < 3; c++) {
      accent[c] = parseInt(hex.slice(c * 2 + 1, c * 2 + 3), 16)
      color[c] += (accent[c] - color[c]) * ease
    }
    const tint = 'rgb(' + color.map(Math.round).join(',') + ')'
    const blue = '#9084ff'
    const cx = width / 2, cy = height / 2
    const r = Math.min(width * .386, height * .285)
    ctx.clearRect(0, 0, width, height)
    ctx.save()
    ctx.translate(cx, cy)
    ctx.globalCompositeOperation = 'lighter'
    ctx.fillStyle = tint
    for (let i = 0; i < dust.length; i++) {
      const p = dust[i]
      const px = (p.x - .5) * width + Math.sin(i + time * .17) * 7 + x * 12
      const py = (p.y - .5) * height + Math.cos(i + time * .23) * 8 + y * 9
      ctx.globalAlpha = (.42 + .31 * Math.sin(time * 1.16 + i)) * (1 - Math.abs(py / cy))
      ctx.fillRect(px, py, p.size * 1.6, p.size * 1.6)
    }

    const density = width < 700 ? 42 : 65
    for (const side of [-1, 1]) {
      ctx.save()
      ctx.scale(side, 1)
      const span = Math.max(1, cx - r * .83)
      const grad = ctx.createLinearGradient(0, 0, cx, 0)
      grad.addColorStop(0, tint)
      grad.addColorStop(.48, side > 0 ? blue : tint)
      grad.addColorStop(1, side > 0 ? tint : blue)
      ctx.strokeStyle = grad
      ctx.fillStyle = grad
      const phase = time * .47 + 1.3 * side + shape * .35
      // Cubic lines bunch up at the crossings, creating a brighter optical caustic.
      for (let i = 0; i < density; i++) {
        const t = i / (density - 1)
        const alpha = Math.PI * t
        const start = r * (.02 + .26 * Math.sin(phase + alpha)) * side
        const high = r * (-2.05 + 2.55 * t + .54 * Math.sin(alpha * 2.2 + phase) + y * .59)
        const low = r * (2.35 - 3.1 * t + .69 * Math.cos(phase + alpha * 1.6))
        const end = r * (-.65 + 1.85 * t + .38 * Math.sin(phase + alpha * 1.5))
        const ax = r * .67
        const bx = ax + span * (.27 + .11 * x * side)
        const dx = ax + span * .76
        const ex = cx + 10
        ctx.globalAlpha = .12 + .43 * Math.pow(Math.abs(Math.cos(alpha + phase * .22)), 12)
        ctx.lineWidth = i % 7 === 0 ? .92 : .51
        ctx.beginPath()
        ctx.moveTo(ax, start)
        ctx.bezierCurveTo(bx, high, dx, low, ex, end)
        ctx.stroke()
        const u = 1 - ((time * .13 + i * .381966) % 1)
        const v = 1 - u
        const px = v*v*v*ax + 3*v*v*u*bx + 3*v*u*u*dx + u*u*u*ex
        const py = v*v*v*start + 3*v*v*u*high + 3*v*u*u*low + u*u*u*end
        ctx.globalAlpha = Math.sin(u * Math.PI) * .93
        ctx.beginPath()
        ctx.arc(px, py, i % 4 === 0 ? 1.85 : 1, 0, tau)
        ctx.fill()
      }
      ctx.restore()
    }

    const gradient = ctx.createLinearGradient(-r, -r * .65, r, r * .65)
    gradient.addColorStop(0, tint)
    gradient.addColorStop(.53, '#74caff')
    gradient.addColorStop(1, blue)
    ctx.strokeStyle = gradient
    // A twisted ribbon projected around the hub; front and rear filaments
    // exchange positions as the phase of the twist passes through them.
    const samples = 192
    const paths = width < 700 ? 40 : 58
    const base = time * .31
    const angles = []
    for (let j = 0; j <= samples; j++) {
      const a = j * tau / samples
      const twist = a * 3 + time * .8 + shape * .45
      angles.push({
        dx: Math.cos(a), dy: Math.sin(a),
        radius: 1 + .085 * Math.cos(a * 2 + base + shape) + .045 * Math.sin(a * 5 - base),
        sin: Math.sin(twist), cos: Math.cos(twist),
        skew: .1 * Math.sin(a * 2 - base)
      })
    }
    for (let i = 0; i < paths; i++) {
      const v = i * tau / paths
      const u = Math.cos(v + base)
      const w = Math.sin(v + base)
      ctx.globalAlpha = .1 + .45 * Math.pow(Math.abs(u), 14)
      ctx.lineWidth = .45 + .57 * Math.abs(w)
      ctx.beginPath()
      for (const a of angles) {
        const z = (u * a.cos - w * a.sin)
        const dr = .19 * u * a.sin + .09 * w * a.cos
        const scale = r * (a.radius + dr + a.skew * w)
        ctx.lineTo(scale * a.dx + r * x * .085 * z, scale * a.dy + r * y * .085 * z)
      }
      ctx.closePath()
      ctx.stroke()
    }
    ctx.setLineDash([1, 7])
    ctx.lineWidth = 1.6
    ctx.globalAlpha = .46
    ctx.lineDashOffset = -time * 6
    ctx.beginPath()
    ctx.ellipse(0, 0, r * 1.44, r * .83, -.37 + x * .05, 0, tau)
    ctx.stroke()
    ctx.restore()
  }

  return { draw, resize, point(px: number, py: number) { targetX = px; targetY = py } }
}
