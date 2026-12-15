<template>
  <section class="exhibit gateway" :aria-label="en ? 'Model API' : '模型接入'" :aria-hidden="!active" :inert="!active"
           :style="{ '--tint': shades[index] }" @pointermove="follow" @pointerleave="flux?.point(0, 0)">
    <div class="gateway-heading">
      <h2>{{ en ? 'One API, many models' : '一个接口，连接多种模型' }}</h2>
      <p>{{ en ? 'Choose a model family to explore its strengths.' : '选择模型，查看适用场景。' }}</p>
    </div>
    <div class="signal">
      <canvas ref="canvas" aria-hidden="true" />
      <div class="hub" aria-live="polite">
        <div :key="model.key" class="identity" :class="model.key">
          <span class="glyph"><ModelIcon :model="model.iconModel" size="100%" /></span>
          <h3>{{ model.name }}</h3>
          <p>{{ model.desc }}</p>
        </div>
      </div>
    </div>
    <div class="gateway-tools">
      <div class="providers" role="group" :aria-label="en ? 'Model families' : '选择模型系列'">
        <button v-for="(item, i) in models" :key="item.key" type="button" :class="item.key"
                :aria-label="item.name" :title="item.name" :aria-pressed="index === i" @click="emit('select', i)">
          <span class="glyph"><ModelIcon :model="item.iconModel" size="100%" /></span>
        </button>
      </div>
      <div class="connect">
        <button type="button" class="endpoint" :title="baseUrl" @click="copyToClipboard(baseUrl)"
                :aria-label="(en ? 'Copy API address ' : '复制接口地址 ') + baseUrl">
          <span>{{ baseUrl }}</span><Icon :name="copied ? 'check' : 'copy'" size="sm" />
        </button>
        <router-link class="cta" :to="authenticated ? '/keys' : '/login?redirect=/keys'"
                     :aria-haspopup="authenticated ? undefined : 'dialog'" @click.capture="emit('login', $event)">
          {{ en ? 'Get API key' : '获取 API 密钥' }} <Icon name="arrowRight" size="sm" />
        </router-link>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import Icon from '@/components/icons/Icon.vue'
import ModelIcon from '@/components/common/ModelIcon.vue'
import { useClipboard } from '@/composables/useClipboard'
import { createFlux } from './flux'

const props = defineProps<{
  active: boolean
  running: boolean
  en: boolean
  models: readonly { key: string, name: string, desc: string, iconModel: string }[]
  index: number
  authenticated: boolean
  baseUrl: string
}>()
const emit = defineEmits<{ select: [index: number], login: [event: MouseEvent] }>()
const model = computed(() => props.models[props.index])
const shades = ['#65f6cf', '#ff8853', '#ff96b4', '#d7ebff', '#7f9dff', '#c18fff', '#549fff']
const { copyToClipboard, copied } = useClipboard()
const canvas = ref<HTMLCanvasElement>()
let flux: ReturnType<typeof createFlux>
let frame = 0
let last = 0
let observer: ResizeObserver | undefined

function follow(event: PointerEvent) {
  if (props.running && event.pointerType === 'mouse') {
    flux?.point(event.clientX / innerWidth * 2 - 1, event.clientY / innerHeight * 2 - 1)
  }
}
function draw(time: number) {
  frame = 0
  if (!flux || !props.active) return
  const dt = last && props.running ? Math.min(.05, (time - last) / 1000) : 0
  last = time
  flux.draw(dt, props.index, shades[props.index])
  if (props.running) frame = requestAnimationFrame(draw)
}
function sync() {
  cancelAnimationFrame(frame)
  last = 0
  if (props.active && flux) draw(performance.now())
}
function resize() {
  flux?.resize()
  sync()
}
watch(() => [props.active, props.running], sync)
watch(() => props.index, () => { if (!props.running) sync() })
onMounted(() => {
  if (!canvas.value || typeof CanvasRenderingContext2D === 'undefined') return
  flux = createFlux(canvas.value)
  if (typeof ResizeObserver !== 'undefined') {
    observer = new ResizeObserver(resize)
    observer.observe(canvas.value)
  }
  resize()
})
onBeforeUnmount(() => {
  cancelAnimationFrame(frame)
  observer?.disconnect()
})
</script>

