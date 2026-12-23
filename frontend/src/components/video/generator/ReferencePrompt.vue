<template>
  <div ref="root" class="reference-prompt" :class="{ dragging }" @paste="paste" @dragover="over"
    @dragleave="leave" @drop="drop" @dragend="dragging=false">
    <div class="writing" :class="{ composing }">
      <div ref="paint" class="layer" aria-hidden="true"><template v-for="(piece,i) in pieces" :key="i"><mark v-if="piece.mention" :class="{missing:piece.missing}">{{ piece.text }}</mark><template v-else>{{ piece.text }}</template></template>{{ value.endsWith('\n') ? '\u200b' : '' }}</div>
      <textarea :id="id" ref="input" v-model="value" :placeholder="placeholder" :disabled="disabled" :rows="rows"
        :maxlength="maxlength" aria-autocomplete="list" :aria-controls="menu ? listId : undefined"
        :aria-activedescendant="menu && filtered.length ? listId+'-'+index : undefined"
        @scroll="sync" @input="onInput" @keydown="keydown" @click="dismiss" @paste="paste" @drop="drop"
        @compositionstart="composing=true; dismiss()" @compositionend="compositionEnd"/>
      <div v-if="menu" ref="measure" aria-hidden="true" class="layer measure">{{ value.slice(0,menu.caret) }}<span ref="anchor"></span>{{ value.slice(menu.caret) }}</div>
    </div>
    <div class="tools">
      <button type="button" class="trigger" :disabled="disabled" :aria-expanded="!!menu" aria-haspopup="listbox"
        :aria-controls="menu ? listId : undefined" @mousedown.prevent @click="toggle">
        <span>@</span> 引用素材
      </button>
      <span v-if="notice" role="status" class="error">{{ notice }}</span>
      <span v-else-if="dragging">松开添加素材</span>
      <span v-else-if="unresolved.length" role="status" class="error">有 {{ unresolved.length }} 个引用缺少素材</span>
      <span v-else>可粘贴或拖入文件</span>
    </div>
    <Teleport v-if="menu && portal" :to="portal">
      <div ref="popup" class="ref-popup" :style="position" @keydown.esc.stop.prevent="dismiss(); focus()">
        <div class="ref-title">
          <span>引用素材</span>
          <small v-if="filtered.length">↑ ↓ 选择&emsp;↵ 插入</small>
        </div>
        <div :id="listId" role="listbox" aria-label="可引用素材" class="list">
          <button v-for="(asset,i) in filtered" :id="listId+'-'+i" :key="asset.label" type="button"
            role="option" :aria-selected="i===index" tabindex="-1" @mousemove="index=i"
            @mousedown.prevent @click="insert(asset.label)">
            <span class="preview">
              <img v-if="thumbnail(asset)" :src="asset.url" alt=""/>
              <video v-else-if="asset.kind==='video' && asset.url?.startsWith('blob:')" :src="asset.url" muted playsinline preload="metadata"/>
              <Icon v-else :name="asset.kind==='audio' ? 'document' : asset.kind==='video' ? 'play' : 'image'" size="sm"/>
            </span>
            <span class="identity"><strong>@{{ asset.label }}</strong><small>{{ asset.name }}</small></span>
            <span v-if="i===index" aria-hidden="true">↵</span>
          </button>
        </div>
        <div v-if="!filtered.length" class="empty">
          {{ references.length ? '没有匹配的素材' : '请先添加参考素材' }}
        </div>
        <div class="sources">
          <button v-if="library" class="add" type="button" @mousedown.prevent @click="dismiss();emit('library')"><Icon name="grid" size="xs"/>从素材库选择</button>
          <button class="add" type="button" @mousedown.prevent @click="add"><Icon name="plus" size="xs"/>{{ linksOnly?'添加链接':'添加素材' }}</button>
        </div>
      </div>
    </Teleport>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, watch, type CSSProperties } from 'vue'
import Icon from '@/components/icons/Icon.vue'
import { mentionPattern, missingMentions } from './referenceText'

