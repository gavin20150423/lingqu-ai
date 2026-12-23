<template>
  <section ref="panel" class="cinema" :inert="!active" :aria-hidden="!active" :aria-label="en ? 'Showreel' : '作品展映'"
           :class="{ ready, dragging: !!gesture }" @pointerdown="start" @pointermove="move" @pointerup="end" @pointercancel="end">
    <div class="backdrop" aria-hidden="true">
      <PublicImage v-for="(work, i) in works" :key="work.id" alt="" :src="artwork(i)" :class="{ lit: i === index }"/>
    </div>
    <div class="strip">
      <canvas ref="canvas" aria-hidden="true" @webglcontextlost.prevent="ready = false" @webglcontextrestored="setup" />
      <button v-for="(work, i) in works" :key="work.id" type="button" class="frame"
              :class="{ current: index === i }" :inert="Math.abs(i - index) > 1"
              :aria-label="work.title[lang]" :aria-current="i === index ? 'true' : undefined"
              :style="frameStyle(i)" @click="pick(i, $event)">
        <PublicImage :src="artwork(i)" alt="" draggable="false" @load="loadFrame(i, $event)" />
      </button>
    </div>

    <div :key="index" class="caption" aria-live="polite">
      <small>{{ work.kind[lang] }}</small>
      <h2>
        <span v-for="(letter, i) in work.title[lang]" :key="i" :style="{ '--i': i }">{{ letter }}</span>
      </h2>
      <p>{{ work.line[lang] }}</p>
    </div>
    <div class="counter">
      <span>0{{ index + 1 }}</span> / 0{{ works.length }}
      <div class="ticks">
        <button v-for="(item, i) in works" :key="item.id" type="button"
                :aria-label="item.title[lang]" :aria-current="i === index ? 'true' : undefined"
                @click="emit('select', i)"></button>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { createReel } from './reel'
import PublicImage from '@/components/common/PublicImage.vue'
import { works, artwork } from './works'

const props = defineProps<{ active: boolean, running: boolean, reduced: boolean, index: number, en: boolean }>()
const emit = defineEmits<{ step: [delta: number], select: [index: number] }>()
const lang = computed(() => props.en ? 1 : 0)
const work = computed(() => works[props.index])
const panel = ref<HTMLElement>()
const canvas = ref<HTMLCanvasElement>()
const ready = ref(false)
const gesture = shallowRef<{ x: number, y: number, id: number, from: number }>()
const scrub = ref(0)
let renderer: ReturnType<typeof createReel>
let frame = 0
let observer: ResizeObserver | undefined
let cursor = 0
let startIndex = 0
let began = 0
let elapsed = 0
let last = 0
let blocked = false
let cardWidth = 1

function frameStyle(i: number) {
  const d = i - props.index + scrub.value
  const angle = Math.max(-1.5, Math.min(1.5, d)) * Math.PI / 3
  const x = Math.sign(d) * (Math.sin(Math.abs(angle)) * .88 + Math.max(0, Math.abs(d) - 1))
  return {
    transform: `translate(${x * 100 - 50}%, ${d * 24.5 - 50}%) scaleX(${Math.max(.05, Math.cos(angle))})`,
    opacity: Math.max(0, 1 - Math.max(0, Math.abs(d) - 1)),
  }
}

function draw() {
  ready.value = !!renderer?.render(cursor, elapsed)
}
function measure() {
  if (!canvas.value || !panel.value) return
  const { clientWidth: width, clientHeight: height } = canvas.value
  cardWidth = panel.value.querySelector('.frame')?.clientWidth || 1
  if (!width || !height) return
  renderer?.resize(width, height, cardWidth)
  draw()
}
function loadFrame(i: number, event: Event) {
  renderer?.texture(i, event.target as HTMLImageElement)
}
function setup() {
  if (!canvas.value || typeof WebGL2RenderingContext === 'undefined') return
  renderer?.dispose()
  renderer = createReel(canvas.value, draw)
  panel.value?.querySelectorAll<HTMLImageElement>('.frame img').forEach((img, i) => {
    if (img.complete && img.naturalWidth) renderer?.texture(i, img)
  })
  measure()
}
function animate(now: number) {
  frame = 0
  if (last && props.running) elapsed += Math.min(50, now - last) / 1000
  last = now
  if (began && !gesture.value) {
    const progress = Math.min(1, Math.max(0, (now - began) / 730))
    const blend = 1 - (1 - progress) ** 4
    cursor = startIndex + (props.index - startIndex) * blend
    if (progress >= 1) began = 0
  }
  draw()
  if (props.active && (began || (props.running && renderer))) frame = requestAnimationFrame(animate)
}
function settle() {
  cancelAnimationFrame(frame)
  last = 0
  startIndex = cursor
  began = 0
  if (props.reduced || !props.active || Math.abs(cursor - props.index) > 2) cursor = props.index
  else if (cursor !== props.index) began = performance.now()
  if (props.active) frame = requestAnimationFrame(animate)
  else draw()
}
watch(() => [props.active, props.index, props.running], () => {
  cancel()
  settle()
})
function start(e: PointerEvent) {
  if (!e.isPrimary || e.button !== 0 || (e.target as HTMLElement).closest('.ticks')) return
  blocked = false
  gesture.value = { x: e.clientX, y: e.clientY, id: e.pointerId, from: cursor }
}
function move(e: PointerEvent) {
  const g = gesture.value
  if (!g || e.pointerId !== g.id) return
  const dx = g.x - e.clientX
  const dy = g.y - e.clientY
  const travel = Math.abs(dx) > Math.abs(dy) ? dx : 0
  if (!blocked && Math.max(Math.abs(dx), Math.abs(dy)) < 6) return
  if (!blocked) panel.value?.setPointerCapture?.(g.id)
  blocked = true
  cursor = Math.max(-.18, Math.min(works.length - .82, g.from + Math.max(-1, Math.min(1, travel / (cardWidth * .76)))))
  scrub.value = props.index - cursor
  if (!props.running) draw()
}
function end(e: PointerEvent) {
  const g = gesture.value
  if (!g || g.id !== e.pointerId) return
  const dx = g.x - e.clientX
  const dy = g.y - e.clientY
  const travel = Math.abs(dx) > Math.abs(dy) ? dx : 0
  if (e.type === 'pointerup' && Math.abs(travel) >= 34) emit('step', Math.sign(travel))
  cancel()
  settle()
}
function cancel() {
  gesture.value = undefined
  scrub.value = 0
}
function pick(i: number, e: MouseEvent) {
  if (blocked && e.detail) return
  if (props.index === i) emit('step', 1)
  else emit('select', i)
}
onMounted(() => {
  setup()
  if (canvas.value && typeof ResizeObserver !== 'undefined') {
    observer = new ResizeObserver(measure)
    observer.observe(canvas.value)
  }
})
onBeforeUnmount(() => {
  observer?.disconnect()
  cancelAnimationFrame(frame)
  renderer?.dispose()
})
</script>

