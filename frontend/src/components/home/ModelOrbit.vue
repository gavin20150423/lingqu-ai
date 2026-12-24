<template>
  <div ref="stage" class="orbit-stage" :class="{ grabbing: dragging, moving: running }"
       @pointerdown="start" @pointermove="move" @pointerup="end" @pointercancel="cancel"
       @lostpointercapture="cancel" @pointerleave="away" @dragstart.prevent>
    <svg class="sky" aria-hidden="true" width="100%" height="100%">
      <defs>
        <linearGradient id="gemini" x2="1" y2="1">
          <stop stop-color="#ffba58"/><stop offset=".42" stop-color="#fe949d"/>
          <stop offset=".63" stop-color="#79acff"/><stop offset="1" stop-color="#79ffcd"/>
        </linearGradient>
      </defs>
    </svg>
    <canvas ref="dust" class="dust" aria-hidden="true"></canvas>
    <div ref="system" class="system">
      <div class="earth" aria-hidden="true">
        <canvas ref="surface"></canvas>
        <svg class="routes" viewBox="-1 -1 2 2" fill="none">
          <g v-for="i in 8" :key="i">
            <path stroke="#83eaff" stroke-width=".002" />
            <path class="glint" stroke="#c3faff" stroke-width=".0045" pathLength="1" :style="{ animationDelay: -i * .72 + 's' }" />
          </g>
        </svg>
      </div>
      <div v-for="i in 3" :key="i" class="ring" :class="'ring-' + i"><i></i></div>
      <div class="cloud">
        <button v-for="(point, i) in points" :key="i" type="button" class="node"
                :data-model="layout[i]"
                :class="[point.model.key, { chosen: selected && focus === i }]"
                :tabindex="i < models.length ? 0 : -1" :aria-label="point.model.name"
                :aria-pressed="selected === point.model.key" :aria-hidden="i >= models.length"
                @pointerenter="hover(i, $event)" @pointerleave="hover(-1, $event)"
                @focus="focusNode(i, $event)" @blur="stopHover" @click.stop="pick(i, $event)">
          <span class="tile"><ModelIcon :model="point.model.iconModel" size="67%" /></span>
          <small>{{ point.model.name }}</small>
        </button>
      </div>
    </div>
    <div ref="halo" class="halo" aria-hidden="true"></div>
    <div ref="wake" class="wake" aria-hidden="true"></div>
  </div>
</template>

<script setup lang="ts">
import { onMounted, onBeforeUnmount, ref, watch } from 'vue'
import ModelIcon from '@/components/common/ModelIcon.vue'
import { createGlobe } from './globe'
import { createDust } from './dust'

const props = defineProps<{
  running: boolean
  daylight: boolean
  selected: string
  models: readonly { key: string, name: string, iconModel: string }[]
}>()
const emit = defineEmits<{ select: [key: string], hold: [active: boolean], enter: [] }>()
const stage = ref<HTMLDivElement>()
const system = ref<HTMLDivElement>()
const dust = ref<HTMLCanvasElement>()
const surface = ref<HTMLCanvasElement>()
const halo = ref<HTMLElement>()
const wake = ref<HTMLElement>()
const dragging = ref(false)
const focus = ref(-1)
const clamp = (n: number, lo: number, hi: number) => Math.max(lo, Math.min(hi, n))

// Fibonacci lattice. Scramble the latitude order so keyboard-accessible models
// span the globe rather than clustering around one pole.
// Repeat each model at well-separated longitudes and latitudes.
const layout = [0, 1, 2, 3, 4, 5, 6, 0, 6, 0, 1, 6, 1, 4, 2, 4, 5, 4, 5, 0, 2, 3, 5, 1, 3, 2, 3, 6, 0, 1, 3, 2]
const count = layout.length
const points = Array.from({ length: count }, (_, i) => {
  const k = (i * 13) % count
  const y = 1 - (k + .5) * 2 / count
  return { model: props.models[layout[i]], a: k * 2.399963, y, radius: Math.sqrt(1 - y*y), x: 0, v: 0, z: 0 }
})
const links = [[0, 5], [4, 16], [3, 15], [6, 23], [9, 21], [12, 29], [19, 24], [20, 25]]
let paths: SVGPathElement[] = []
let nodes: HTMLButtonElement[] = []
let paint: ReturnType<typeof createGlobe>
let particles: ReturnType<typeof createDust>
let resize: ResizeObserver | undefined
let frame = 0
let lastTime = 0
let diameter = 0
let compact = false
let halfHeight = 0
let padX = 0
let padY = 0
let copy: HTMLElement | null = null
let near = false
let yaw = -1.55
let pitch = -.16
let speed = 0
let lift = 0
let pointerX = 0
let pointerY = 0
let driftX = 0
let driftY = 0
let hovered = -1
let steering: { yaw: number, pitch: number } | undefined
let gesture: { id: number, x: number, y: number, time: number, yaw: number, pitch: number } | undefined
let dragged = false

