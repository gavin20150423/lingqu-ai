<template>
  <div ref="host" class="published-film" :class="{player}">
    <img v-if="poster" :src="poster" :alt="item.title" :loading="hero||player?'eager':'lazy'"
      :fetchpriority="hero||player?'high':'auto'" decoding="async" @error="posterFallback"/>
    <template v-if="showMedia && source">
      <img v-if="source.image" :key="source.url" class="motion" :class="{ready}" :src="source.url"
        referrerpolicy="no-referrer" :alt="item.title" @load="ready=true" @error="fallback"/>
      <video v-else :key="source.url" ref="video" class="motion" :class="{ready:ready||player}"
        :src="source.url" :aria-label="item.title+' · '+item.author" :poster="poster"
        :controls="player" :muted="!player" :loop="!player&&!hero" :autoplay="!hero" playsinline preload="auto"
        @loadeddata="ready=true" @error="fallback" @ended="advance" @timeupdate="progress"/>
    </template>
    <span v-if="player && showMedia && !ready && source?.image" class="waiting"><i/>原片加载中</span>
    <span v-if="showMedia && !source && (player || !poster)" class="offline">原片暂时未加载</span>
  </div>
</template>
<script setup lang="ts">
import {ref,computed,watch,onMounted,onBeforeUnmount} from 'vue'
import type {PublishedExample} from './published'
import {posterFor} from './posters'
import {publicImage} from '@/utils/publicMedia'
import {filmSources} from './filmSources'
const props=defineProps<{item:PublishedExample;hero?:boolean;player?:boolean;hover?:boolean;active:boolean;paused?:boolean}>()
const emit=defineEmits<{advance:[];blocked:[];progress:[fraction:number]}>()
const host=ref<HTMLDivElement>()
const video=ref<HTMLVideoElement>()
const ready=ref(false)
const posterAttempt=ref(0)
const attempt=ref(0)
const visible=ref(false)
const foreground=ref(true)
const previewing=ref(false)
const still=computed(()=>posterFor(props.item.id,props.hero))
const poster=computed(()=>{
  if(!still.value || posterAttempt.value>1)return
  if(posterAttempt.value===1)return still.value
  const key='posters/'+(props.hero?'hero-':'')+props.item.id+'.webp'
  return publicImage(still.value,key)
})
function posterFallback(){
  posterAttempt.value=poster.value===still.value?2:1
}
const sources=computed(()=>filmSources(props.item,props.player?'player':props.hero?'hero':'hover'))
const source=computed(()=>sources.value[attempt.value])
const requested=computed(()=>props.active && foreground.value &&
  (props.player || (!poster.value && visible.value) || props.hover))
const heroPlaying=computed(()=>props.hero && props.active && !props.paused && visible.value && foreground.value)
// Keep the current frame and buffered data when the banner goes out of view.
const heroStarted=ref(false)
watch(heroPlaying,playing=>{if(playing)heroStarted.value=true})
const showMedia=computed(()=>props.hero ? heroStarted.value :
  props.active && (props.player || (requested.value && visible.value && previewing.value)))
function advance(){
  if(heroPlaying.value)emit('advance')
}
function progress(){
  const el=video.value
  if(props.hero && el?.duration)emit('progress',Math.min(1,el.currentTime/el.duration))
}
watch([video,heroPlaying],([el,playing])=>{
  if(!props.hero || !el)return
  if(!playing){el.pause();return}
  el.muted=true
  el.play()?.catch(err=>{
    if(el===video.value && heroPlaying.value && err.name==='NotAllowedError')emit('blocked')
  })
},{flush:'post'})
function fallback(){
  if(showMedia.value && source.value)attempt.value++
}
let observer:IntersectionObserver|undefined
let delay:number|undefined
let timeout:number|undefined
watch(sources,()=>{
  posterAttempt.value=0
  attempt.value=0
  ready.value=false
})
// Only grid previews need pointer intent. The featured video starts on visibility.
watch([requested,()=>props.item.id],([wanted])=>{
  if(props.hero)return
  clearTimeout(delay)
  previewing.value=false
  if(!props.player)attempt.value=0
  if(!wanted || props.player)return
  if(poster.value && (window.matchMedia?.('(prefers-reduced-motion: reduce)').matches ||
    (navigator as Navigator & {connection?:{saveData:boolean}}).connection?.saveData))return
  delay=window.setTimeout(()=>{previewing.value=true},140)
},{immediate:true})
watch([showMedia,source],([show])=>{
  ready.value=false
  if(!show)attempt.value=0
  if(props.hero)emit('progress',0)
},{immediate:true})
watch([showMedia,source,ready,heroPlaying],([show,media,loaded,playing])=>{
  clearTimeout(timeout)
  if(!show || loaded || (props.hero&&!playing))return
  if(media)timeout=window.setTimeout(fallback,media.timeoutMs)
  else if(playing)timeout=window.setTimeout(advance,5000)
},{immediate:true})
// A removed autoplay element may otherwise continue buffering (or playing audio)
// after the dialog closes. Release its network request when changing sources too.
function release(el?:HTMLVideoElement){
  if(!el?.hasAttribute('src'))return
  el.pause()
  el.removeAttribute('src')
  el.load()
}
watch(video,(_,previous)=>release(previous),{flush:'post'})
function onVisibility(){
  foreground.value=!document.hidden
  if(!foreground.value)video.value?.pause()
}
function observe(){
  observer?.disconnect()
  if(!host.value || (!props.hero && !props.player && poster.value && !props.hover))return
  if(typeof IntersectionObserver==='undefined'){visible.value=true;return}
  observer??=new IntersectionObserver(entries=>{
    visible.value=entries.some(entry=>entry.isIntersecting)
    if(!visible.value)video.value?.pause()
  })
  observer.observe(host.value)
}
watch([poster,()=>props.hover],observe,{flush:'post'})
watch([()=>props.player,()=>props.hover,poster],([player,hover,cover])=>{
  if(props.hero || player || hover || !cover) {
    onVisibility()
    document.addEventListener('visibilitychange',onVisibility)
  }else document.removeEventListener('visibilitychange',onVisibility)
},{immediate:true})
onMounted(observe)
onBeforeUnmount(()=>{
  clearTimeout(delay)
  clearTimeout(timeout)
  observer?.disconnect()
  document.removeEventListener('visibilitychange',onVisibility)
  release(video.value)
})
</script>
<style scoped>
.published-film{position:absolute;inset:0;background:#101725;overflow:hidden;display:grid;place-items:center}
video,img{display:block;position:absolute;inset:0;width:100%;height:100%;object-fit:cover}
.motion{opacity:0;transition:opacity .18s ease}
.motion.ready{opacity:1}
.published-film:not(.player) .motion{pointer-events:none}
.player{position:relative;aspect-ratio:16/9;max-height:60dvh;background:#060910}
.player video,.player img{object-fit:contain}
.waiting,.offline{font-size:12px;color:#dbe7fd;display:flex;align-items:center;gap:8px;z-index:1;padding:5px 10px;background:#060b14cc;border-radius:9px}
.waiting i{width:14px;height:14px;border-radius:50%;border:2px solid #52617a;border-top-color:white;animation:spin 1s linear infinite}
@keyframes spin{to{transform:rotate(360deg)}}
</style>
