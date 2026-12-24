<template>
  <section ref="root" class="dp-groups" aria-label="调度分组">
    <div class="dg-head">
      <strong>调度分组</strong>
      <span class="dg-size">{{ query ? matches.length + ' / ' : '' }}{{ groups.length }}</span>
      <span class="dg-help" :title="instructions">{{ query ? '清空搜索后可拖动排序' : '按平台分类 · 分类内拖动' }}</span>
      <button v-if="custom" type="button" class="dg-reset" :disabled="disabled" @click="save([])">恢复默认顺序</button>
      <label class="dg-search">
        <Icon name="search" size="sm" />
        <input v-model="search" type="search" aria-label="搜索调度分组" placeholder="搜索分组、平台或编号"
          :disabled="disabled" @keydown.esc="search = ''" @keydown.enter.prevent="chooseMatch" />
      </label>
    </div>
    <div v-if="allowAll" class="dg-all-row" role="group" aria-label="全部调度分组">
      <button type="button" data-group-id="all" :title="title(all)" :aria-pressed="modelValue === all.id"
        :disabled="disabled" class="dg-item dg-all" @click="choose(all.id)" @keydown="focusFirstGroup">
        <Icon name="grid" size="sm" />
        <span class="dg-name">{{ all.name }}</span>
        <span class="dg-count">{{ total }}</span>
      </button>
    </div>
    <div class="dg-sections" role="group" aria-label="选择调度分组">
      <section v-for="section in sections" :key="section.key || '__uncategorized'" class="dg-section"
        :data-platform-section="section.key" :aria-label="section.label + ' 分组'">
        <div class="dg-section-head">
          <PlatformIcon v-if="section.key" :platform="section.key as GroupPlatform" :data-platform="section.key" size="sm" />
          <Icon v-else name="grid" size="sm" />
          <strong class="dg-section-title">{{ section.label }}</strong>
          <span class="dg-section-count">{{ section.groups.length }}</span>
        </div>
        <VueDraggable :model-value="section.groups" tag="div" class="dg-grid" role="group"
          :aria-label="section.label + '调度分组列表'" :disabled="locked"
          :animation="155" easing="cubic-bezier(.2,.7,.3,1)" direction="horizontal"
          draggable="button" :delay-on-touch-only="true" :delay="180" :touch-start-threshold="6"
          :fallback-tolerance="5" :force-fallback="true" :fallback-on-body="true"
          ghost-class="dg-ghost" fallback-class="dg-floating"
          :on-move="onSectionMove"
          @update:model-value="(items: Group[]) => saveSectionOrder(section.key, items)">
          <button v-for="group in section.groups" :key="group.id" type="button" :data-group-id="group.id"
            :title="title(group)" :aria-pressed="modelValue === group.id" :disabled="disabled"
            :class="['dg-item', { 'dg-move': !locked }]"
            :aria-keyshortcuts="!locked ? 'Alt+ArrowLeft Alt+ArrowRight Alt+ArrowUp Alt+ArrowDown' : undefined"
            @click="choose(group.id)" @keydown="moveFocus($event, section, group)">
            <PlatformIcon :platform="group.platform as GroupPlatform" :data-platform="group.platform" size="sm" />
            <span class="dg-name">{{ group.name }}</span>
            <span class="dg-count">{{ counts.get(group.id) || 0 }}</span>
          </button>
        </VueDraggable>
      </section>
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
import { VueDraggable } from 'vue-draggable-plus'
import type { GroupPlatform } from '@/types'
import { GROUP_PLATFORM_OPTIONS } from '@/constants/platforms'
import { platformLabel } from '@/utils/platformColors'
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
const all: Group = { id: 'all', name: '全部分组', platform: '' }
const total = computed(() => props.groups.reduce((n, g) => n + (props.counts.get(g.id) || 0), 0))
const root = ref<HTMLElement>()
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

interface GroupSection {
  key: string
  label: string
  groups: Group[]
}

// Group IDs alone are persisted (flat array, compatible with the legacy flat layout).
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

// Partition by declared platform; each section is its own Sortable list so items never cross platforms.
const sections = computed<GroupSection[]>(() => {
  const byPlatform = new Map<string, Group[]>()
  for (const group of matches.value) {
    const key = group.platform || ''
    const list = byPlatform.get(key)
    if (list) list.push(group)
    else byPlatform.set(key, [group])
  }
  return Array.from(byPlatform, ([key, list]) => ({
    key,
    label: platformSectionLabel(key),
    groups: list
  })).sort(compareSections)
})

function platformSectionLabel(platform: string) {
  if (!platform) return '未分类'
  const known = GROUP_PLATFORM_OPTIONS.find(option => option.value === platform)
  return known?.label || platformLabel(platform)
}

function platformRank(platform: string) {
  if (!platform) return Number.MAX_SAFE_INTEGER
  const index = GROUP_PLATFORM_OPTIONS.findIndex(option => option.value === platform)
  return index >= 0 ? index : 10000
}

function compareSections(a: GroupSection, b: GroupSection) {
  const diff = platformRank(a.key) - platformRank(b.key)
  return diff !== 0 ? diff : a.label.localeCompare(b.label, 'zh-CN')
}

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

// Only accept items belonging to this platform; restore any omitted ones so order never loses or mixes groups.
function saveSectionOrder(platformKey: string, items: Group[]) {
  if (locked.value) return
  const section = sections.value.find(item => item.key === platformKey)
  if (!section) return
  const remaining = new Map(section.groups.map(group => [group.id, group]))
  const nextGroups: Group[] = []
  for (const item of Array.isArray(items) ? items : []) {
    const group = item ? remaining.get(item.id) : undefined
    if (!group) continue
    nextGroups.push(group)
    remaining.delete(group.id)
  }
  nextGroups.push(...remaining.values())
  save(sections.value.flatMap(item =>
    (item.key === platformKey ? nextGroups : item.groups).map(group => group.id)
  ))
}