<style scoped>
.cinema, .backdrop, .backdrop img, .backdrop::after, .strip, canvas { position: absolute; inset: 0; width: 100%; height: 100%; }
.cinema {
  isolation: isolate;
  --card: min(40vw, 68dvh);
  opacity: 0;
  pointer-events: none;
  user-select: none;
  touch-action: pinch-zoom;
  transition: opacity .3s;
}
.gallery .cinema { opacity: 1; transition-delay: .17s; pointer-events: auto; }
.lingqu-home[data-screen="3"] .strip, .lingqu-home[data-screen="4"] .strip {
  transform: translateY(-18%) scale(.92);
  transition: transform .38s ease, opacity .3s;
}
.backdrop { z-index: -1; overflow: hidden; }
.backdrop img { object-fit: cover; opacity: 0; transition: opacity .65s; }
.backdrop .lit { opacity: .34; }
.backdrop::after { content: ''; background: linear-gradient(#04090eda, #070b0f33 38%, #05090b55 59%, #05090ec9); }
.strip {
  transform: scale(.08) rotate(12deg);
  opacity: 0;
  transition: transform .34s cubic-bezier(.52,0,.78,.35), opacity .28s;
  cursor: grab;
}
.gallery .strip { opacity: 1; transform: none; transition: transform .58s .24s cubic-bezier(.23,.78,.16,1), opacity .18s .26s; }
.frame {
  position: absolute;
  top: 50%;
  left: 50%;
  width: var(--card);
  aspect-ratio: 16/9;
  transform-origin: center;
  transition: transform .72s cubic-bezier(.2,.77,.16,1), opacity .35s;
  background: transparent;
  cursor: pointer;
}
.frame img { width: 100%; height: 100%; pointer-events: none; }
.dragging .frame { transition: none; }
.dragging .strip, .dragging .frame { cursor: grabbing; }
.ready .frame img { visibility: hidden; }
.cinema:not(.ready) canvas { visibility: hidden; }
.caption, .counter {
  position: absolute;
  bottom: max(12%, 90px);
  opacity: 0;
  transition: opacity .15s;
}
.caption { left: var(--gutter); max-width: 65%; }
.gallery .caption, .gallery .counter { opacity: 1; transition-delay: .44s; }
.gallery .caption { animation: rise .45s both; }
.caption small { font-size: 13px; color: #d3e0e8; letter-spacing: .1em; }
.caption h2 { font-size: clamp(27px, 2.7vw, 50px); line-height: 1.3; font-weight: 600; margin: 12px 0 8px; }
.caption span { white-space: pre; display: inline-block; animation: rise .48s calc(var(--i) * 27ms) both; }
.caption p { font-size: 15px; color: #c1cfdb; }
.counter { right: var(--gutter); text-align: right; font: 14px var(--mono); color: #a7b8c5; }
.counter span { color: white; font-size: 32px; }
.ticks { display: flex; gap: 4px; align-items: center; }
.ticks button { display: grid; align-items: center; width: 24px; height: 30px; }
.ticks button::after { content: ''; height: 2px; background: #ffffff46; }
.ticks button[aria-current]::after, .ticks button:hover::after { background: #fff; }
@keyframes rise { from { transform: translateY(16px); opacity: 0; } }
@media (max-aspect-ratio: 1/1) {
  .cinema { --card: min(74vw, 57dvh); }
  .strip { top: -5%; }
  .caption { bottom: 19%; max-width: calc(100% - 2 * var(--gutter)); }
  .counter { right: auto; left: var(--gutter); bottom: var(--foot); text-align: left; }
  .counter span { font-size: 24px; }
  .caption h2 { margin: 6px 0; }
}
@media (max-height: 560px) and (orientation: landscape) {
  .cinema { --card: min(40vw, 61dvh); }
  .caption { bottom: var(--foot); }
  .caption h2 { font-size: 23px; margin: 0; }
  .caption p, .caption small { font-size: 12px; }
  .counter { bottom: 23%; }
}
@media (max-height: 640px) and (orientation: portrait) {
  .cinema { --card: min(74vw, 44dvh); }
  .strip { top: -8%; }
  .caption { bottom: 17%; }
  .caption h2 { margin: 2px 0; font-size: 22px; }
  .caption p { font-size: 13px; }
}
</style>
