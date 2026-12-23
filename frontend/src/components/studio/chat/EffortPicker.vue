<template>
  <div ref="wrap" class="effort-picker" @keydown.esc.stop.prevent="dismiss(true)" @focusout="leave">
    <button ref="trigger" type="button" class="effort-trigger" :disabled="disabled"
      :class="{ chosen: !!modelValue }" :aria-expanded="open" aria-haspopup="dialog"
      :aria-label="'思考强度，' + labels[selection]" :title="'思考强度 · ' + labels[selection]"
      @click="toggle" @keydown.down.prevent="show" @keydown.up.prevent="show">
      <span class="meter" aria-hidden="true"><i :style="{width:meter+'%'}"/></span>
      <span class="tag">思考强度</span>
      <span class="level">{{ labels[selection] }}</span>
      <Icon name="chevronDown" size="xs"/>
    </button>
    <Transition name="effort">
      <div v-if="open" class="effort-card" role="dialog" aria-label="思考强度"
        :class="{dragging:drag!==null,maximum:preview==='max'}" :style="{'--position':position+'%','--charge':charge,'--fraction':position/100}">
        <div class="readout">
          <strong :key="preview" :title="preview==='max'?'最高思考强度':labels[preview]">{{ labels[preview] }}</strong>
        </div>
        <button type="button" class="reset" title="恢复自动" aria-label="恢复自动思考强度" @click="reset">
          <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
            <path d="M4 4v5h5M4.6 8.2A8 8 0 1 1 4 14"/>
          </svg>
        </button>
        <div ref="slider" class="effort-slider" role="slider" tabindex="0" aria-label="思考强度"
          :aria-valuemin="0" :aria-valuemax="levels.length-1" :aria-valuenow="nearest"
          :aria-valuetext="labels[preview]" @keydown="navigate" @pointerdown="start"
          @pointermove="move" @pointerup="finish" @lostpointercapture="cancel" @pointercancel="cancel">
          <div class="track">
            <div class="fill">
              <div class="aurora"/>
              <div class="stars" aria-hidden="true">
                <i v-for="n in 30" :key="n" :style="{
                  left:((n*37)%97)+'%',top:(8+((n*47)%83))+'%',
                  animationDelay:-(n*.31)+'s',animationDuration:(1.35+(n%6)*.27)+'s'
                }"/>
              </div>
            </div>
            <div class="ticks" aria-hidden="true">
              <i v-for="(level,i) in levels" :key="level" :class="{passed:i/(levels.length-1)<=position/100}"/>
            </div>
          </div>
          <div class="handle-area"><div class="thumb"/></div>
        </div>
      </div>
    </Transition>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import type { ReasoningEffort } from '@/api/studioChat'
import Icon from '@/components/icons/Icon.vue'

const props = defineProps<{ modelValue?: ReasoningEffort; levels: ReasoningEffort[]; disabled: boolean }>()
const emit = defineEmits<{ 'update:modelValue': [value: ReasoningEffort | undefined] }>()
const labels = { auto:'自动', low:'低', medium:'中', high:'高', xhigh:'极高', max:'Ultra' }
const selection = computed(() => props.modelValue && props.levels.includes(props.modelValue) ? props.modelValue : 'auto')
const last = computed(() => Math.max(1,props.levels.length-1))
const selectedIndex = computed(() => selection.value==='auto' ? Math.min(1,props.levels.length-1) :
  props.levels.findIndex(level => level===selection.value))
