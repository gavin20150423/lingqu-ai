<template>
  <section v-if="current" class="studio-announcement" aria-label="平台公告"
    @keydown.left.exact.prevent="step(-1)" @keydown.right.exact.prevent="step(1)">
    <span class="tag" aria-hidden="true">
      <svg width="17" height="17" viewBox="0 0 24 24" fill="none" stroke="currentColor"
        stroke-linecap="round" stroke-linejoin="round" stroke-width="2">
        <path d="M8 8H5a3 3 0 0 0 0 6h3l9 4V4L8 8Zm0 0v6m-3 0 1.6 6h3l-1.2-5.8M20 8l1.5-1m-1 4H22m-2 3 1.5 1"/>
      </svg>
      <b>公告</b>
    </span>
    <button type="button" class="message" aria-haspopup="dialog" :aria-label="'查看公告详情，' + current.title"
      :title="current.title" @click="emit('open', current)"
      @pointerenter="$event.pointerType === 'mouse' && (hovered = true)" @pointerleave="hovered = false"
      @focus="keyboardFocus = ($event.target as HTMLElement).matches(':focus-visible')" @blur="keyboardFocus = false">
      <span ref="viewport" class="viewport">
        <span :key="version(current)" class="track" :class="{ scrolling, paused }"
          :style="{ animationDuration: seconds + 's' }" @animationiteration="!paused && step(1)">
          <span v-for="n in scrolling ? 2 : 1" :key="n" class="copy" :aria-hidden="n > 1">
            <strong>{{ current.title }}</strong><span v-if="body">{{ body }}</span>
          </span>
        </span>
      </span>
      <span class="detail"><span>查看</span>详情<Icon name="chevronRight" size="xs" :stroke-width="2.5" /></span>
    </button>
    <div class="controls">
      <template v-if="visible.length > 1">
        <button class="action prev" type="button" aria-label="上一条公告" title="上一条公告" @click="step(-1)">
          <Icon name="chevronLeft" size="sm" :stroke-width="2.2" />
        </button>
        <span class="position">{{ index + 1 }}/{{ visible.length }}</span>
        <button class="action next" type="button" aria-label="下一条公告" title="下一条公告" @click="step(1)">
          <Icon name="chevronRight" size="sm" :stroke-width="2.2" />
        </button>
      </template>
      <button v-if="!reduced && (scrolling || visible.length > 1)" class="action" type="button"
        :aria-label="stopped ? '继续播放公告' : '暂停播放公告'" :title="stopped ? '继续播放' : '暂停播放'"
        @click="stopped = !stopped">
        <Icon v-if="stopped" name="play" size="sm" />
        <svg v-else width="14" height="14" viewBox="0 0 14 14" stroke="currentColor" stroke-width="2" stroke-linecap="round">
          <path d="M4 3v8m6-8v8"/>
        </svg>
      </button>
      <button class="action close" type="button" aria-label="暂时关闭公告栏" title="在本标签页暂时隐藏这批公告" @click="hide">
        <Icon name="x" size="sm" :stroke-width="2.2" />
      </button>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useMediaQuery } from '@vueuse/core'
import { marked } from 'marked'
import DOMPurify from 'dompurify'
import Icon from '@/components/icons/Icon.vue'
import type { UserAnnouncement } from '@/types'

const props = defineProps<{ items: UserAnnouncement[]; userId: number; dialogOpen: boolean }>()
const emit = defineEmits<{ open: [item: UserAnnouncement] }>()
const reduced = useMediaQuery('(prefers-reduced-motion: reduce)')
const index = ref(0)
const now = ref(Date.now())
const stopped = ref(false)
const keyboardFocus = ref(false)
const hovered = ref(false)
const hidden = ref(document.hidden)
const paused = computed(() => stopped.value || hovered.value || keyboardFocus.value || hidden.value || props.dialogOpen)

const version = (item: UserAnnouncement) => item.id + '/' + item.updated_at
const storageKey = 'lingqu:announcement-bar:' + props.userId
const dismissed = ref(new Set<string>())
try {
  const saved = JSON.parse(sessionStorage.getItem(storageKey) || '[]')
  if (Array.isArray(saved)) dismissed.value = new Set(saved)
} catch { /* Storage is optional. */ }

const visible = computed(() => {
  const seen = new Set<number>()
  return props.items.filter(item => {
    if (seen.has(item.id) || dismissed.value.has(version(item))) return false
    if (item.ends_at && Date.parse(item.ends_at) <= now.value) return false
    if (item.starts_at && Date.parse(item.starts_at) > now.value) return false
    seen.add(item.id)
    return true
  })
})
const current = computed(() => visible.value[index.value])
const batch = computed(() => visible.value.map(version).join(','))
watch(batch, () => { index.value = 0 }, { flush: 'sync' })

// The shell is keyed by user. Keep only version identifiers, never announcement text or read receipts.
function hide() {
  const versions = [...dismissed.value, ...visible.value.map(version)].slice(-100)
  dismissed.value = new Set(versions)
  hovered.value = keyboardFocus.value = stopped.value = false
  try { sessionStorage.setItem(storageKey, JSON.stringify(versions)) } catch { /* Hidden for this mount. */ }
}