function draw() {
  if (!system.value || !diameter) return
  const angle = yaw + driftX * .28
  const tilt = pitch - driftY * .25
  const sin = Math.sin(tilt)
  const cos = Math.cos(tilt)
  const r = diameter / 2
  paint?.(angle, tilt, props.daylight)
  const px = near && props.running ? (pointerX + .5) * innerWidth : -300
  const py = near && props.running ? (pointerY + .5) * innerHeight : -300
  particles?.draw(angle, tilt, r, px, py, props.running, props.daylight)
  system.value.style.transform = `translate(-50%,-50%) translate3d(${driftX*22}px,${driftY*20}px,0)`
  points.forEach((p, i) => {
    const node = nodes[i]
    const depth = Math.cos(p.a + angle) * p.radius
    p.x = Math.sin(p.a + angle) * p.radius
    p.v = p.y * cos - depth * sin
    p.z = p.y * sin + depth * cos
    // Fade out icons under the live text, buttons and bottom guide.
    const radius = 1.09 + (i % 3) * .063
    const x = p.x * radius
    const y = p.v * radius
    const dx = Math.abs(x * r + driftX * 22)
    const dy = y * r + driftY * 20
    const gap = Math.max(dx - padX, Math.abs(dy) - padY)
    const dots = props.selected ? 1 : clamp(Math.max(dx - 50, Math.abs(dy - padY - 26) - 14) / 32, 0, 1)
    const guide = clamp(Math.max(dx - 116, halfHeight - dy - 82) / 35, 0, 1)
    const facing = clamp((p.z + .47) * 1.28, .13, 1)
    const visibility = clamp((gap - 12) / 34, 0, 1) * dots * guide
    const bright = hovered === i || (props.selected && focus.value === i)
    const alpha = bright ? 1 : visibility * facing * (compact && i >= 26 ? 0 : 1)
    const zoom = (.84 + p.z * .31) * (props.selected && focus.value === i ? 1.24 : 1)
    node.style.transform = `translate3d(${x*r}px,${y*r}px,0) translate(-50%,-50%) scale(${zoom})`
    node.style.opacity = alpha.toFixed(2)
    node.style.zIndex = bright ? '40' : String(Math.round(12 + p.z * 11))
    node.style.pointerEvents = alpha > .38 ? 'auto' : 'none'
  })
  links.forEach(([a,b], i) => {
    const p = points[a], q = points[b]
    const mx = (p.x + q.x) * .68
    const my = (p.v + q.v) * .68
    const d = `M${p.x} ${p.v} Q${mx} ${my} ${q.x} ${q.v}`
    const opacity = clamp((p.z + q.z + .15) * .76, .035, .86)
    paths[i*2].setAttribute('d', d)
    paths[i*2 + 1].setAttribute('d', d)
    paths[i*2].parentElement!.style.opacity = String(opacity)
  })
}

function animate(now: number) {
  const dt = lastTime ? Math.min((now - lastTime) / 1000, .05) : 0
  lastTime = now
  const ease = 1 - Math.exp(-6.8 * dt)
  if (steering) {
    yaw += (steering.yaw - yaw) * ease
    pitch += (steering.pitch - pitch) * ease
    if (Math.abs(steering.yaw - yaw) + Math.abs(steering.pitch - pitch) < .001) steering = undefined
  } else if (!gesture && hovered < 0 && (!props.selected || focus.value < 0)) {
    yaw += (.138 + speed) * dt
    pitch += lift * dt
    speed *= Math.exp(-2.85 * dt)
    lift *= Math.exp(-3.8 * dt)
    pitch += (-.18 - pitch) * .26 * dt
    driftX += (pointerX - driftX) * ease
    driftY += (pointerY - driftY) * ease
  }
  draw()
  frame = requestAnimationFrame(animate)
}