interface Reference {
  label:string
  name:string
  kind:'image'|'video'|'audio'|'start'|'end'
  url?:string
}
const props = withDefaults(defineProps<{
  modelValue:string
  id:string
  references:Reference[]
  maxlength:number
  placeholder?:string
  disabled?:boolean
  rows?:number
  library?:boolean
  linksOnly?:boolean
}>(), { rows:5, placeholder:'描述你想生成的画面，输入 @ 引用素材…' })
const emit = defineEmits<{
  'update:modelValue':[value:string]
  add:[]
  library:[]
  files:[files:File[]]
}>()

const root = ref<HTMLDivElement>()
const input = ref<HTMLTextAreaElement>()
const paint = ref<HTMLDivElement>()
const measure = ref<HTMLDivElement>()
const anchor = ref<HTMLSpanElement>()
const portal = shallowRef<HTMLElement>()
const popup = ref<HTMLDivElement>()
const composing = ref(false)
const dragging = ref(false)
const notice = ref('')
const listId = computed(() => props.id + '-references')
const value = computed({
  get:() => props.modelValue,
  set:(text:string) => emit('update:modelValue',text),
})
const unresolved = computed(() => missingMentions(value.value,props.references.map(r => r.label)))
const pieces = computed(() => {
  const text = value.value
  const missing = new Set(unresolved.value)
  const tokens: { text:string; mention?:boolean; missing?:boolean }[] = []
  let end = 0
  for (const match of text.matchAll(new RegExp(mentionPattern))) {
    const start = match.index!
    if (start > end) tokens.push({text:text.slice(end,start)})
    tokens.push({text:match[0], mention:true, missing:missing.has(match[1])})
    end = start + match[0].length
  }
  if (end < text.length) tokens.push({text:text.slice(end)})
  return tokens
})

interface Menu { start:number; caret:number; query:string }
const menu = ref<Menu>()
const index = ref(0)
const position = ref<CSSProperties>({visibility:'hidden'})
const filtered = computed(() => {
  const query = menu.value?.query.toLowerCase()
  if (!query) return props.references
  return props.references.filter(r => r.label.toLowerCase().includes(query) || r.name.toLowerCase().includes(query))
})
function thumbnail(asset:Reference) {
  return asset.kind !== 'video' && asset.kind !== 'audio' && /^(?:blob:|data:image\/)/i.test(asset.url || '')
}
function blocked() {
  return props.disabled || !input.value || input.value.matches(':disabled')
}
function focus() {
  input.value?.focus({preventScroll:true})
}

function dismiss() {
  menu.value = undefined
  index.value = 0
}
function open(state:Menu) {
  if (!menu.value) position.value = {visibility:'hidden'}
  index.value = 0
  menu.value = state
}
function typedMention(el:HTMLTextAreaElement) {
  const caret = el.selectionStart
  if (caret !== el.selectionEnd) return
  const before = el.value.slice(Math.max(0,caret-65),caret)
  const match = /[@＠]([^\s@＠，。；、！：“”‘’（）,;!?()[\]{}]{0,64})$/u.exec(before)
  if (!match) return
  const query = match[1]
  // A complete token followed by ordinary prose no longer belongs to the query.
  const tag = new RegExp(mentionPattern).exec(match[0])
  if (tag && tag[0].length < match[0].length) return
  return { start:caret-match[0].length, caret, query }
}
function onInput(event:Event) {
  notice.value = ''
  const el = input.value
  if (!el || composing.value || (event as InputEvent).isComposing || blocked()) return
  const state = typedMention(el)
  if (state) open(state)
  else dismiss()
}
function compositionEnd(event:CompositionEvent) {
  composing.value = false
  onInput(event)
}
function toggle() {
  const el = input.value
  if (!el || blocked()) return
  focus()
  if (menu.value) return dismiss()
  open(typedMention(el) || {start:el.selectionStart, caret:el.selectionEnd, query:''})
}
function insert(label:string) {
  const el = input.value
  if (!el || blocked() || composing.value) return
  const text = el.value
  // A native file chooser closes the picker before the upload callback can
  // insert a label. Still replace its typed @ rather than producing @@图片1.
  const typed = menu.value || typedMention(el)
  const start = typed?.start ?? el.selectionStart
  const end = typed?.caret ?? el.selectionEnd
  const token = '@' + label.replace(/^[@＠]/,'')
  const left = props.maxlength - (text.length - (end-start) + token.length)
  dismiss()
  focus()
  if (left < 0) {
    notice.value = '描述已达字数上限，请先精简'
    return
  }
  notice.value = ''
  const space = left && !/^[\s，。；、！：）,.?!;:)]/u.test(text.slice(end)) ? ' ' : ''
  el.setRangeText(token+space,start,end,'end')
  value.value = el.value
  void nextTick(() => {
    if (input.value !== el) return
    const caret = start + token.length + space.length
    el.setSelectionRange(caret,caret)
    sync()
  })
}
defineExpose({ focus, insert })