const meter = computed(() => selection.value==='auto' ? 40 : 20+80*selectedIndex.value/last.value)
const wrap = ref<HTMLElement>()
const trigger = ref<HTMLButtonElement>()
const slider = ref<HTMLElement>()
const open = ref(false)
const drag = ref<number|null>(null)
const position = computed(() => 100*(drag.value ?? selectedIndex.value / last.value))
const nearest = computed(() => Math.round(position.value / 100 * last.value))
const preview = computed(() => drag.value===null ? selection.value : props.levels[nearest.value])
const charge = computed(() => props.levels.includes('max') ? Math.max(0,(position.value-76)/24) : 0)
let pointer: number | undefined
let startX = 0
let distance = 0
function cancel(){
  pointer=undefined
  drag.value=null
}
function dismiss(restore=false) {
  cancel()
  open.value=false
  if(restore) trigger.value?.focus()
}
function leave(event:FocusEvent){
  if(event.relatedTarget instanceof Node && !wrap.value?.contains(event.relatedTarget))dismiss()
}
function outside(event:PointerEvent){
  if(!wrap.value?.contains(event.target as Node))dismiss()
}
async function show(){
  open.value=true
  await nextTick()
  slider.value?.focus({preventScroll:true})
}
function toggle(){
  if(open.value)dismiss()
  else void show()
}
function reset(){
  cancel()
  emit('update:modelValue',undefined)
  slider.value?.focus({preventScroll:true})
}
function start(event:PointerEvent){
  if(event.button!==0 || pointer!==undefined || !slider.value)return
  event.preventDefault()
  slider.value.focus({preventScroll:true})
  const rect=slider.value.getBoundingClientRect()
  const radius=13
  startX=rect.left+radius
  distance=Math.max(1,rect.width-2*radius)
  pointer=event.pointerId
  slider.value.setPointerCapture(pointer)
  move(event)
}
function move(event:PointerEvent){
  if(pointer!==event.pointerId)return
  drag.value=Math.max(0,Math.min(1,(event.clientX-startX)/distance))
}
function finish(event:PointerEvent){
  if(pointer!==event.pointerId)return
  move(event)
  emit('update:modelValue',props.levels[nearest.value])
  cancel()
}
function navigate(event:KeyboardEvent){
  const index=selectedIndex.value
  const positions: Record<string,number> = {
    ArrowRight:index+1,ArrowUp:index+1,ArrowLeft:index-1,ArrowDown:index-1,
    Home:0,End:props.levels.length-1,PageUp:props.levels.length-1,PageDown:0
  }
  if(!Object.prototype.hasOwnProperty.call(positions,event.key))return
  event.preventDefault()
  cancel()
  emit('update:modelValue',props.levels[Math.max(0,Math.min(props.levels.length-1,positions[event.key]))])
}
watch(open,value=>{
  if(value) document.addEventListener('pointerdown',outside)
  else document.removeEventListener('pointerdown',outside)
})
watch(()=>[props.disabled,props.levels],()=>dismiss())
onBeforeUnmount(()=>document.removeEventListener('pointerdown',outside))
</script>