<style scoped>
.gateway {
  --orb: min(41dvh, 49vw);
  --node: clamp(43px, min(6dvh, 5vw), 66px);
  background: radial-gradient(ellipse at center, #102f4999 0%, #060c18b3 60%, #040910da);
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: clamp(22px, 3.8dvh, 48px);
  text-align: center;
  user-select: none;
}
.gateway-heading, .gateway-tools { position: relative; z-index: 1; }
.gateway .gateway-heading h2 { font-size: clamp(32px, min(4.1vw, 6.3dvh), 74px); }
.gateway-heading p { margin-top: 12px; color: #afc6d9; font-size: clamp(14px, 1.15vw, 19px); }
.signal { position: relative; width: 100%; height: var(--orb); display: grid; place-items: center; }
.signal::before {
  content: '';
  position: absolute;
  inset: -25% 0;
  background: radial-gradient(closest-side at 50% 50%, var(--tint), transparent);
  opacity: .14;
  mask-image: radial-gradient(ellipse, black, transparent 68%);
}
canvas {
  position: absolute;
  top: -37.5%;
  width: 100%;
  height: 175%;
  pointer-events: none;
  mask-image: linear-gradient(transparent, black 14% 86%, transparent);
}
.hub {
  width: calc(var(--orb) * .73);
  aspect-ratio: 1;
  border-radius: 50%;
  position: relative;
  display: grid;
  place-items: center;
  border: 1px solid #b7e7ff24;
  background: radial-gradient(circle at 48% 44%, #10263a, #051225 65%, #13375a);
  box-shadow: inset 0 0 26px #7edcff28, 0 0 38px #509bff47;
}
.identity { min-width: 0; display: grid; justify-items: center; width: 100%; animation: focus-in .45s cubic-bezier(.2,.8,.23,1); }
@keyframes focus-in { from { transform: scale(.86); opacity: .12; } }
.glyph { display: block; aspect-ratio: 1; }
.identity .glyph { width: calc(var(--orb) * .165); filter: drop-shadow(0 0 15px color-mix(in srgb, var(--tint) 45%, transparent)); }
.identity h3 {
  font-size: clamp(21px, calc(var(--orb) * .105), 48px);
  line-height: 1.25;
  font-weight: 650;
  letter-spacing: -.025em;
  margin: 4% 0 2%;
}
.identity p { font-size: clamp(11px, calc(var(--orb) * .04), 17px); color: #bdd1e4; max-width: 76%; text-wrap: balance; }
.gateway-tools { display: grid; justify-items: center; gap: clamp(16px, 3.3dvh, 42px); max-width: 92vw; }
.providers { display: flex; gap: clamp(8px, 1.3vw, 24px); }
.providers button {
  display: grid;
  place-items: center;
  width: var(--node);
  height: var(--node);
  border-radius: 28%;
  background: #0c1a2a;
  border: 1px solid #b1d4ff2e;
  transition: border-color .28s, transform .28s, box-shadow .28s, background .28s;
}
.providers .glyph { width: 55%; }
.providers button:is([aria-pressed="true"],:hover) {
  transform: translateY(-5px);
  background: color-mix(in srgb, var(--color) 13%, #0c1a2a);
  border-color: var(--color);
  box-shadow: 0 0 23px color-mix(in srgb, var(--color) 21%, transparent);
}
.connect { display: flex; align-items: center; gap: 16px; max-width: 100%; }
.endpoint {
  min-width: 0;
  height: clamp(44px, 6dvh, 56px);
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 16px;
  padding-inline: 20px;
  font: 14px var(--mono);
  border: 1px solid #91bcdf4d;
  border-radius: 11px;
  color: #cfe5f9;
  background: #04101ca3;
}
.endpoint span { max-width: 36vw; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.endpoint svg { color: #9adffb; flex-shrink: 0; }
.endpoint:hover { border-color: #a5daff9e; }
@media (max-aspect-ratio: 1/1), (max-width: 720px) {
  .gateway { --orb: min(69vw, 36dvh); --node: min(10.7vw, 53px); gap: 3.5dvh; }
  .gateway .gateway-heading h2 { font-size: clamp(22px, 7vw, 42px); }
  .gateway-heading p { margin-top: 9px; font-size: 14px; }
  .providers { gap: min(2.15vw, 14px); }
  .gateway-tools { gap: 2.7dvh; }
  .connect { flex-direction: column; gap: 6px; }
  .endpoint { height: 38px; font-size: 13px; background: none; border: 0; }
  .endpoint span { max-width: 74vw; }
  .gateway .cta { justify-content: center; min-width: 205px; }
}
@media (max-height: 700px) and (orientation: portrait) {
  .gateway { --orb: min(70vw, 32dvh); gap: 3.5dvh; }
  .gateway-tools { gap: 1dvh; }
  .gateway .cta { height: 37px; }
  .gateway-heading p { margin-top: 4px; font-size: 12px; }
  .identity p { font-size: 10px; max-width: 88%; }
  .gateway .gateway-heading h2 { font-size: min(7vw, 4.1dvh); }
}
@media (max-height: 600px) and (orientation: landscape) {
  .gateway { --node: min(5.3vw, 10dvh); --orb: min(37vw, 59dvh); }
  .signal { position: absolute; left: 0; width: 48%; }
  canvas { mask-image: linear-gradient(90deg, black 84%, transparent); }
  .gateway-heading, .gateway-tools { width: 45%; align-self: end; margin-right: 6vw; }
  .gateway .gateway-heading h2 { font-size: min(3.85vw, 7dvh); }
  .gateway-heading p { font-size: 12px; margin-top: 5px; }
  .providers { gap: 6px; }
  .connect { flex-direction: column; gap: 4px; }
  .endpoint { height: 32px; font-size: 12px; background: none; border: 0; }
  .gateway .cta { height: 36px; font-size: 13px; }
}
</style>
