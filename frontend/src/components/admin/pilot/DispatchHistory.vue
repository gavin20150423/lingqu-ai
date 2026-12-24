<template>
  <div class="dh-history" :class="{ 'dh-expanded': expanded }" :aria-busy="!timeline">
    <span v-if="!timeline" class="dh-message">读取中…</span>
    <span v-else-if="timeline.loaded === false" class="dh-message">
      读取失败
      <button type="button" aria-label="重新读取探测历史" @click.stop="emit('retry')">重试</button>
    </span>
    <template v-else>
      <div v-for="row in rows" :key="row.name" class="dh-row">
        <span class="dh-label" :title="row.name">{{ expanded ? row.name : row.name.slice(0, 2) }}</span>
        <span v-if="row.points.length" class="dh-track" :aria-label="row.name + '，最近 ' + row.points.length + ' 次'" role="list">
          <span v-for="n in limit - row.points.length" :key="'empty-' + n" class="dh-slot" aria-hidden="true"></span>
          <span v-for="(point, i) in row.points" :key="i" class="dh-slot" :data-state="point.status"
            role="listitem" :title="point.title" :aria-label="point.title"></span>
        </span>
        <span v-else>暂无记录</span>
      </div>
    </template>
  </div>
</template>

<script lang="ts">
const formatter = new Intl.DateTimeFormat('zh-CN', {
  month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false
})
</script>

<script setup lang="ts">
import { computed } from 'vue'
import { ms, statusLabels, type Timeline, type TimelinePoint } from './DispatchData'

const props = withDefaults(defineProps<{ timeline?: Timeline, expanded?: boolean }>(), { expanded: false })
const emit = defineEmits<{ retry: [] }>()
const limit = computed(() => props.expanded ? 60 : 24)

function describe(point: TimelinePoint) {
  const date = new Date(point.checkedAt)
  const parts = [Number.isNaN(date.valueOf()) ? '—' : formatter.format(date), statusLabels[point.status] || point.status]
  if (point.ttftMs != null) parts.push('首字 ' + ms(point.ttftMs))
  if (point.pingMs != null && point.pingMs !== point.ttftMs) parts.push('延迟 ' + ms(point.pingMs))
  return { status: point.status, title: parts.join(' · ') }
}

const rows = computed(() => [
  { name: '真实请求', points: props.timeline?.usageTimeline?.slice(-limit.value).map(describe) ?? [] },
  { name: '主动探测', points: props.timeline?.probeTimeline?.slice(-limit.value).map(describe) ?? [] }
])
</script>

<style scoped>
.dh-history {
  display: grid;
  align-content: center;
  gap: 4px;
  width: clamp(168px, 12vw, 198px);
  min-height: 36px;
  color: var(--adm-muted);
  font-size: 11px;
  line-height: 16px;
  text-align: left;
}
.dh-expanded { width: 100%; gap: 10px; font-size: 12px }
.dh-row, .dh-message { display: flex; align-items: center; gap: 8px }
.dh-label { flex: none; white-space: nowrap }
.dh-message button { color: var(--adm-accent); font-weight: 500 }
.dh-message button:hover { text-decoration: underline }
.dh-track { display: flex; flex: 1; gap: 2px; height: 12px; min-width: 0 }
.dh-expanded .dh-track { height: 17px; gap: clamp(1px, .15vw, 2px) }
.dh-slot { flex: 1; min-width: 0; border-radius: 2px; background: var(--adm-line) }
.dh-slot[data-state] { cursor: help; transition: transform .12s ease }
.dh-slot[data-state]:hover { transform: scaleY(1.24) }
.dh-slot:is([data-state=healthy], [data-state=ok], [data-state=success]) { background: var(--dp-green) }
.dh-slot[data-state=degraded] { background: color-mix(in srgb, var(--dp-orange) 58%, #ffce31) }
.dh-slot:is([data-state=failed], [data-state=failure], [data-state=unhealthy]) { background: var(--dp-red) }
.dh-slot[data-state=cooldown] { background: #9265d8 }
.dark .dh-slot[data-state=cooldown] { background: #bc9aff }
@media (prefers-reduced-motion: reduce) {
  .dh-slot[data-state] { transition: none }
}
</style>
