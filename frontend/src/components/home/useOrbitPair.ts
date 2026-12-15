import { nextTick, ref, watch, type Ref } from 'vue'

type Source = {
  node: HTMLElement
  model: number
  x: number
  y: number
  size: number
  opacity: number
}

// Prefer the story's models, but never fly an icon across the headline or
// start a flight on the dark side after the user has rotated the globe.
export function pickSources(sources: Source[], center: number, preferred: number[], previous: number[]) {
  const used = new Set<number>()
  return preferred.map((model, side) => {
    let best: Source | undefined
    let top = -Infinity
    for (const s of sources) {
      if ((s.x - center) * (side ? 1 : -1) <= 0 || s.opacity < .38 || used.has(s.model)) continue
      const score = (s.model === model ? 3 : 0) + s.opacity + Math.abs(s.x - center) / center
        - (previous.includes(s.model) ? 2 : 0) - (previous[side] === s.model ? 4 : 0)
      if (score > top) {
        best = s
        top = score
      }
    }
    if (best) used.add(best.model)
    return best
  })
}

function capture(root: HTMLElement) {
  return Array.from(root.querySelectorAll<HTMLElement>('.node[data-model]'), node => {
    const box = node.getBoundingClientRect()
    return {
      node, model: Number(node.dataset.model), size: box.width, opacity: Number(node.style.opacity),
      x: box.left + box.width / 2, y: box.top + box.height / 2,
    }
  })
}

function fly(button: HTMLElement, source: Source, side: number) {
  const landing = button.querySelector<HTMLElement>('.landing')!
  const glyph = landing.querySelector<HTMLElement>('.glyph')!
  const trail = landing.querySelector<SVGElement>('.trail')!
  const box = landing.getBoundingClientRect()
  const x = source.x - box.left
  const y = source.y - box.top
  const end = box.width / 2
  // A low icon must clear the buttons horizontally before climbing to its slot.
  const lift = Math.min(105, Math.hypot(x - end, y - end) * .23)
  const below = y - end > box.width * 2
  const cx = below ? end + (x - end) * .14 : (x + end) / 2
  const cy = below ? end + (y - end) * .75 : Math.min(y, end) - lift
  const curve = `M ${x} ${y} Q ${cx} ${cy} ${end} ${end}`
  trail.querySelector('path')!.setAttribute('d', curve)
  const duration = 820 + side * 85
  const timing = { duration, easing: 'cubic-bezier(.34,.02,.18,1)' }
  const offsetPath = `path("${curve}")`
  return [
    source.node.animate([{ visibility: 'hidden' }, { visibility: 'hidden' }], duration),
    source.node.querySelector('.tile')!.animate([{ opacity: 0 }, { opacity: 1 }], {
      duration: 520, delay: duration, fill: 'backwards',
    }),
    glyph.animate([
      { offsetPath, offsetDistance: '0%', opacity: source.opacity },
      { offsetPath, offsetDistance: '100%', opacity: 1 },
    ], timing),
    glyph.animate([
      { transform: `scale(${source.size / box.width})` },
      { transform: `scale(1.16) rotate(${side ? 6 : -6}deg)`, offset: .47 },
      { transform: 'scale(1) rotate(0deg)' },
    ], { duration, easing: 'ease-in-out' }),
    trail.animate([{ strokeDashoffset: '.34' }, { strokeDashoffset: '-.66' }], timing),
    trail.animate([{ opacity: 0 }, { opacity: .88, offset: .34 }, { opacity: 0 }], duration),
    ...Array.from(button.querySelectorAll('.company, strong, .specialty'), (text, i) =>
      text.animate([
        { opacity: 0, transform: 'translateY(9px)' },
        { opacity: 1, transform: 'none' },
      ], { duration: 360, delay: duration - 55 + i * 70, easing: 'ease-out', fill: 'backwards' })),
  ]
}

export function useOrbitPair(sides: Ref<HTMLElement | undefined>, slide: Ref<number>, enabled: Ref<boolean>) {
  const featured = ref([0, 2])
  watch([sides, slide, enabled], ([root, scene, active], [lastRoot, lastScene], cleanup) => {
    if (!root) return
    const initial = root !== lastRoot
    const preferred = [scene, scene + 2]
    if (!initial && scene === lastScene) return
    if (!active || !root.offsetWidth || !root.animate) {
      featured.value = preferred
      return
    }

    const buttons = Array.from(root.querySelectorAll<HTMLElement>('.focus-model'))
    if (!buttons.length) return
    const outgoing = buttons.map((button, i) => button.animate(initial ? [{ opacity: 0 }, { opacity: 0 }] : [
      { opacity: 1 }, { opacity: 0, transform: `translateX(${i ? -18 : 18}px)` },
    ], { duration: initial ? 760 : 190, fill: 'forwards', easing: 'ease-in' }))
    let canceled = false
    const animations = [...outgoing]
    // A new viewport invalidates both ends of the measured paths.
    function finish() {
      canceled = true
      animations.forEach(animation => animation.cancel())
      window.removeEventListener('resize', finish)
    }
    window.addEventListener('resize', finish)
    cleanup(finish)
    outgoing[0].onfinish = async () => {
      if (canceled) return
      const nodes = capture(root.parentElement!)
      const sources = pickSources(nodes, innerWidth / 2, preferred, initial ? [] : featured.value)
      featured.value = sources.map((s, i) => s?.model ?? preferred[i])
      await nextTick()
      if (canceled) return
      outgoing.forEach(animation => animation.cancel())
      if (!root.offsetWidth) return
      sources.forEach((source, i) => {
        if (source) animations.push(...fly(buttons[i], source, i))
      })
    }
  }, { flush: 'post' })
  return featured
}
