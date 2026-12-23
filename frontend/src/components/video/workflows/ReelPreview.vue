<template>
  <Teleport to="body">
    <dialog ref="panel" class="reel" aria-label="分镜预览" @cancel.prevent="emit('close')" @click.self="emit('close')">
      <div>
        <header><b>{{plan.name}}</b><small>配图预览 · {{plan.ratio}}</small><button aria-label="关闭预览" @click="emit('close')"><Icon name="x"/></button></header>
        <div class="screen" :style="{aspectRatio:ratio,'--ratio':ratio}">
          <PublicImage :src="imageOf(current)" alt="" :style="style"/>
          <p>{{current.caption}}</p>
        </div>
        <section>
          <button :aria-label="playing?'暂停':'播放'" @click="toggle">
            <svg v-if="playing" width="19" height="19" viewBox="0 0 24 24" stroke="currentColor" stroke-width="4"><path d="M8 4v16M16 4v16"/></svg>
            <Icon v-else name="play"/>
          </button>
          <input aria-label="预览时间" type="range" min="0" :max="total" step=".01" :value="time" @input="seek"/>
          <small>{{time.toFixed(1)}} / {{total}}s</small>
        </section>
        <footer><small>镜头 {{index+1}} / {{plan.shots.length}} · {{motions[current.motion]}}</small>
          <button @click="emit('use')">编辑工作流 <Icon name="arrowRight" size="sm"/></button>
        </footer>
      </div>
    </dialog>
  </Teleport>
</template>
<script setup lang="ts">
import {computed,onBeforeUnmount,onMounted,ref} from 'vue'
import Icon from '@/components/icons/Icon.vue'
import PublicImage from '@/components/common/PublicImage.vue'
import {motions,secondsOf,type Frame,type Plan} from './plan'
import {motionAt} from '../editor/timeline'
const props=defineProps<{plan:Plan;imageOf:(item:Frame)=>string}>()
const emit=defineEmits<{close:[];use:[]}>()
const panel=ref<HTMLDialogElement>()
const [w,h]=props.plan.ratio.split(':').map(Number)
const ratio=w/h
const playing=ref(false)
const time=ref(0)
const total=secondsOf(props.plan.shots)
const times=props.plan.shots.map((_,i)=>secondsOf(props.plan.shots.slice(0,i+1)))
const index=computed(()=>time.value>=total?times.length-1:times.findIndex(end=>end>time.value))
const current=computed(()=>props.plan.shots[index.value])
const style=computed(()=>{
  const item=current.value
  const transform=motionAt(item.motion,1-(times[index.value]-time.value)/item.seconds)
  return {transform:'scale('+transform.scale+')',opacity:transform.opacity}
})
let raf=0, start=0
function tick(){
  if(!playing.value)return
  time.value=Math.min(total,(performance.now()-start)/1000)
  if(time.value>=total)playing.value=false
  else raf=requestAnimationFrame(tick)
}
function toggle(){
  playing.value=!playing.value
  if(!playing.value){cancelAnimationFrame(raf);return}
  if(time.value>=total)time.value=0
  start=performance.now()-time.value*1000
  tick()
}
function seek(e:Event){
  time.value=(e.target as HTMLInputElement).valueAsNumber
  start=performance.now()-time.value*1000
}
onMounted(()=>{panel.value?.showModal();toggle()})
onBeforeUnmount(()=>{cancelAnimationFrame(raf);panel.value?.close()})
</script>
<style scoped>
.reel{margin:auto;width:min(930px,95vw);padding:0;background:var(--cr-panel, #10141e);color:var(--cr-ink, #f5f7ff);border:1px solid var(--cr-line, #344158);border-radius:18px;overflow:auto;max-height:94dvh}
.reel::backdrop{background:var(--cr-backdrop, #030610ce);backdrop-filter:blur(8px)}
header,section,footer,button{display:flex;align-items:center;gap:12px}header,section,footer{padding:14px 20px}header,footer{justify-content:space-between}
header b{min-width:0;overflow:hidden;white-space:nowrap;text-overflow:ellipsis}
header small{margin-left:auto}small{color:var(--cr-copy, #aab6ce);font-size:12px;white-space:nowrap}
.screen{position:relative;overflow:hidden;margin:auto;width:min(100%,calc(58dvh * var(--ratio)));background:black}
img{position:absolute;inset:0;width:100%;height:100%;object-fit:cover}
p{position:absolute;bottom:7%;inset-inline:6%;font-weight:600;font-size:clamp(13px,2vw,24px);color:white;text-align:center;text-shadow:0 1px 4px #000,0 1px 9px #000;overflow-wrap:anywhere}
input{min-width:40px;flex:1;accent-color:var(--cr-blue, #adbaff)}
button{font-size:13px;color:var(--cr-copy, #dbe4ff)}
footer{border-top:1px solid var(--cr-line, #2c3448);flex-wrap:wrap}
footer button{background:var(--cr-primary, #bdcaff);color:var(--cr-on-primary, #101828);padding:10px 15px;border-radius:9px;font-weight:600}
</style>