function sync() {
  cancelAnimationFrame(frame)
  lastTime = 0
  if (props.running) frame = requestAnimationFrame(animate)
  else {
    near = false
    cancel()
    draw()
  }
}

function aim(target: number, tilt: number) {
  const short = Math.atan2(Math.sin(target - yaw), Math.cos(target - yaw))
  speed = lift = 0
  if (props.running) steering = { yaw: yaw + short, pitch: tilt }
  else {
    steering = undefined
    yaw += short
    pitch = tilt
    draw()
  }
}

function reset() {
  aim(-1.55, -.16)
}
defineExpose({ reset })

function center(i: number) {
  const p = points[i]
  // Frame the chosen icon in the northern hemisphere above the central text.
  aim(-p.a - driftX * .28, Math.asin(p.y) + .87 + driftY * .25)
}

function stopHover() {
  hovered = -1
  emit('hold', !!gesture)
}
function hover(i: number, e: PointerEvent) {
  if (gesture || e.pointerType === 'touch' || steering) return
  hovered = i
  emit('hold', i !== -1)
}
function focusNode(i: number, e: FocusEvent) {
  if (!(e.target as Element).matches(':focus-visible')) return
  hovered = i
  emit('hold', true)
  center(i)
}
function pick(i: number, e: MouseEvent) {
  if (dragged && e.detail) return
  focus.value = i
  stopHover()
  emit('select', points[i].model.key)
}

function pulse(e: PointerEvent) {
  if (!props.running || !wake.value) return
  particles?.pulse(e.clientX, e.clientY)
  wake.value.style.left = e.clientX + 'px'
  wake.value.style.top = e.clientY + 'px'
  wake.value.animate?.([
    { opacity: .88, transform: 'translate(-50%,-50%) scale(.08)' },
    { opacity: 0, transform: 'translate(-50%,-50%) scale(1)' },
  ], { duration: 760, easing: 'ease-out' })
}

