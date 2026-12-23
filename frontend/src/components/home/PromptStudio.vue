<template>
  <section class="exhibit studio" :aria-label="en ? 'Behind the art' : '创作拆解'"
           :inert="!active" :aria-hidden="!active">
    <PublicImage :key="work.id" :src="artwork(index)" alt="" class="ambient" />
    <div class="studio-layout">
      <div class="work-title" aria-live="polite">
        <div class="art-meta">{{ en ? 'Behind the art' : '创作拆解' }} / {{ work.kind[lang] }}</div>
        <h2 :key="work.id">{{ work.title[lang] }}</h2>
      </div>
      <div class="projection">
        <div class="compare" :class="{ reveal: active && !interacted }" :style="{ '--split': split + '%' }"
             @pointerdown="start" @pointermove="scrub" @pointerup="finish" @pointercancel="drag = undefined">
          <div :key="work.id" class="image-layer">
            <PublicImage :src="artwork(index)" :alt="work.title[lang]" draggable="false" @load="trace" />
            <canvas ref="drawing" aria-hidden="true" />
          </div>
          <span class="label before" :class="{ faded: split < 20 }">{{ en ? 'Outline' : '线稿' }}</span>
          <span class="label after" :class="{ faded: split > 80 }">{{ en ? 'Artwork' : '成图' }}</span>
          <div class="scan" aria-hidden="true"><span><Icon name="chevronLeft" size="sm"/><Icon name="chevronRight" size="sm"/></span></div>
          <input v-model.number="split" type="range" @input="interacted = true" min="0" max="100" step="1"
                 :aria-label="en ? 'Compare outline and artwork' : '拖动对比线稿和成图'"
                 :aria-valuetext="en ? split + '% outline' : '线稿占比 ' + split + '%'" />
        </div>
        <div class="film">
          <button v-for="(item, i) in works" :key="item.id" type="button" :aria-label="item.title[lang]"
                  :aria-current="index === i ? 'true' : undefined" @click="emit('select', i)">
            <PublicImage :src="artwork(i)" draggable="false" alt="" />
          </button>
          <span class="drag-tip">
            <svg viewBox="0 0 24 20" fill="none" stroke="currentColor" aria-hidden="true">
              <path d="M12 1v18M7 6l-4 4 4 4M17 6l4 4-4 4"/>
            </svg>
            {{ en ? 'Drag to compare' : '拖动对比' }}
          </span>
        </div>
      </div>
      <div class="prompt-copy">
        <div class="prompt-heading">
          <span>{{ en ? 'Try this prompt' : '参考提示词' }}</span>
          <button type="button" @click="copyToClipboard(work.prompt[lang])">
            <Icon name="copy" size="sm" />{{ en ? 'Copy' : '复制' }}
          </button>
        </div>
        <p :key="work.id">{{ work.prompt[lang] }}</p>
        <router-link class="cta" :to="authenticated ? '/images' : '/login?redirect=/images'"
                     :aria-haspopup="authenticated ? undefined : 'dialog'" @click.capture="emit('login', $event)">
          {{ en ? 'Open image studio' : '进入图像创作' }} <Icon name="arrowRight" size="sm" />
        </router-link>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import Icon from '@/components/icons/Icon.vue'
import { useClipboard } from '@/composables/useClipboard'
import { works, artwork } from './works'
import { traceArtwork } from './sketch'
import PublicImage from '@/components/common/PublicImage.vue'

const props = defineProps<{ active: boolean, en: boolean, index: number, authenticated: boolean }>()
const emit = defineEmits<{ select: [index: number], login: [event: MouseEvent] }>()
const { copyToClipboard } = useClipboard()
const lang = computed(() => props.en ? 1 : 0)
const work = computed(() => works[props.index])
const drawing = ref<HTMLCanvasElement>()
const split = ref(37)
const interacted = ref(false)
watch(() => props.active, trace, { flush: 'post' })
watch(() => props.index, () => { interacted.value = true })
let drag: { id: number, x: number, y: number, axis?: 'x' | 'y' } | undefined

// Keep a native range for keyboard and assistive technology. On touch, commit
// only after the direction is known so swiping to the next page cannot move it.
function start(event: PointerEvent) {
  if (!event.isPrimary || event.button !== 0) {
    drag = undefined
    return
  }
  interacted.value = true
  const target = event.currentTarget as HTMLElement
  target.setPointerCapture?.(event.pointerId)
  drag = { id: event.pointerId, x: event.clientX, y: event.clientY }
}
function scrub(event: PointerEvent) {
  if (!drag || event.pointerId !== drag.id) return
  const dx = Math.abs(event.clientX - drag.x), dy = Math.abs(event.clientY - drag.y)
  if (!drag.axis && Math.max(dx, dy) > 6) drag.axis = dx >= dy ? 'x' : 'y'
  if (drag.axis === 'y' || (!drag.axis && event.type !== 'pointerup')) return
  const rect = (event.currentTarget as HTMLElement).getBoundingClientRect()
  if (!rect.width) return
  split.value = Math.max(0, Math.min(100, Math.round((event.clientX - rect.left) / rect.width * 100)))
}
function finish(event: PointerEvent) {
  scrub(event)
  drag = undefined
}

