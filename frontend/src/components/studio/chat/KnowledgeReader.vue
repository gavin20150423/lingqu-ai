<template>
  <section class="knowledge-reader" aria-labelledby="reader-title" @keydown="shortcut">
    <header>
      <button type="button" aria-label="返回" title="返回" @click="$emit('back')"><Icon name="arrowLeft"/></button>
      <span class="file-icon"><Icon name="document"/></span>
      <div class="file-info">
        <h2 id="reader-title" :title="doc.name">{{ doc.name }}</h2>
        <span>提取文本 · {{ text.length.toLocaleString('zh-CN') }} 字符</span>
      </div>
      <button type="button" aria-label="关闭预览" title="关闭预览" @click="$emit('close')"><Icon name="x"/></button>
    </header>
    <div class="tools">
      <div class="find">
        <Icon name="search" size="sm"/>
        <input ref="search" v-model="query" type="text" aria-label="查找文档内容" placeholder="在文档中查找"
          @keydown.enter="move($event.shiftKey ? -1 : 1, $event)"/>
        <button v-if="query" type="button" class="clear" aria-label="清空搜索" @click="reset"><Icon name="x" size="xs"/></button>
        <span v-if="term" aria-live="polite" class="count">{{ matches.length ? (cursor + 1) + ' / ' + matches.length : '未找到' }}</span>
      </div>
      <button type="button" :disabled="matches.length < 2" aria-label="上一个匹配" title="上一个匹配（Shift + Enter）" @click="move(-1)"><Icon name="chevronUp"/></button>
      <button type="button" :disabled="matches.length < 2" aria-label="下一个匹配" title="下一个匹配（Enter）" @click="move(1)"><Icon name="chevronDown"/></button>
    </div>
    <div ref="body" class="document-text" tabindex="0" role="region" aria-label="文档正文">
      <template v-if="hit">{{ text.slice(0, hit.start) }}<mark ref="highlight">{{ text.slice(hit.start, hit.end) }}</mark>{{ text.slice(hit.end) }}</template>
      <template v-else>{{ text || '暂无可预览的文字' }}</template>
    </div>
    <footer>
      <button v-if="excerpt" type="button" class="locate" @click="locate"><Icon name="book" size="sm"/>定位片段</button>
      <small v-else-if="initialText">原片段未在当前文档中找到</small>
      <small v-else-if="canCite">{{ selected ? '本条消息已选中此资料' : '仅用于本条消息' }}</small>
      <button v-if="canCite" type="button" class="cite" :aria-pressed="selected" :disabled="!text" @click="$emit('cite')">
        <Icon :name="selected ? 'check' : 'plus'" size="sm"/>{{ selected ? '取消引用' : '引用此资料' }}
      </button>
      <button v-else type="button" class="cite" @click="$emit('back')">返回</button>
    </footer>
  </section>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import Icon from '@/components/icons/Icon.vue'
import type { Attachment } from './library'

const props = defineProps<{
  doc: Attachment
  selected: boolean
  canCite: boolean
  initialText?: string
  initialStart?: number
}>()
defineEmits<{ back: []; close: []; cite: [] }>()

const text = computed(() => props.doc.text || '')
const search = ref<HTMLInputElement>()
const body = ref<HTMLDivElement>()
const highlight = ref<HTMLElement>()
const query = ref('')
const cursor = ref(0)
const term = computed(() => query.value.trim())
const excerpt = computed(() => {
  if (!props.initialText) return undefined
  const start = props.initialStart ?? text.value.indexOf(props.initialText)
  return start >= 0 && text.value.startsWith(props.initialText, start)
    ? { start, end: start + props.initialText.length } : undefined
})

// Track offsets, not DOM nodes. Even a one-character search in a long document
// renders a single highlight and preserves the original text on either side.
const matches = computed(() => {
  if (!term.value) return []
  const escaped = term.value.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
  return Array.from(text.value.matchAll(new RegExp(escaped, 'giu')), match => match.index!)
})
const hit = computed(() => {
  if (!term.value) return excerpt.value
  const start = matches.value[cursor.value]
  return start != null ? { start, end: start + term.value.length } : undefined
})

