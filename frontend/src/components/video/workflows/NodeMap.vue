<template>
  <div ref="host" class="node-map" role="group" aria-label="工作流画布" tabindex="0"
    :class="{moving: gesture, animating}" @keydown="keyboard">
    <div class="field" ref="field" :style="grid"
      @pointerdown="start" @pointermove="move" @pointerup="finish"
      @pointercancel="cancel" @lostpointercapture="cancel" @wheel.prevent="wheel">
      <div class="world" :style="{transform:'translate('+view.x+'px,'+view.y+'px) scale('+view.k+')'}">
        <svg class="wires" aria-hidden="true">
          <path v-if="wires.background" :d="wires.background"/>
          <path v-if="wires.active" class="wire-on" :d="wires.active"/>
          <path v-if="wires.active" class="wire-motion" :d="wires.active"/>
        </svg>
        <button v-for="row in visible" :key="row.node.id" type="button"
          class="unit" :class="[row.kind,{current:row.node.id===selected}]"
          :aria-pressed="selected===row.node.id" :data-node="row.node.id"
          :title="[row.node.label,row.node.title,row.node.detail].filter(Boolean).join(' · ')"
          :style="{left:row.point.x+'px',top:row.point.y+'px',width:card.width+'px',height:card.height+'px'}"
          @click="keyboardSelect($event,row.node.id)" @focus="focusVisible($event,row.node.id)">
          <i v-if="row.incoming" class="port input-port"/>
          <img v-if="row.cover" :src="row.cover" draggable="false" alt="" @error="onImageError(row.cover)"/>
          <span v-else class="glyph">
            <svg viewBox="0 0 24 24">
              <path v-if="row.kind==='start'" d="M4 6h5m4 0h7M4 12h9m4 0h3M4 18h2m4 0h10M9 4v4m8 2v4M7 16v4"/>
              <path v-else-if="row.kind==='end'" d="M4 12v6a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-6m-8 3V3m-4 4 4-4 4 4"/>
              <path v-else-if="row.kind==='shot'" d="M3 6h13v12H3zM16 10l5-3v10l-5-3"/>
              <path v-else d="m12 2 9 5-9 5-9-5zM3 12l9 5 9-5M3 17l9 5 9-5"/>
            </svg>
          </span>
          <span class="text">
            <small>{{row.node.label || labels[row.kind]}}</small>
            <b>{{row.node.title}}</b>
            <span v-if="row.node.detail">{{row.node.detail}}</span>
          </span>
          <i v-if="row.outgoing" class="port output-port"/>
        </button>
      </div>
    </div>
    <div v-if="!nodes.length" class="empty">添加镜头或导入工作流即可查看节点</div>
    <div class="info">{{nodes.length}} 个节点 <span>·</span> {{layout.links.length}} 条连线</div>
    <button class="arrange" type="button" title="恢复节点自动布局" :disabled="!nodes.length" @click="resetLayout">
      <svg viewBox="0 0 24 24"><path d="M3 4h6v6H3zM15 4h6v6h-6zM3 14h6v6H3zM15 14h6v6h-6z"/></svg>自动排列
    </button>
    <nav aria-label="画布视图">
      <button type="button" title="缩小" :disabled="view.k<=minZoom" @click="zoom(view.k/1.2)">
        <svg viewBox="0 0 24 24"><path d="M5 12h14"/></svg>
      </button>
      <button class="amount" type="button" title="恢复到 100%" @click="zoom(1)">{{Math.round(view.k*100)}}%</button>
      <button type="button" title="放大" :disabled="view.k>=maxZoom" @click="zoom(view.k*1.2)">
        <svg viewBox="0 0 24 24"><path d="M5 12h14M12 5v14"/></svg>
      </button>
      <i/>
      <button type="button" title="显示全部节点" @click="fitView">
        <svg viewBox="0 0 24 24"><path d="M3 9V4h5M16 4h5v5M3 15v5h5m8 0h5v-5M8 9h8v6H8z"/></svg>
      </button>
      <button type="button" title="定位选中节点" :disabled="!points.has(selected)" @click="focusNode()">
        <svg viewBox="0 0 24 24"><circle cx="12" cy="12" r="7"/><circle cx="12" cy="12" r="2"/><path d="M12 2v3m0 14v3M2 12h3m14 0h3"/></svg>
      </button>
    </nav>
    <small class="help">拖动平移 · 滚轮缩放</small>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, shallowRef, watch } from 'vue'