function add() {
  if (blocked()) return
  dismiss()
  emit('add')
}
function keydown(event:KeyboardEvent) {
  if (!menu.value || event.isComposing || composing.value || event.keyCode === 229 || blocked()) return
  const count = filtered.value.length
  if (event.key === 'Escape') {
    event.preventDefault()
    event.stopPropagation()
    dismiss()
  } else if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
    event.preventDefault()
    if (!count) return
    index.value = (index.value + (event.key === 'ArrowDown' ? 1 : count-1)) % count
    void nextTick(() => popup.value?.querySelector('[aria-selected=true]')?.scrollIntoView?.({block:'nearest'}))
  } else if (event.key === 'Enter' && !event.shiftKey && !event.ctrlKey && !event.metaKey) {
    event.preventDefault()
    if (count) insert(filtered.value[index.value].label)
    else add()
  } else if (['Tab','ArrowRight','ArrowLeft','Home','End'].includes(event.key)) dismiss()
}

function receive(files:FileList | undefined, event:Event) {
  if (!files?.length) return
  event.preventDefault()
  event.stopPropagation()
  if (blocked()) return
  dismiss()
  emit('files',Array.from(files))
}
function paste(event:ClipboardEvent) {
  receive(event.clipboardData?.files,event)
}
function over(event:DragEvent) {
  if (!event.dataTransfer?.types.includes('Files')) return
  event.preventDefault()
  event.stopPropagation()
  event.dataTransfer.dropEffect = blocked() ? 'none' : 'copy'
  dragging.value = !blocked()
}
function leave(event:DragEvent) {
  if (!(event.relatedTarget instanceof Node) || !root.value?.contains(event.relatedTarget)) dragging.value = false
}
function drop(event:DragEvent) {
  dragging.value = false
  receive(event.dataTransfer?.files,event)
}

