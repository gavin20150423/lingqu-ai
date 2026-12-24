<template>
  <section class="dp-groups" aria-label="调度分组">
    <div class="dg-head">
      <strong>调度分组</strong>
      <span class="dg-size">{{ query ? matches.length + ' / ' : '' }}{{ groups.length }}</span>
      <span class="dg-help" :title="instructions">{{ query ? '清空搜索后可拖动排序' : '拖动排序' }}</span>
      <button v-if="custom" type="button" class="dg-reset" :disabled="disabled" @click="save([])">恢复默认顺序</button>
      <label class="dg-search">
        <Icon name="search" size="sm" />
        <input v-model="search" type="search" aria-label="搜索调度分组" placeholder="搜索分组、平台或编号"
          :disabled="disabled" @keydown.esc="search = ''" @keydown.enter.prevent="chooseMatch" />
      </label>
    </div>
    <div ref="grid" class="dg-grid" role="group" aria-label="选择调度分组">
      <button v-for="group in choices" :key="group.id" type="button" :data-group-id="group.id"
        :title="title(group)" :aria-pressed="modelValue === group.id" :disabled="disabled"
        :class="{ 'dg-all': group.id === 'all', 'dg-move': !locked && group.id !== 'all' }"
        :aria-keyshortcuts="!locked && group.id !== 'all' ? 'Alt+ArrowLeft Alt+ArrowRight Alt+ArrowUp Alt+ArrowDown' : undefined"
        @click="choose(group.id)" @keydown="moveFocus($event, group)">
        <Icon v-if="group.id === 'all'" name="grid" size="sm" />
        <PlatformIcon v-else :platform="group.platform as GroupPlatform" :data-platform="group.platform" size="sm" />
        <span class="dg-name">{{ group.name }}</span>
        <span class="dg-count">{{ group.id === 'all' ? total : counts.get(group.id) || 0 }}</span>
      </button>
    </div>
    <div v-if="query && !matches.length" class="dg-empty">
      没有匹配的分组
      <button type="button" @click="search = ''">清空搜索</button>
    </div>
    <span role="status" :class="saveFailed ? 'dg-warning' : 'sr-only'">{{ notice }}</span>
  </section>
</template>

<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { useDraggable, type UseDraggableOptions } from 'vue-draggable-plus'
import type { GroupPlatform } from '@/types'
import Icon from '@/components/icons/Icon.vue'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import type { Group } from './DispatchData'

const props = withDefaults(defineProps<{
  modelValue: string
  groups: Group[]
  counts: Map<string, number>
  userId?: number
  disabled?: boolean
  allowAll?: boolean
  preview?: boolean
}>(), { allowAll: true })
const emit = defineEmits<{ 'update:modelValue': [value: string] }>()
const all = { id: 'all', name: '全部分组', platform: '' }
const total = computed(() => props.groups.reduce((n, g) => n + (props.counts.get(g.id) || 0), 0))
const grid = ref<HTMLElement>()
const search = ref('')
const query = computed(() => search.value.trim().toLowerCase())
const notice = ref('')
const saveFailed = ref(false)
const order = ref<string[]>([])
const key = computed(() => props.userId
  ? 'lingqu:pilot:group-order:' + (props.preview ? 'preview:' : '') + props.userId
  : '')

watch(key, value => {
  search.value = ''
  order.value = []
  saveFailed.value = false
  notice.value = ''
  if (!value) return
  try {
    const ids: unknown = JSON.parse(localStorage.getItem(value) || '[]')
    if (Array.isArray(ids)) order.value = ids.filter(id => typeof id === 'string')
  } catch { /* Invalid or inaccessible preferences use the server order. */ }
}, { immediate: true })

// Group IDs alone are persisted. Names, counts and permissions always come from the latest snapshot.
const ordered = computed(() => {
  const remaining = new Map(props.groups.map(g => [g.id, g]))
  const result: Group[] = []
  for (const id of order.value) {
    const group = remaining.get(id)
    if (group) {
      result.push(group)
      remaining.delete(id)
    }
  }
  return result.concat(Array.from(remaining.values()))
})
const matches = computed(() => query.value
  ? ordered.value.filter(group => [group.name, group.platform, '#' + group.id]
    .some(text => text?.toLowerCase().includes(query.value)))
  : ordered.value)
const custom = computed(() => order.value.length > 0)
const locked = computed(() => props.disabled || !!query.value || props.groups.length < 2)
const choices = computed({
  get: () => props.allowAll ? [all, ...matches.value] : matches.value.slice(),
  set: (items: Group[]) => {
    if (!locked.value) save(items.filter(g => g.id !== 'all').map(g => g.id))
  }
})

function save(ids: string[]) {
  if (props.disabled) return
  order.value = ids
  notice.value = ids.length ? '分组顺序已更新' : '已恢复默认顺序'
  saveFailed.value = false
  if (!key.value) return
  try {
    if (ids.length) localStorage.setItem(key.value, JSON.stringify(ids))
    else localStorage.removeItem(key.value)
  } catch {
    saveFailed.value = true
    notice.value = '浏览器无法保存顺序，当前调整仅在此页生效。'
  }
}

const instructions = '拖动或按 Alt + 方向键调整顺序，触屏长按拖动。顺序仅保存在本机，不影响调度。'
function title(group: Group) {
  if (group.id === 'all') return '查看所有分组的账号'
  const name = group.name + ' · ' + group.platform + ' · #' + group.id
  return locked.value ? name : name + '\n' + instructions
}