import { boundsOf, card, connector, layoutNodes, type MapNode, type Point } from './nodeLayout'

const props = defineProps<{nodes:MapNode[]; selected:string}>()
const emit = defineEmits<{select:[id:string]}>()
const labels = { start:'全局设置', shot:'分镜', end:'输出', source:'工作流节点' }
const host = ref<HTMLDivElement>()
const field = ref<HTMLDivElement>()
const width = ref(0)
const height = ref(0)
const view = reactive({x:0,y:0,k:1})
const maxZoom = 2.5
const points = ref(new Map<string,Point>())
const layout = shallowRef(layoutNodes([]))
const failed = reactive(new Set<string>())
const animating = ref(false)
const center = computed(()=>({x:width.value/2,y:height.value/2 - 6}))
const grid = computed(()=>{
  const pitch = view.k * 22
  return {
    backgroundPosition: view.x+'px '+view.y+'px',
    backgroundSize: (pitch<11 ? 22 : pitch)+'px '+(pitch<11 ? 22 : pitch)+'px'
  }
})
const bounds = computed(()=>boundsOf(points.value))
const fitZoom = computed(()=>Math.min(1.1,Math.max(32,width.value-54)/bounds.value.width,
  Math.max(32,height.value-126)/bounds.value.height))
const minZoom = computed(()=>Math.min(0.26,fitZoom.value))

// Never load external URLs referenced by imported files.
function preview(value?:string) {
  if (!value || failed.has(value)) return
  if (/^data:image\/(?:png|jpeg|webp);base64,/i.test(value)) return value
  try {
    const url = new URL(value, location.href)
    if (url.origin===location.origin && !url.username && !url.password &&
       (url.protocol==='blob:' || url.pathname.startsWith('/brand/'))) {
      return failed.has(url.href) ? undefined : url.href
    }
  } catch { /* Render the fallback glyph. */ }
}
function onImageError(url?:string) {
  if (url) failed.add(url)
}
const cards = computed(()=>props.nodes.map(node=>{
  const entry = layout.value.entries.get(node.id)
  const incoming=!!entry?.incoming.length
  const outgoing=!!entry?.outgoing.length
  const kind = node.kind ?? (incoming && !outgoing ? 'end' : 'source')
  return { node, kind, incoming, outgoing, cover:preview(node.image) }
}))
const visible = computed(()=>{
  const list = []
  for (const item of cards.value) {
    const point = points.value.get(item.node.id)
    if (!point) continue
    if (cards.value.length>70) {
      const x = point.x*view.k+view.x
      const y = point.y*view.k+view.y
      if (x>width.value+200 || y>height.value+180 ||
          x+card.width*view.k < -200 || y+card.height*view.k < -180) continue
    }
    list.push({...item,point})
  }
  return list
})
const wires = computed(()=>{
  const active:string[]=[], background:string[]=[]
  for (const {from,to} of layout.value.links) {
    const start = points.value.get(from)
    const end = points.value.get(to)
    if (!start || !end) continue
    const layer = from===props.selected || to===props.selected ? active : background
    layer.push(connector(start,end))
  }
  return { active:active.join(' '), background:background.join(' ') }
})