function start(e: PointerEvent) {
  if (!e.isPrimary || e.button !== 0 || !diameter) return
  dragged = false
  gesture = { id: e.pointerId, x: e.clientX, y: e.clientY, time: e.timeStamp, yaw, pitch }
  steering = undefined
  speed = lift = 0
  hovered = -1
  emit('hold', true)
  pulse(e)
}
function move(e: PointerEvent) {
  if (props.running && e.pointerType !== 'touch' && halo.value) {
    near = true
    pointerX = e.clientX / innerWidth - .5
    pointerY = e.clientY / innerHeight - .5
    halo.value.style.transform = `translate3d(${e.clientX}px,${e.clientY}px,0)`
  }
  if (!gesture) return
  if (e.pointerId !== gesture.id) return
  const dx = e.clientX - gesture.x
  const dy = e.clientY - gesture.y
  if (!dragged && Math.hypot(dx,dy) < 5) return
  if (!dragged) stage.value?.setPointerCapture?.(e.pointerId)
  dragging.value = dragged = true
  // Reserve a predominantly vertical touch for entering the gallery.
  if (e.pointerType === 'touch' && dy < 0 && -dy > Math.abs(dx) * 1.3) return
  const next = gesture.yaw + dx * 3.45 / diameter
  const tilt = clamp(gesture.pitch - dy * 2.65 / diameter, Math.min(gesture.pitch, -1.48), Math.max(gesture.pitch, 1.48))
  const rate = 1000 / Math.max(9, e.timeStamp - gesture.time)
  speed = clamp((next - yaw) * rate, -7, 7)
  lift = clamp((tilt - pitch) * rate, -4, 4)
  yaw = next
  pitch = tilt
  gesture.time = e.timeStamp
  if (!props.running) draw()
}
function end(e: PointerEvent) {
  if (!gesture || gesture.id !== e.pointerId) return
  const dy = gesture.y - e.clientY
  if (e.timeStamp - gesture.time > 85 || !props.running) speed = lift = 0
  if (e.pointerType === 'touch' && dy > 72 && dy > Math.abs(e.clientX - gesture.x) * 1.3) {
    speed = lift = 0
    steering = { yaw: gesture.yaw, pitch: gesture.pitch }
    emit('enter')
  } else if (!dragged && !(e.target as Element).closest('.node')) {
    if (props.selected) emit('select', '')
    else speed = e.clientX < innerWidth / 2 ? -2.3 : 2.3
  }
  if (dragged && props.selected) emit('select', '')
  cancel()
}
function cancel() {
  gesture = undefined
  dragging.value = false
  stopHover()
}
function away() {
  if (!dragging.value) cancel()
  near = false
  pointerX = pointerY = 0
}
watch(() => props.running, sync)
watch(() => props.daylight, () => {
  if (!props.running) draw()
})
watch(() => props.selected, key => {
  if (!key) {
    const wasCentered = focus.value >= 0
    focus.value = -1
    if (wasCentered && !dragged) aim(yaw, -.18)
    else if (!props.running) draw()
    return
  }
  // Only an explicit pick on the globe should steer the camera.
  if (points[focus.value]?.model.key === key) center(focus.value)
  else focus.value = -1
})
onMounted(() => {
  if (!surface.value || !stage.value || !system.value) return
  if (typeof CanvasRenderingContext2D !== 'undefined') {
    paint = createGlobe(surface.value)
    if (dust.value) particles = createDust(dust.value)
  }
  copy = stage.value.parentElement?.querySelector('.stage-copy') ?? null
  nodes = Array.from(stage.value.querySelectorAll('button'))
  paths = Array.from(stage.value.querySelectorAll('.routes path'))
  function measure() {
    diameter = system.value?.clientWidth || 0
    halfHeight = innerHeight / 2
    compact = innerWidth < 780
    padX = (copy?.offsetWidth ?? 0) / 2
    padY = (copy?.offsetHeight ?? 0) / 2
    if (stage.value) particles?.resize(stage.value.clientWidth, stage.value.clientHeight)
    draw()
  }
  if (typeof ResizeObserver !== 'undefined') {
    resize = new ResizeObserver(measure)
    resize.observe(system.value)
    resize.observe(stage.value)
    if (copy) resize.observe(copy)
  }
  measure()
  sync()
})
onBeforeUnmount(() => {
  resize?.disconnect()
  cancelAnimationFrame(frame)
})
</script>