// Paint and measure layers share the native textarea's exact scrollport width,
// including any space occupied by the browser's vertical scrollbar.
function sync() {
  const el = input.value
  if (!el) return
  for (const layer of [paint.value,measure.value]) {
    if (!layer) continue
    layer.style.width = el.clientWidth + 'px'
    layer.style.height = el.clientHeight + 'px'
    layer.scrollTop = el.scrollTop
    layer.scrollLeft = el.scrollLeft
  }
  if (menu.value) place()
}
function place() {
  if (!popup.value || !anchor.value || !input.value) return
  const view = window.visualViewport
  const x = view?.offsetLeft || 0
  const y = view?.offsetTop || 0
  const width = view?.width || window.innerWidth
  const height = view?.height || window.innerHeight
  const caret = anchor.value.getBoundingClientRect()
  const box = input.value.getBoundingClientRect()
  const top = Math.max(box.top,caret.top)
  const bottom = Math.min(box.bottom,caret.bottom)
  if (box.bottom < y || box.top > y+height) return dismiss()
  const below = y+height-bottom-14
  const above = top-y-14
  const up = below < 230 && above > below
  const maxHeight = Math.max(95,up ? above : below)
  const popupWidth = Math.min(width-20,300)
  position.value = {
    width:popupWidth+'px',
    maxHeight:maxHeight+'px',
    left:Math.max(x+10, Math.min(caret.left-10,x+width-popupWidth-10))+'px',
    top:(up ? top-6 : bottom+6)+'px',
    transform:up ? 'translateY(-100%)' : 'none',
  }
}
function outside(event:Event) {
  if (menu.value && event.target instanceof Node && !root.value?.contains(event.target) && !popup.value?.contains(event.target)) dismiss()
}
function scroll(event:Event) {
  if (menu.value && !(event.target instanceof Node && popup.value?.contains(event.target))) place()
}
let observer:ResizeObserver | undefined
onMounted(() => {
  portal.value = root.value?.closest('dialog') || document.body
  sync()
  if (typeof ResizeObserver !== 'undefined' && input.value) {
    observer = new ResizeObserver(sync)
    observer.observe(input.value)
  }
  document.addEventListener('pointerdown',outside,true)
  document.addEventListener('focusin',outside)
  document.addEventListener('scroll',scroll,true)
  window.addEventListener('resize',sync)
  window.visualViewport?.addEventListener('resize',sync)
  window.visualViewport?.addEventListener('scroll',sync)
})
onBeforeUnmount(() => {
  observer?.disconnect()
  document.removeEventListener('pointerdown',outside,true)
  document.removeEventListener('focusin',outside)
  document.removeEventListener('scroll',scroll,true)
  window.removeEventListener('resize',sync)
  window.visualViewport?.removeEventListener('resize',sync)
  window.visualViewport?.removeEventListener('scroll',sync)
})
watch([value,menu],sync,{flush:'post'})
watch(filtered,() => {
  index.value = 0
  if (popup.value) popup.value.querySelector('.list')?.scrollTo?.(0,0)
})
watch(() => props.disabled,disabled => { if (disabled) dismiss() })
</script>