<style scoped>
.effort-picker { position:relative; flex:none; font-size:12px }
.effort-trigger,.reset { display:flex; align-items:center; justify-content:center; white-space:nowrap }
.effort-trigger { padding:0 10px; height:34px; gap:7px; border:1px solid var(--cr-line, #30394b); color:var(--cr-copy, #c9d1e4); background:var(--cr-panel, #1d2432); border-radius:10px }
.effort-trigger:hover,.effort-trigger[aria-expanded=true] { background:var(--cr-active, #263246); border-color:var(--cr-active-line, #475b7b) }
.effort-trigger .level { color:var(--cr-muted, #9caec6) }
.chosen .level { color:var(--cr-blue-deep, #b2d9ff) }
.meter { display:block; width:20px; height:6px; border-radius:6px; background:var(--cr-control-line, #434f63); overflow:hidden }
.meter i { display:block; height:100%; border-radius:inherit; background:var(--cr-muted, #818c9e); transition:width .2s }
.chosen .meter i { background:linear-gradient(90deg,#3b91ff,#a884ff) }
.effort-card {
  position:absolute; bottom:calc(100% + 11px); left:50%; translate:-50% 0; z-index:10;
  width:min(256px,86vw); padding:8px 13px 10px; user-select:none;
  border-radius:16px; border:1px solid var(--cr-line, #343e52); background:linear-gradient(145deg,var(--cr-panel, #1d2432),var(--cr-panel, #151b28));
  box-shadow:0 10px 28px var(--cr-line, #03061166),0 2px 6px var(--cr-shadow-raised, #03061140),inset 0 1px 0 var(--cr-shadow-raised, #ffffff06); transform-origin:50% 100%;
}
.readout { display:grid; place-items:center; height:24px }
.readout strong { font-size:13px; color:var(--cr-blue, #a6d7ff); font-weight:600; line-height:20px; animation:label-in .14s ease-out }
.maximum .readout strong { color:var(--cr-violet, #cbb2ff); text-shadow:0 0 12px #a579ff55 }
.reset { position:absolute; top:6px; right:8px; width:28px; height:28px; border-radius:9px; color:var(--cr-subtle, #98a7bf) }
.reset:hover,.reset:focus-visible { color:var(--cr-blue, #deedff); background:var(--cr-hover, #2a3549) }
.reset:active svg { transform:rotate(-60deg) }
.reset svg { transition:transform .2s }
.effort-slider { position:relative; height:34px; margin-top:3px; cursor:grab; touch-action:none; border-radius:18px; outline:none; -webkit-tap-highlight-color:transparent }
.effort-slider:focus-visible { outline:2px solid var(--cr-focus, #70afff); outline-offset:1px }
.track { position:absolute; inset:6px 0; border-radius:16px; background:var(--cr-line, #303b50); overflow:hidden; box-shadow:inset 0 1px 3px var(--cr-line, #080d1a40) }
.fill { position:absolute; inset:0; background:linear-gradient(95deg,#3068d5,#53afff); clip-path:inset(0 calc((100% - 26px) * (1 - var(--fraction)) + 13px) 0 0); transition:clip-path .24s cubic-bezier(.18,.78,.24,1) }
.aurora,.stars,.aurora:after { position:absolute; inset:0; opacity:var(--charge); transition:opacity .23s; pointer-events:none }
.aurora { background:linear-gradient(112deg,#2442cc 0%,#4943f4 27%,#9e6aff 58%,#8243ff 82%,#b15bff); overflow:hidden }
.aurora:after { content:''; inset:-55% -10%; background:radial-gradient(ellipse 25% 65% at 45% 60%,#eed0ff77,transparent 100%),radial-gradient(ellipse 23% 60% at 79% 48%,#3814ff8a,transparent); animation:shimmer 3.8s ease-in-out infinite alternate }
.stars i { position:absolute; width:1.6px; height:1.6px; background:white; border-radius:50%; box-shadow:0 0 4px #fff; animation:glitter 1.9s ease-in-out infinite alternate }
.stars i:nth-child(5n) { width:3px; height:3px; box-shadow:0 0 5px 1px #e8c7ff; clip-path:polygon(50% 0,63% 38%,100% 50%,63% 62%,50% 100%,37% 62%,0 50%,37% 38%) }
.ticks,.handle-area { position:absolute; inset:0 13px; pointer-events:none }
.ticks { display:flex; align-items:center; justify-content:space-between }
.ticks i { width:4px; height:4px; border-radius:50%; background:var(--cr-line-strong, #72819b) }
.ticks .passed { background:#ffffff55 }
.thumb { position:absolute; top:50%; left:var(--position); width:25px; height:25px; translate:-50% -50%; background:linear-gradient(#f7fbff,#dae7fb); border-radius:50%; border:1px solid #eaf1ff; box-shadow:0 1px 5px #03081566; transition:left .24s cubic-bezier(.17,.82,.2,1.13),box-shadow .18s,scale .18s }
.dragging .effort-slider { cursor:grabbing }
.dragging .thumb { transition:left 0s,scale .18s; scale:1.1; box-shadow:0 0 0 5px #78b6fc33,0 2px 6px #173a6940 }
.dragging .fill,.dragging .aurora,.dragging .stars { transition:none }
.effort-card:not(.dragging,.maximum) .stars i,.effort-card:not(.dragging,.maximum) .aurora:after { animation-play-state:paused }
.maximum .thumb { box-shadow:0 0 0 2px #b4a3ff47,0 2px 9px #561ffa52 }
.effort-enter-active,.effort-leave-active { transition:opacity .14s,transform .14s }
.effort-enter-from,.effort-leave-to { opacity:0; transform:translateY(6px) scale(.96) }
@keyframes label-in { from { opacity:.65; transform:translateY(2px) } }
@keyframes shimmer { from { transform:translateX(-15%) } to { transform:translateX(15%) } }
@keyframes glitter { 0% { opacity:.14;transform:translate(-4px,3px) scale(.55) } 58% { opacity:1 } 100% { opacity:.3;transform:translate(5px,-4px) scale(1.15) } }
@media(max-width:760px){.tag{display:none}.effort-trigger{gap:5px;padding:0 8px}.effort-card{left:50%; translate:-38% 0}}
@media(max-width:405px){.effort-trigger{padding:0 6px}.effort-trigger .meter{display:none}.effort-card{translate:-35% 0}}
@media(prefers-reduced-motion:reduce){.effort-picker *,.effort-picker *:after{transition:none!important;animation:none!important}}
</style>