<style scoped>
.orbit-stage, .sky, .earth, .earth::after, .routes, canvas, .cloud {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
}
.orbit-stage {
  cursor: grab;
  touch-action: pinch-zoom;
  user-select: none;
}
.sky, .dust { pointer-events: none; }
.dust { mask-image: radial-gradient(ellipse, black 46%, transparent 82%); }
.system {
  position: absolute;
  left: 50%;
  top: 50%;
  width: var(--diameter);
  aspect-ratio: 1;
  transform: translate(-50%,-50%);
  pointer-events: none;
}
.earth {
  border-radius: 50%;
  background:
    radial-gradient(closest-side, #040811 30%, #061422b8 68%, #11354c73 94%, #81c8ff57 100%),
    linear-gradient(135deg, #0577942e, #16214028 55%, #49348435);
  box-shadow: inset 8px 2px 55px #269aff3d, inset -10px 8px 32px #a493ff30,
    0 0 1px 1px #d0f7ffb5, -8px -7px 54px #47b7ff48, 9px 8px 80px #566eff38;
}
.earth::after {
  content: '';
  border-radius: inherit;
  background: radial-gradient(closest-side, #050b14f7 20%, #050c18ac 49%, transparent 88%);
  box-shadow: inset 1px 2px 8px #aceeff9e, inset -2px -2px 8px #adceff8f;
}
.glint { stroke-dasharray: .08 .92; animation: signal 3.6s linear infinite; }
@keyframes signal { to { stroke-dashoffset: -1; } }
.ring {
  position: absolute;
  inset: 21% -43%;
  transform: rotate(-23deg);
  border-radius: 50%;
  border: 1px solid #82d4f444;
  mask-image: radial-gradient(ellipse, transparent 26%, black 69%);
}
.ring-2 { inset: 14% -25%; border-color: #bca4fa40; transform: rotate(27deg); }
.ring-3 { inset: -10% 7%; border-color: #8bcbec47; transform: rotate(40deg); }
.ring i {
  position: absolute;
  width: 7%;
  height: 2px;
  offset-path: ellipse(50% 50% at center);
  offset-anchor: 100% 50%;
  background: linear-gradient(90deg, transparent, #59bfff 83%, #e3fbff);
  border-radius: 80% 0 0 80%;
  filter: drop-shadow(0 0 5px #5dbbff);
  animation: travel 9s -3.3s linear infinite;
}
.ring i::after {
  content: '';
  position: absolute;
  right: 0;
  top: -1px;
  width: 5px;
  height: 4px;
  border-radius: 100%;
  background: white;
  box-shadow: 0 0 8px 3px #6bdfff, 0 0 20px 5px #3f6aff;
}
.ring-2 i { animation-duration: 13s; animation-delay: -2.2s; filter: hue-rotate(36deg) drop-shadow(0 0 5px #c677ff); }
.ring-3 i { animation-duration: 7s; animation-delay: -3.3s; }
@keyframes travel { to { offset-distance: 100%; } }
.node {
  width: clamp(34px, calc(var(--diameter) * .078), 65px);
  position: absolute;
  left: 50%;
  top: 50%;
  aspect-ratio: 1;
  color: var(--color);
  pointer-events: auto;
  will-change: transform, opacity;
}
.tile {
  display: grid;
  place-items: center;
  width: 100%;
  height: 100%;
  border-radius: 28%;
  background:
    linear-gradient(145deg, #eeffff21, #20324311 50%),
    radial-gradient(ellipse at 50% 110%, color-mix(in srgb, var(--color) 25%, transparent), transparent 88%),
    #091521d9;
  border: 1px solid color-mix(in srgb, var(--color) 43%, transparent);
  box-shadow: 0 10px 30px #0104098c, inset 1px 1px 5px #c7dbff38, 0 0 20px color-mix(in srgb, var(--color) 18%, transparent);
  transition: transform .26s, border-color .26s, box-shadow .26s;
}
.node small {
  position: absolute;
  left: 50%;
  top: calc(100% + 9px);
  transform: translate(-50%, -3px);
  white-space: nowrap;
  opacity: 0;
  pointer-events: none;
  font: 12px var(--mono);
  text-shadow: 0 1px 5px black;
  transition: transform .22s, opacity .22s;
}
.node:is(:hover, :focus-visible, .chosen) .tile {
  transform: scale(1.18) translateY(-2px);
  box-shadow: 0 0 42px color-mix(in srgb, var(--color) 40%, transparent), inset 0 0 16px #ffffff26;
  border-color: var(--color);
}
.node:is(:hover, :focus-visible) small { opacity: 1; transform: translate(-50%, 14%); }
.halo, .wake {
  position: absolute;
  left: 0;
  top: 0;
  border-radius: 50%;
  width: 340px;
  height: 340px;
  pointer-events: none;
}
.halo {
  margin: -170px;
  transform: translate(-200%,-200%);
  background: radial-gradient(closest-side, #61dbff20, transparent);
  opacity: 0;
  transition: opacity .5s;
}
@media (hover:hover) {
  .moving:hover .halo { opacity: 1; }
}
.wake { opacity: 0; border: 1px solid #98eaff; box-shadow: inset 0 0 50px #56b9ff69; }
.grabbing, .grabbing .node { cursor: grabbing; }
.orbit-stage:not(.moving) :is(.ring i, .glint) { animation-play-state: paused; }
@media (prefers-reduced-motion: no-preference) {
  .earth, .cloud { animation: expand .95s cubic-bezier(.17,.71,.23,1) both; }
  .ring { animation: spin-in 1.15s cubic-bezier(.14,.69,.24,1) both; }
  @keyframes expand { from { scale: .65; opacity: .15; } }
  @keyframes spin-in { from { scale: .3; opacity: 0; rotate: -38deg; } }
}
</style>