function trace() {
  // Defer the edge map while the visitor browses the gallery.
  const canvas = drawing.value
  const image = canvas?.parentElement?.querySelector('img')
  if (!props.active || !image?.naturalWidth || !canvas || canvas.dataset.ready) return
  traceArtwork(canvas, image)
  canvas.dataset.ready = 'true'
}
</script>

<style scoped>
.studio { display: grid; place-items: center; background: linear-gradient(105deg, #050e1bea 13%, #08102188 90%); }
.ambient {
  position: absolute;
  inset: -6%;
  width: 112%;
  height: 112%;
  max-width: none;
  z-index: -1;
  object-fit: cover;
  filter: blur(55px) saturate(1.4);
  opacity: .2;
  mask-image: linear-gradient(100deg, transparent, black);
  pointer-events: none;
}
.studio-layout {
  display: grid;
  width: min(86vw, 1510px);
  grid-template-columns: 32fr 61fr;
  column-gap: 7%;
  grid-template-rows: auto auto;
  align-content: center;
}
.work-title { align-self: end; }
.art-meta {
  display: flex;
  align-items: center;
  gap: 10px;
  font-size: 13px;
  font-weight: 500;
  letter-spacing: .09em;
  color: #a6ebff;
  margin-bottom: clamp(10px, 2dvh, 24px);
}
.art-meta::before {
  content: '';
  width: 25px;
  height: 1px;
  background: currentColor;
  box-shadow: 0 0 10px currentColor;
}
.work-title h2, .prompt-copy p { animation: ink .42s both; }
.prompt-copy { align-self: start; }
.prompt-heading {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-top: clamp(18px, 4.5dvh, 54px);
  padding-bottom: 8px;
  border-bottom: 1px solid #a2ddff38;
  color: #e3eff8;
  font-weight: 550;
  font-size: 15px;
}
.prompt-heading button { display: inline-flex; align-items: center; gap: 6px; font-size: 13px; color: #abeaff; padding: 6px 0 6px 12px; }
.prompt-heading button:hover { color: white; }
.prompt-copy p {
  margin: 14px 0 clamp(22px, 4.5dvh, 48px);
  font-size: clamp(15px, 1.16vw, 20px);
  line-height: 1.9;
  color: #b9cddd;
  text-wrap: pretty;
}
.projection {
  grid-column: 2;
  grid-row: 1/3;
  align-self: center;
  width: min(100%, 98dvh);
  justify-self: center;
  user-select: none;
  min-width: 0;
}
.compare {
  position: relative;
  isolation: isolate;
  cursor: ew-resize;
  touch-action: pinch-zoom;
  aspect-ratio: 16/9;
  border-radius: 15px;
  overflow: hidden;
  background: #04101c;
  box-shadow: 0 18px 80px #0005, 0 0 60px #71dfff14;
}
.compare::after {
  content: '';
  pointer-events: none;
  border-radius: inherit;
  position: absolute;
  inset: 0;
  border: 1px solid #baeaff56;
}
.image-layer, .compare canvas, .image-layer img, .compare input {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
}
.image-layer { animation: ink .38s both; }
.image-layer img { object-fit: cover; }
.compare canvas { clip-path: inset(0 calc(100% - var(--split)) 0 0); }
.compare input { opacity: 0; margin: 0; pointer-events: none; }
.compare:has(input:focus-visible) { outline: 2px solid #9fdfff; outline-offset: 5px; }
.label {
  position: absolute;
  top: 5%;
  font-size: 12px;
  letter-spacing: .05em;
  border-radius: 6px;
  padding: 4px 10px;
  background: #030d19a8;
  border: 1px solid #d5f3ff4f;
  backdrop-filter: blur(10px);
  transition: opacity .2s;
}
.faded { opacity: 0; }
.before { left: 3%; }
.after { right: 3%; }
.scan {
  position: absolute;
  height: 100%;
  width: 2px;
  left: var(--split);
  top: 0;
  transform: translateX(-50%);
  background: #e3fdff;
  box-shadow: 0 0 8px 1px #7eeaff, 0 0 34px 5px #38d9ff96;
}
.scan span {
  width: 44px;
  height: 44px;
  display: flex;
  align-items: center;
  justify-content: center;
  position: absolute;
  top: 50%;
  left: 50%;
  margin: -22px;
  border: 1px solid #d6fdff;
  border-radius: 50%;
  color: #eaffff;
  background: #0b3f56c7;
  backdrop-filter: blur(12px);
  transition: transform .24s;
}
.scan::before {
  content: '';
  position: absolute;
  width: 6px;
  left: -2px;
  height: 16%;
  background: linear-gradient(transparent, white, transparent);
  filter: blur(2px);
  animation: glimmer 3.4s ease-in-out infinite alternate;
}
@keyframes glimmer { from { top: 0; } to { top: 84%; } }
.reveal canvas { animation: develop 1.25s cubic-bezier(.22,.75,.2,1) both; }
.reveal .scan { animation: sweep 1.25s cubic-bezier(.22,.75,.2,1) both; }
@keyframes develop { 0%, 19% { clip-path: inset(0 9% 0 0); } 100% { clip-path: inset(0 calc(100% - var(--split)) 0 0); } }
@keyframes sweep { 0%, 19% { left: 91%; } 100% { left: var(--split); } }
.paused .scan::before, .paused .reveal canvas, .paused .reveal .scan,
.studio[aria-hidden="true"] .scan::before { animation-play-state: paused; }
.reduced .reveal canvas, .reduced .reveal .scan { animation: none; }
@media (prefers-reduced-motion: reduce) { .scan::before { animation: none; } }
.compare:hover .scan span { transform: scale(1.12); }
.compare:active .scan span { transform: scale(.94); }
.film { display: flex; align-items: center; gap: clamp(7px, .9vw, 17px); margin-top: clamp(13px, 2dvh, 24px); }
.film button { width: 12%; position: relative; aspect-ratio: 16/10; border-radius: 6px; overflow: hidden; opacity: .55; transition: opacity .25s, transform .3s; }
.film img { width: 100%; height: 100%; object-fit: cover; }
.film button[aria-current] { opacity: 1; outline: 2px solid #a2e5ff; outline-offset: 3px; }
.film button:hover { opacity: 1; transform: translateY(-3px); }
.drag-tip { display: flex; align-items: center; gap: 8px; margin-left: auto; color: #b1cbdc; font-size: 13px; }
.drag-tip svg { width: 21px; }
@keyframes ink { from { opacity: .3; transform: translateY(8px); } }
@media (max-aspect-ratio: 1/1), (max-width: 720px) and (orientation: portrait) {
  .studio-layout { width: min(87vw, 64dvh); grid-template-columns: 100%; row-gap: clamp(12px, 2.5dvh, 26px); }
  .projection { grid-column: auto; grid-row: auto; }
  .work-title { display: flex; flex-wrap: wrap; justify-content: space-between; align-items: center; }
  .studio .work-title .art-meta { order: 2; margin: 0; font-size: 12px; letter-spacing: .02em; }
  .work-title .art-meta::before { display: none; }
  .studio .work-title h2 { font-size: clamp(24px, min(8.8vw, 3.8dvh), 42px); }
  .prompt-heading { margin: 0; padding-bottom: 5px; font-size: 14px; }
  .prompt-copy p { font-size: clamp(13px, 1.85dvh, 17px); line-height: 1.68; margin: 9px 0 2.2dvh; }
  .film button { width: 15%; aspect-ratio: 16/11; }
  .film { justify-content: space-between; gap: 5px; }
  .drag-tip { display: none; }
  .compare { border-radius: 10px; }
  .label { padding: 2px 7px; font-size: 11px; }
  .scan span { width: 34px; height: 34px; margin: -17px; }
  .studio .prompt-copy .cta { width: 100%; justify-content: center; }
}
@media (min-aspect-ratio: 1/1) and (max-height: 600px) {
  .studio-layout { grid-template-columns: 40fr 55fr; column-gap: 5%; width: 88vw; }
  .prompt-heading { margin-top: 6px; font-size: 12px; padding-bottom: 0; }
  .studio .art-meta, .drag-tip { display: none; }
  .studio h2 { font-size: 26px; }
  .prompt-copy p { margin: 5px 0 10px; font-size: 12px; line-height: 1.5; }
  .studio .cta { height: 34px; font-size: 13px; }
  .film { margin-top: 10px; }
}
@media (max-height: 700px) and (orientation: portrait) {
  .studio-layout { width: min(85vw, 51dvh); row-gap: 10px; }
  .studio .work-title h2 { font-size: 23px; }
  .studio .work-title .art-meta { font-size: 10px; }
  .prompt-copy p { margin: 6px 0 10px; font-size: 12px; }
  .studio .prompt-copy .cta { height: 37px; }
  .film { margin-top: 10px; }
}
</style>