<style scoped>
.reference-prompt{
  min-width:0;position:relative;isolation:isolate;
  background:var(--cr-panel-soft, #0f1621);border-radius:12px;border:1px solid var(--cr-line, #303b50);color:var(--cr-ink, #ecf2ff);
  transition:border-color .14s,box-shadow .14s
}
.reference-prompt:focus-within{border-color:var(--cr-focus, #7298d2);box-shadow:0 0 0 2px var(--cr-ring, #79c7ff14)}
.prompt-box .reference-prompt{border:0;background:transparent;box-shadow:none}
.reference-prompt.dragging{box-shadow:inset 0 0 0 2px var(--cr-teal-line, #75dfd8);background:var(--cr-teal-soft, #163439)}
.writing{position:relative;min-width:0}
.writing textarea,.layer{
  display:block;box-sizing:border-box;width:100%;margin:0;padding:12px 14px 7px;border:0;
  background:none;font:inherit;font-size:14px;line-height:1.8;tab-size:4;
  white-space:pre-wrap;word-break:normal;overflow-wrap:break-word;letter-spacing:normal;word-spacing:normal;
  text-transform:none;text-align:start;direction:ltr;unicode-bidi:plaintext;
}
.writing textarea{
  position:relative;resize:vertical;min-height:84px;max-height:min(52dvh,540px);z-index:1;
  color:transparent;caret-color:var(--cr-ink, #f4f8ff);outline:none;box-shadow:none;overflow:auto;
  scrollbar-width:thin;scrollbar-color:var(--cr-scroll, #33425a) transparent;
}
.writing textarea::placeholder{color:var(--cr-subtle, #8494ad);opacity:1}
.writing textarea::selection{color:#fff;background:#385786}
.layer{position:absolute;top:0;left:0;height:100%;overflow:hidden;pointer-events:none;user-select:none}
.layer mark{font:inherit;color:var(--cr-teal, #97eee9);background:var(--cr-teal-soft, #40cecb26);box-shadow:0 0 0 1px var(--cr-shadow, #40cecb20);border-radius:4px}
.layer .missing{color:var(--cr-bad, #ffabad);background:var(--cr-bad-soft, #ef75432e);box-shadow:0 0 0 1px var(--cr-shadow, #ff958c20);text-decoration:underline dotted;text-underline-offset:3px}
.composing .layer,.measure{visibility:hidden}
.composing textarea{color:inherit}
.measure span{display:inline-block;width:0;height:1em;vertical-align:middle}
.tools,.trigger,.ref-title,.ref-popup button,.preview{display:flex;align-items:center;gap:7px}
.tools{justify-content:space-between;gap:4px;flex-wrap:wrap;padding:3px 12px 9px;font-size:11px;color:var(--cr-muted, #889bb4)}
.tools .error{color:var(--cr-bad, #ffa99e)}
.trigger,.ref-popup button{cursor:pointer;margin:0;border:0;font:inherit;text-align:left}
.trigger{font-size:12px;padding:4px 9px;border-radius:8px;color:var(--cr-blue, #bdd3eb);background:var(--cr-inset, #1d2a3d);gap:5px}
.trigger span{font-weight:650;font-size:15px;line-height:1;color:var(--cr-teal, #8cdeda)}
.trigger:hover,.trigger[aria-expanded=true]{background:var(--cr-teal-soft, #23454e);color:var(--cr-teal, #bffaf5)}
.trigger:disabled{opacity:.6;cursor:default}
.ref-popup{
  position:fixed;z-index:2147483000;overflow:auto;overscroll-behavior:contain;
  display:flex;flex-direction:column;box-sizing:border-box;background:var(--cr-panel, #161f2f);
  color:var(--cr-ink, #e6f0ff);border:1px solid var(--cr-control-line, #394862);border-radius:14px;
  box-shadow:0 14px 50px var(--cr-shadow-raised, #0105108a),0 2px 6px var(--cr-shadow-raised, #0004);
  font-size:13px;line-height:1.45;color-scheme:var(--cr-scheme, dark);
}
.ref-title{justify-content:space-between;padding:11px 14px 6px;font-weight:600;flex:none}
.ref-popup small,.empty{color:var(--cr-muted, #9caec8);font-size:11px;font-weight:400}
.list{overflow:auto;overscroll-behavior:contain;scrollbar-width:thin;scrollbar-color:var(--cr-scroll, #425470) transparent;max-height:226px}
.ref-popup button{
  padding:7px 9px;width:calc(100% - 12px);margin:2px 6px;background:none;
  justify-content:flex-start;gap:10px;color:inherit;border-radius:9px;touch-action:manipulation;
}
.ref-popup [aria-selected=true],.ref-popup button:hover{background:var(--cr-teal-soft, #27364d);color:var(--cr-teal, #abf9f3)}
.preview{width:36px;height:36px;flex:none;justify-content:center;border-radius:7px;overflow:hidden;background:var(--cr-panel-soft, #0c1423);color:var(--cr-copy, #acc8ea)}
.preview img,.preview video{width:100%;height:100%;object-fit:cover;pointer-events:none}
.identity{min-width:0;flex:1}
.identity strong,.identity small{display:block;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.identity strong{font-weight:550;font-size:13px}
.empty{padding:12px 14px 8px;font-size:12px}
.sources{display:flex;flex-wrap:wrap;border-top:1px solid var(--cr-line, #303b50);margin-top:4px}
.ref-popup .add{flex:1 0 auto;width:auto;margin:4px;gap:5px;font-size:12px;color:var(--cr-blue, #9bddfa)}
@media (max-width:600px){
  .writing textarea,.layer{font-size:16px;padding:9px 11px}
  .ref-title small{display:none}
  .trigger,.ref-popup .add{min-height:36px}
}
@media (forced-colors:active){
  .writing textarea{color:CanvasText}
  .layer{visibility:hidden}
}
</style>