let timer:number|undefined
function place(point:Point,k:number,animate=true) {
  clearTimeout(timer)
  animating.value=animate
  if(animate)timer=window.setTimeout(()=>{animating.value=false},210)
  view.x=center.value.x - point.x*k
  view.y=center.value.y - point.y*k
  view.k=k
}
function fitView() {
  const {x,y,width:w,height:h}=bounds.value
  place({x:x+w/2,y:y+h/2},fitZoom.value)
}
function focusNode(id=props.selected) {
  const p=points.value.get(id)
  if (p)place({x:p.x+card.width/2,y:p.y+card.height/2},Math.max(0.96,view.k))
}
function reveal(id:string) {
  const p=points.value.get(id)
  if (!p) return
  const x=p.x*view.k+view.x
  const y=p.y*view.k+view.y
  if (x<14 || y<48 || x+card.width*view.k>width.value-14 ||
      y+card.height*view.k>height.value-60 || view.k<0.64) focusNode(id)
}
function frame() {
  if(!width.value || !height.value)return
  const {x,y,width:w,height:h}=bounds.value
  const overview=width.value<600 && props.nodes[0]?.kind==='start' && props.nodes.length<=10
  const k=Math.max(overview?0.36:0.82,fitZoom.value)
  const anchor=points.value.get(props.selected) || points.value.get(props.nodes[0]?.id)
  const focusX=anchor ? anchor.x+card.width/2 : x+w/2
  const focusY=anchor ? anchor.y+card.height/2 : y+h/2
  const clamp=(value:number,total:number,space:number)=>Math.max(space,Math.min(value,total-space))
  const rx=(width.value-40)/(2*k)
  const ry=Math.max(0,height.value-120)/(2*k)
  place({
    x:w>rx*2 ? x+clamp(focusX-x,w,rx) : x+w/2,
    y:h>ry*2 ? y+clamp(focusY-y,h,ry) : y+h/2
  },k,false)
}
function resetLayout(){
  points.value=new Map(layout.value.points)
  frame()
}
defineExpose({fitView,focusNode,resetLayout})

let resize:ResizeObserver|undefined
function measure() {
  if (!host.value) return
  const w=host.value.clientWidth, h=host.value.clientHeight
  if(!w || !h || (width.value===w && height.value===h)) return
  width.value=w
  height.value=h
  frame()
}
// Editing captions, labels, or artwork should not disturb the user's layout.
watch(()=>JSON.stringify(props.nodes.map(node=>[node.id,node.inputs])),()=>{
  layout.value=layoutNodes(props.nodes)
  resetLayout()
},{immediate:true})
watch(()=>props.selected,reveal,{flush:'post'})
onMounted(()=>{
  measure()
  if (typeof ResizeObserver !== 'undefined' && host.value) {
    resize=new ResizeObserver(measure)
    resize.observe(host.value)
  }
})
onBeforeUnmount(()=>{
  clearTimeout(timer)
  resize?.disconnect()
})

function zoom(k:number,anchor=center.value,next=anchor) {
  if (!Number.isFinite(k))return
  k=Math.min(maxZoom,Math.max(minZoom.value,k))
  view.x=next.x-(anchor.x-view.x)*k/view.k
  view.y=next.y-(anchor.y-view.y)*k/view.k
  view.k=k
  animating.value=false
}
function local(e:PointerEvent|WheelEvent):Point {
  const rect=field.value!.getBoundingClientRect()
  return {x:e.clientX-rect.left,y:e.clientY-rect.top}
}
function wheel(e:WheelEvent) {
  const delta=e.deltaY*(e.deltaMode===1 ? 16 : e.deltaMode===2 ? height.value : 1)
  zoom(view.k*Math.exp(-delta*0.0018),local(e))
}
const pointers=new Map<number,Point>()
const gesture=ref(false)
let grabbed:string|undefined
let moved=false
function start(e:PointerEvent) {
  if (e.button!==0 || pointers.size>=2) return
  const el=field.value!
  el.setPointerCapture(e.pointerId)
  pointers.set(e.pointerId,local(e))
  animating.value=false
  gesture.value=true
  moved=pointers.size>1
  grabbed=moved ? undefined : (e.target as Element).closest<HTMLElement>('[data-node]')?.dataset.node
}
function middle(a:Point,b:Point) {
  return {x:(a.x+b.x)/2,y:(a.y+b.y)/2}
}
function distance(a:Point,b:Point) {
  return Math.hypot(a.x-b.x,a.y-b.y)
}
function move(e:PointerEvent) {
  const previous=pointers.get(e.pointerId)
  if(!previous)return
  const next=local(e)
  if (!moved && distance(next,previous)<4) return
  moved=true
  pointers.set(e.pointerId,next)
  if (pointers.size===2) {
    const other=Array.from(pointers.values()).find(p=>p!==next)!
    zoom(view.k*distance(next,other)/Math.max(1,distance(previous,other)),
      middle(previous,other),middle(next,other))
    return
  }
  const dx=next.x-previous.x, dy=next.y-previous.y
  const p=grabbed ? points.value.get(grabbed) : undefined
  if (p && grabbed) points.value.set(grabbed,{x:p.x+dx/view.k,y:p.y+dy/view.k})
  else { view.x+=dx;view.y+=dy }
}
function finish(e:PointerEvent){
  if(!pointers.has(e.pointerId))return
  if (!moved && grabbed) emit('select',grabbed)
  cancel(e)
}
function cancel(e:PointerEvent) {
  pointers.delete(e.pointerId)
  if(!pointers.size){ gesture.value=false; grabbed=undefined }
}
function keyboardSelect(e:MouseEvent,id:string) {
  if (!e.detail) emit('select',id)
}
function focusVisible(e:FocusEvent,id:string) {
  if (!gesture.value && (e.target as Element).matches(':focus-visible')) reveal(id)
}
function keyboard(e:KeyboardEvent) {
  if (e.ctrlKey || e.metaKey || e.altKey) return
  switch(e.key){
    case '+': case '=': zoom(view.k*1.2); break
    case '-': zoom(view.k/1.2); break
    case '0': fitView(); break
    case 'ArrowLeft': view.x+=60; break
    case 'ArrowRight': view.x-=60; break
    case 'ArrowUp': view.y+=60; break
    case 'ArrowDown': view.y-=60; break
    default: return
  }
  e.preventDefault()
}
</script>