function reveal() {
  const pane = body.value
  const mark = highlight.value
  if (!pane || !mark) return
  const rect = mark.getBoundingClientRect()
  const inset = Math.max(12, (pane.clientHeight - rect.height) / 2)
  pane.scrollTop += rect.top - pane.getBoundingClientRect().top - inset
}
function move(direction: number, event?: KeyboardEvent) {
  if (event?.isComposing || !matches.value.length) return
  event?.preventDefault()
  if (matches.value.length === 1) return reveal()
  cursor.value = (cursor.value + direction + matches.value.length) % matches.value.length
}
function reset() {
  query.value = ''
  search.value?.focus()
}
function locate() {
  query.value = ''
  nextTick(reveal)
}
function shortcut(event: KeyboardEvent) {
  if (!(event.ctrlKey || event.metaKey) || event.key.toLowerCase() !== 'f') return
  event.preventDefault()
  search.value?.focus()
  search.value?.select()
}
watch(term, () => { cursor.value = 0 })
watch(() => [props.doc, props.initialText], () => {
  query.value = ''
  cursor.value = 0
  if (body.value) body.value.scrollTop = 0
})
watch(hit, reveal, { flush:'post' })
onMounted(() => nextTick(reveal))
</script>

<style scoped>
.knowledge-reader {
  --rule:var(--cr-line, #293141); --muted:var(--cr-muted, #9caac1);
  display:flex; flex-direction:column; height:min(720px,88dvh); min-height:0;
  background:var(--cr-panel, #11151f); color:var(--cr-ink, #edf3ff); font-size:13px; line-height:1.6; text-align:left;
}
header,footer,.tools,.find,button,.file-icon { display:flex; align-items:center }
header,footer,.tools { flex:none; gap:10px; padding:14px 18px }
header,footer { background:var(--cr-panel-soft, #141924) }
header { border-bottom:1px solid var(--rule) }
.file-icon { width:38px; height:38px; border-radius:12px; background:var(--cr-teal-soft, #1c3540); color:var(--cr-teal, #95e5dd); justify-content:center; flex:none }
.file-info { min-width:0; flex:1 }
h2 { margin:0; font-size:16px; font-weight:620; white-space:nowrap; text-overflow:ellipsis; overflow:hidden }
.file-info span,small,.count { color:var(--muted); font-size:12px }
button {
  color:var(--cr-copy, #b2c1db); justify-content:center; flex:none; height:34px; width:34px;
  border-radius:9px; gap:6px; font:inherit; white-space:nowrap; cursor:pointer;
}
button:hover:enabled { color:var(--cr-blue, #eff6ff); background:var(--cr-hover, #222e41) }
button:disabled { opacity:.38; cursor:default }
button:focus-visible,.find:focus-within,.document-text:focus-visible { outline:2px solid var(--cr-focus, #80b3f5); outline-offset:-2px }
.tools { padding:12px 22px; gap:5px; border-bottom:1px solid var(--rule) }
.find { flex:1; min-width:0; gap:8px; height:37px; padding:0 11px; color:var(--muted); border:1px solid var(--cr-control-line, #303749); background:var(--cr-panel, #0e131d); border-radius:10px }
.find input { flex:1; min-width:0; font:inherit; padding:0; border:none; background:none; outline:0; box-shadow:none; color:var(--cr-ink, #eff4ff) }
.find svg { flex:none }
.clear { height:24px; width:24px }
.count { white-space:nowrap; font-variant-numeric:tabular-nums }
.document-text {
  min-height:0; flex:1; overflow:auto; overscroll-behavior:contain; scrollbar-width:thin; scrollbar-color:var(--cr-scroll, #39485f) transparent;
  padding:23px 30px; white-space:pre-wrap; overflow-wrap:anywhere; color:var(--cr-copy, #d5def0); line-height:1.95; font-size:15px; tab-size:4;
  user-select:text;
}
mark { border-radius:3px; color:var(--cr-teal, #d8faff); background:var(--cr-teal-soft, #195064); box-shadow:0 1px var(--cr-shadow, #70dbf4) }
footer { border-top:1px solid var(--rule); padding-inline:24px; gap:6px }
.locate { color:var(--cr-teal, #9ddbea); width:auto; padding:0 6px }
.cite { margin-left:auto; width:auto; height:38px; padding:0 16px; border-radius:11px; font-weight:620 }
.cite,.cite:hover:enabled { background:linear-gradient(110deg,var(--cr-primary, #8ee5ff),var(--cr-primary-end, #9cafff)); color:var(--cr-on-primary, #0d1b32) }
.cite[aria-pressed=true] { background:var(--cr-teal-soft, #19373d); color:var(--cr-teal, #99e2de); border:1px solid var(--cr-teal-line, #30535c) }
.cite:hover:enabled { filter:brightness(1.08) }
@media(max-width:560px) {
  header,footer { padding:10px 12px; gap:6px }
  .tools { padding:9px 12px; gap:2px }
  .find { gap:4px; padding-inline:7px }
  .find input { font-size:16px }
  .document-text { padding:16px 18px }
  .file-icon { display:none }
  .cite { padding:0 11px }
}
</style>