const body = computed(() => {
  const item = current.value
  if (!item) return ''
  const html = marked.parse(item.content, { async: false })
  const text = DOMPurify.sanitize(html, { ALLOWED_TAGS: [], RETURN_DOM_FRAGMENT: true })
    ?.textContent?.replace(/\s+/g, ' ').trim() ?? ''
  return text === item.title ? '' : text
})

const viewport = ref<HTMLElement>()
const overflow = ref(false)
const seconds = ref(0)
const scrolling = computed(() => !reduced.value && overflow.value)

function measure() {
  const container = viewport.value
  const copy = container?.querySelector<HTMLElement>('.copy')
  overflow.value = !!(container && copy && copy.offsetWidth > container.clientWidth)
  seconds.value = Math.max(9, ((copy?.offsetWidth ?? 0) + 48) / 50)
}

watch([viewport, current], ([container], _, cleanup) => {
  measure()
  const copy = container?.querySelector<HTMLElement>('.copy')
  if (!copy || !container || typeof ResizeObserver === 'undefined') return
  const observer = new ResizeObserver(measure)
  observer.observe(container)
  observer.observe(copy)
  cleanup(() => observer.disconnect())
}, { flush: 'post' })

function step(delta: 1 | -1) {
  const count = visible.value.length
  if (count > 1) index.value = (index.value + delta + count) % count
}

// Let a long message finish its entire pass before switching.
watch([batch, index, scrolling, paused, reduced], (_, __, cleanup) => {
  if (visible.value.length < 2 || scrolling.value || paused.value || reduced.value) return
  const timer = setTimeout(() => step(1), 8000)
  cleanup(() => clearTimeout(timer))
}, { immediate: true })

function visibilityChanged() {
  hidden.value = document.hidden
  now.value = Date.now()
}
// An announcement may expire while the user is reading or composing a message.
watch([() => props.items, now], ([items, time], _, cleanup) => {
  const next = items.flatMap(item => [item.starts_at, item.ends_at])
    .map(value => Date.parse(value || '')).filter(date => date > time)
  if (!next.length) return
  const delay = Math.min(...next) - Date.now()
  const timer = setTimeout(() => { now.value = Date.now() }, Math.min(delay, 2_147_483_647))
  cleanup(() => clearTimeout(timer))
}, { immediate: true })

onMounted(() => {
  document.addEventListener('visibilitychange', visibilityChanged)
  window.addEventListener('resize', measure)
})
onBeforeUnmount(() => {
  document.removeEventListener('visibilitychange', visibilityChanged)
  window.removeEventListener('resize', measure)
})
</script>

<style scoped>
.studio-announcement {
  display:flex; align-items:center; min-width:0; gap:12px;
  height:var(--studio-announcement-height,42px); padding:0 var(--workspace-gutter);
  color:#34210f; background:linear-gradient(105deg,#ffda62,#ffe192 46%,#ffbd80);
  font-size:14px; line-height:20px;
}
.tag, .controls, .action, .detail { display:inline-flex; align-items:center; justify-content:center; flex:none }
.tag { gap:5px; padding:0 9px; height:26px; border-radius:7px; background:#34210f; color:#ffdf7d; font-size:13px }
.studio-announcement button:focus-visible { outline:2px solid #512905; outline-offset:1px }
.message { display:flex; align-items:center; min-width:0; flex:1; gap:12px; height:32px; border-radius:6px; white-space:nowrap }
.viewport { min-width:0; flex:1; overflow:hidden; text-align:left }
.track, .copy { display:flex; width:max-content; align-items:center; gap:12px }
.track { gap:48px }
.copy strong { font-weight:700 }
.copy > span { color:#553519 }
.detail { height:26px; padding:0 8px 0 10px; border-radius:7px; font-size:12px; font-weight:600; background:#ffffff60 }
.detail svg { margin-left:3px }
.message:hover .detail { background:#ffffffa6 }
.position { min-width:28px; text-align:center; font-size:12px; font-weight:600 }
.action { width:30px; height:30px; border-radius:7px }
.action:hover { background:#5129051a }
.close:not(:first-child) { position:relative; margin-left:13px }
.close:not(:first-child)::before { content:''; position:absolute; left:-7px; width:1px; height:16px; background:#51290545 }
.scrolling { animation:announcement-scroll linear infinite; animation-delay:1.5s }
.paused { animation-play-state:paused }
@keyframes announcement-scroll {
  from { transform:translateX(0) }
  to { transform:translateX(calc(-50% - 24px)) }
}
@media (max-width:640px) {
  .studio-announcement, .message { gap:6px; font-size:13px }
  .studio-announcement { padding-inline:8px }
  .tag { font-size:12px; gap:3px; padding-inline:6px }
  .detail { padding-inline:6px }
  .detail > span, .detail svg { display:none }
  .close:not(:first-child) { margin-left:5px }
  .close:not(:first-child)::before { left:-3px }
}
@media (max-width:420px) {
  .position { display:none }
}
@media (max-width:359px) {
  .tag svg { display:none }
}
@media (prefers-reduced-motion:reduce) {
  .track, .copy { display:block; width:100%; overflow:hidden; text-overflow:ellipsis }
  .copy strong { margin-right:8px }
}
</style>