<style scoped>
.node-map{
  width:100%;height:100%;position:relative;overflow:clip;isolation:isolate;container-type:inline-size;
  color:var(--cr-ink, #c4cde3);background:radial-gradient(ellipse at 50% 20%,var(--cr-panel-soft, #121a2b),var(--cr-inset, #0b1019) 80%);
  user-select:none;outline:0;font-size:12px;line-height:1.4;--glass:var(--cr-glass, #161e2ef5)
}
.field{
  position:absolute;inset:0;overflow:clip;touch-action:none;cursor:grab;
  background-image:radial-gradient(circle,var(--cr-grid, #505e7e6b) .85px,transparent 1px)
}
.moving .field,.moving .unit{cursor:grabbing}
.world{position:absolute;top:0;left:0;transform-origin:0 0}
.animating .world{transition:transform .2s ease-out}
.wires{position:absolute;left:0;top:0;width:1px;height:1px;overflow:visible;pointer-events:none;fill:none}
.wires path{vector-effect:non-scaling-stroke;stroke-width:1.55;stroke:var(--cr-line-strong, #6178a6);stroke-opacity:.85}
.wires .wire-on{stroke:var(--cr-blue, #77c8ff);stroke-opacity:1;stroke-width:2;filter:drop-shadow(0 0 4px #4391f990)}
.wires .wire-motion{stroke-width:2.2;stroke-dasharray:12 40;stroke:var(--cr-teal, #b2f0ff);animation:flow 2s linear infinite}
@keyframes flow {to{stroke-dashoffset:-52}}
button{display:inline-flex;align-items:center;justify-content:center;border:0;background:none;cursor:pointer}
button:disabled{opacity:.4;cursor:default}
button:focus-visible,.node-map:focus-visible{outline:2px solid var(--cr-focus, #93befb);outline-offset:-2px}
svg:not(.wires){width:18px;height:18px;stroke:currentColor;stroke-width:1.75;stroke-linejoin:round;stroke-linecap:round;fill:none}
.node-map .unit{
  --tone:var(--cr-blue, #98c9ff);--tint:var(--cr-active, #203859);display:flex;position:absolute;justify-content:flex-start;gap:11px;padding:10px;
  border:1px solid var(--cr-line, #3c4d67);box-sizing:border-box;border-radius:14px;text-align:left;
  background:linear-gradient(120deg,var(--cr-panel, #1c2638),var(--cr-panel, #161e2e) 90%);box-shadow:inset 0 1px var(--cr-line, #ffffff09),0 5px 16px var(--cr-shadow, #0003);
  cursor:pointer;transition:border-color .14s,box-shadow .14s;touch-action:none;color:var(--cr-ink, white)
}
.unit.source{--tone:var(--cr-violet, #b7bcf7);--tint:var(--cr-violet-soft, #2c3052)}
.unit.start{--tone:var(--cr-violet, #c1a9ff);--tint:var(--cr-violet-soft, #382d58);background:linear-gradient(120deg,var(--cr-violet-soft, #27243d),var(--cr-violet-soft, #181f2f));border-color:var(--cr-violet-line, #524b77)}
.unit.end{--tone:var(--cr-teal, #66decd);--tint:var(--cr-teal-soft, #163f43);background:linear-gradient(120deg,var(--cr-teal-soft, #152f38),var(--cr-teal-soft, #151f2d));border-color:var(--cr-teal-line, #315662)}
.unit:hover,.unit.current{border-color:var(--tone);z-index:2}
.unit.current{
  box-shadow:0 0 0 3px color-mix(in srgb,var(--tone) 16%,transparent),0 5px 25px var(--cr-shadow, #02071488);
  background:linear-gradient(110deg,var(--tint),var(--cr-panel, #192537))
}
.unit img{width:55px;height:66px;object-fit:cover;border-radius:8px;pointer-events:none;flex:none}
.glyph{width:36px;height:36px;border-radius:11px;flex:none;display:grid;place-items:center;background:var(--tint);color:var(--tone);box-shadow:inset 0 0 0 1px var(--cr-line, #ffffff0d)}
.glyph svg{width:20px;height:20px}
.text{min-width:0;display:grid;gap:4px;flex:1;color:var(--cr-copy, #a6b3cd);font-size:12px}
.text>*{white-space:nowrap;overflow:hidden;text-overflow:ellipsis;display:block}
.text small{letter-spacing:.02em;font-size:11px;color:var(--tone);font-weight:550}
.text b{font-size:14px;font-weight:630;color:var(--cr-ink, #eff4ff)}
.port{position:absolute;top:50%;border-radius:50%;transform:translateY(-50%);background:var(--cr-line-strong, #111727);box-shadow:0 0 0 2px var(--cr-panel, #131b2a);width:10px;height:10px;border:2px solid var(--tone)}
.input-port{left:-5.5px}
.output-port{right:-5.5px}
.current .port{background:var(--tone)}
nav,.arrange,.info{position:absolute;z-index:3;display:flex;align-items:center;border-radius:11px;border:1px solid var(--cr-line, #303b51);background:var(--glass);box-shadow:0 4px 14px var(--cr-shadow, #03071050)}
.arrange,.info{top:13px;min-height:32px;padding:6px 11px;gap:7px}
.info{left:13px;color:var(--cr-copy, #b9c8e0);font-size:11px;pointer-events:none}
.info span{opacity:.45}
.arrange{right:13px;color:var(--cr-copy, #d4def4)}
.arrange svg{width:14px;height:14px}
nav{bottom:13px;left:13px;gap:1px;padding:4px}
nav button{border-radius:7px;height:31px;min-width:34px;color:var(--cr-copy, #c0cee7)}
nav button:enabled:hover,.arrange:enabled:hover{background:var(--cr-hover, #263450);color:var(--cr-blue, white)}
nav .amount{font-variant-numeric:tabular-nums;font-size:12px;min-width:46px}
nav i{height:16px;width:1px;background:var(--cr-line, #394458);margin:0 4px}
.help{position:absolute;bottom:24px;right:18px;font-size:11px;color:var(--cr-muted, #8492ad);pointer-events:none}
.empty{position:absolute;inset:0;display:grid;place-items:center;pointer-events:none;color:var(--cr-muted, #94a3c1)}
@container(max-width:530px){
  .help{display:none}
  .arrange{right:8px}
  .info{left:8px}
  .arrange,.info{top:8px;min-height:34px}
  nav{bottom:8px;left:8px}
  nav button{min-height:34px;min-width:38px}
}
@media(pointer:coarse){.help{display:none}}
@media(prefers-reduced-motion:reduce){.wires .wire-motion{animation:none;display:none}.animating .world{transition:none}}
</style>