function onSectionMove(event: { from: HTMLElement, to: HTMLElement }) {
  return event.from === event.to
}

const instructions = '按平台分类展示，只能在本分类内拖动或按 Alt + 方向键调整顺序，触屏长按拖动。顺序仅保存在本机，不影响调度。'
function title(group: Group) {
  if (group.id === 'all') return '查看所有分组的账号'
  const name = group.name + ' · ' + group.platform + ' · #' + group.id
  return locked.value ? name : name + '\n' + instructions
}

function choose(id: string) {
  if (props.disabled) return
  search.value = ''
  if (props.modelValue !== id) emit('update:modelValue', id)
}
function chooseMatch(event: KeyboardEvent) {
  if (event.isComposing || !query.value || !matches.value.length) return
  choose(matches.value[0].id)
}
function focusFirstGroup(event: KeyboardEvent) {
  if (event.key !== 'ArrowRight' && event.key !== 'ArrowDown') return
  event.preventDefault()
  root.value?.querySelector<HTMLButtonElement>('.dg-grid button[data-group-id]')?.focus()
}
async function moveFocus(event: KeyboardEvent, section: GroupSection, group: Group) {
  if (!event.key.startsWith('Arrow') || props.disabled) return
  const gridEl = (event.currentTarget as HTMLElement | null)?.parentElement
  if (!gridEl) return
  const columns = getComputedStyle(gridEl).gridTemplateColumns.split(' ').filter(Boolean).length || 1
  const step = event.key === 'ArrowLeft' ? -1 : event.key === 'ArrowRight' ? 1
    : event.key === 'ArrowDown' ? columns : -columns
  const items = section.groups
  const start = items.findIndex(item => item.id === group.id)
  const target = start + step
  event.preventDefault()
  if (start < 0 || !items[target]) return
  if (event.altKey) {
    if (locked.value) return
    const reordered = items.slice()
    reordered.splice(target, 0, ...reordered.splice(start, 1))
    saveSectionOrder(section.key, reordered)
    await nextTick()
  }
  const buttons = gridEl.querySelectorAll<HTMLButtonElement>('button[data-group-id]')
  buttons[target]?.focus()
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
.dg-all-row { margin-bottom:8px }
.dg-all-row .dg-item { display:inline-flex; min-width:180px; max-width:100% }
.dg-sections { display:grid; gap:8px }
.dg-section { min-width:0; padding:8px 10px 10px; border:1px solid var(--adm-line); border-radius:8px; background:color-mix(in srgb,var(--adm-raised) 45%,transparent) }
.dg-section-head { display:flex; align-items:center; gap:6px; margin-bottom:7px; color:var(--adm-text) }
.dg-section-title { font-size:12px; font-weight:600 }
.dg-section-count { padding:0 7px; border-radius:999px; background:var(--adm-raised); color:var(--adm-muted); font-size:11px; line-height:17px; font-variant-numeric:tabular-nums }
.dg-grid { display:grid; gap:6px; grid-template-columns:repeat(auto-fill,minmax(min(150px,100%),1fr)) }
.dg-item,.dg-floating {
  display:flex; align-items:center; gap:7px; min-width:0; padding:6px 9px; min-height:34px;
  border:1px solid transparent; border-radius:7px; background:var(--adm-raised); color:var(--adm-text);
  font-size:12px; font-weight:500; line-height:1.45; user-select:none; -webkit-touch-callout:none;
  transition:background-color .14s,border-color .14s,color .14s;
}
.dg-move { cursor:grab }
.dg-move:active,.dg-floating { cursor:grabbing }
.dg-item:hover:enabled { border-color:color-mix(in srgb,var(--adm-muted) 42%,transparent); background:var(--adm-hover) }
.dg-item[aria-pressed=true],.dg-item[aria-pressed=true]:hover {
  border-color:color-mix(in srgb,var(--adm-accent) 60%,transparent); background:var(--adm-selected); color:var(--adm-accent); font-weight:600
}
.dp-groups [data-platform=anthropic] { color:#d77855 }
.dp-groups :is([data-platform=gemini],[data-platform=deepseek]) { color:var(--adm-accent) }
.dg-name { white-space:nowrap; text-overflow:ellipsis; overflow:hidden }
.dg-count { flex:none; margin-left:auto; white-space:nowrap; color:var(--adm-muted); font-size:11px; font-variant-numeric:tabular-nums }
[aria-pressed=true] .dg-count { color:inherit }
.dg-ghost { opacity:.4; border:1px dashed var(--adm-accent) }
.dg-floating { box-shadow:0 6px 24px rgba(7,18,46,.2); border-color:var(--adm-accent); background:var(--adm-selected) }
.dg-empty,.dg-warning { display:block; font-size:12px; margin-top:10px; color:var(--adm-muted) }
.dg-empty button { margin-left:6px }
.dg-warning { color:var(--dp-orange) }
@media(max-width:680px) {
  .dp-groups { padding:10px }
  .dg-section { padding:7px 8px 8px }
  .dg-grid { grid-template-columns:repeat(2,minmax(0,1fr)) }
  .dg-item { padding:8px; gap:5px; min-height:38px }
  .dg-head { flex-wrap:wrap; gap:5px 8px }
  .dg-help { display:none }
  .dg-search { flex:1 0 145px }
  .dg-reset { order:1 }
}
</style>