useDraggable(grid, choices, computed<UseDraggableOptions<Group>>(() => ({
  disabled: locked.value, draggable: 'button', filter: '.dg-all', preventOnFilter: false,
  onMove: event => !event.related.classList.contains('dg-all'),
  direction: 'horizontal', animation: 155, easing: 'cubic-bezier(.2,.7,.3,1)',
  delayOnTouchOnly: true, delay: 180, touchStartThreshold: 6, fallbackTolerance: 5,
  forceFallback: true, fallbackOnBody: true, ghostClass: 'dg-ghost', fallbackClass: 'dg-floating'
})))

function choose(id: string) {
  if (props.disabled) return
  search.value = ''
  if (props.modelValue !== id) emit('update:modelValue', id)
}
function chooseMatch(event: KeyboardEvent) {
  if (event.isComposing || !query.value || !matches.value.length) return
  choose(matches.value[0].id)
}
async function moveFocus(event: KeyboardEvent, group: Group) {
  if (!event.key.startsWith('Arrow') || props.disabled || !grid.value) return
  const columns = getComputedStyle(grid.value).gridTemplateColumns.split(' ').length
  const step = event.key === 'ArrowLeft' ? -1 : event.key === 'ArrowRight' ? 1
    : event.key === 'ArrowDown' ? columns : -columns
  const items = choices.value
  const start = items.findIndex(item => item.id === group.id)
  const target = start + step
  event.preventDefault()
  if (start < 0 || !items[target]) return
  if (event.altKey) {
    if (locked.value || group.id === 'all' || items[target].id === 'all') return
    const reordered = items.slice()
    reordered.splice(target, 0, ...reordered.splice(start, 1))
    choices.value = reordered
    await nextTick()
  }
  const button = grid.value?.children[target] as HTMLButtonElement | undefined
  button?.focus()
}
</script>

<style scoped>
.dp-groups { min-width:0; padding:12px 14px 14px; border:1px solid var(--adm-line); border-radius:10px; background:var(--adm-surface) }
.dg-head { display:flex; align-items:center; gap:8px; margin-bottom:10px; font-size:12px; color:var(--adm-muted) }
.dg-head strong { font-size:13px }
.dg-size { font-variant-numeric:tabular-nums }
.dg-help { line-height:14px; padding-left:10px; border-left:1px solid var(--adm-line); cursor:help }
.dg-reset,.dg-empty button { color:var(--adm-accent) }
.dg-reset:hover,.dg-empty button:hover { text-decoration:underline }
.dg-search { position:relative; margin-left:auto; width:210px; min-width:0 }
.dg-search svg { position:absolute; top:50%; left:9px; transform:translateY(-50%); pointer-events:none }
.dp-groups .dg-search input[type=search] { width:100%; min-height:29px; padding:4px 8px 4px 28px; font-size:12px; color:var(--adm-text); background:var(--adm-bg) }
.dg-grid { display:grid; gap:6px; grid-template-columns:repeat(auto-fill,minmax(min(150px,100%),1fr)) }
.dg-grid button,.dg-floating {
  display:flex; align-items:center; gap:7px; min-width:0; padding:6px 9px; min-height:34px;
  border:1px solid transparent; border-radius:7px; background:var(--adm-raised); color:var(--adm-text);
  font-size:12px; font-weight:500; line-height:1.45; user-select:none; -webkit-touch-callout:none;
  transition:background-color .14s,border-color .14s,color .14s;
}
.dg-grid .dg-move { cursor:grab }
.dg-grid .dg-move:active,.dg-floating { cursor:grabbing }
.dg-grid button:hover:enabled { border-color:color-mix(in srgb,var(--adm-muted) 42%,transparent); background:var(--adm-hover) }
.dg-grid button[aria-pressed=true],.dg-grid button[aria-pressed=true]:hover {
  border-color:color-mix(in srgb,var(--adm-accent) 60%,transparent); background:var(--adm-selected); color:var(--adm-accent); font-weight:600
}
.dg-grid [data-platform=anthropic] { color:#d77855 }
.dg-grid :is([data-platform=gemini],[data-platform=deepseek]) { color:var(--adm-accent) }
.dg-name { white-space:nowrap; text-overflow:ellipsis; overflow:hidden }
.dg-count { flex:none; margin-left:auto; white-space:nowrap; color:var(--adm-muted); font-size:11px; font-variant-numeric:tabular-nums }
[aria-pressed=true] .dg-count { color:inherit }
.dg-grid .dg-ghost { opacity:.4; border:1px dashed var(--adm-accent) }
.dg-floating { box-shadow:0 6px 24px rgba(7,18,46,.2); border-color:var(--adm-accent); background:var(--adm-selected) }
.dg-empty,.dg-warning { display:block; font-size:12px; margin-top:10px; color:var(--adm-muted) }
.dg-empty button { margin-left:6px }
.dg-warning { color:var(--dp-orange) }
@media(max-width:680px) {
  .dp-groups { padding:10px }
  .dg-grid { grid-template-columns:repeat(2,minmax(0,1fr)) }
  .dg-grid button { padding:8px; gap:5px; min-height:38px }
  .dg-head { flex-wrap:wrap; gap:5px 8px }
  .dg-help { display:none }
  .dg-search { flex:1 0 145px }
  .dg-reset { order:1 }
}
</style>
