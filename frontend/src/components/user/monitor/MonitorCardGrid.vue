<template>
  <div class="monitor-card-grid" role="table" aria-label="各渠道的服务状态" :class="{ grouped }" :aria-busy="loading">
    <div class="monitor-columns monitor-heading" role="row">
      <span role="columnheader">渠道 / 模型</span>
      <span v-if="grouped" role="columnheader" class="group-col">分组</span>
      <span role="columnheader">当前状态</span>
      <div v-for="field in fields" :key="field.key" role="columnheader"
        :aria-sort="order === field.key ? direction : 'none'">
        <button type="button" @click="toggleSort(field.key)">
          {{ field.label }}
          <svg width="10" height="14" viewBox="0 0 10 14" aria-hidden="true">
            <path d="M1 6l4-4 4 4z" class="up" />
            <path d="M1 8l4 4 4-4z" class="down" />
          </svg>
        </button>
      </div>
      <span role="columnheader" class="history-title">最近检测 <small>最新在右</small></span>
      <span role="columnheader" class="time-col">上次检测</span>
      <span role="columnheader" class="sr-only">查看详情</span>
    </div>
    <template v-if="loading && items.length === 0">
      <div v-for="i in 5" :key="i" class="monitor-card-skeleton motion-safe:animate-pulse" aria-hidden="true" />
    </template>
    <template v-else>
      <MonitorCard
        v-for="item in rows"
        :key="item.id"
        :item="item"
        :grouped="grouped"
        :window="window"
        :availability-value="resolveAvailability(item)"
        @click="emit('cardClick', item)"
      />
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import type { UserMonitorView, UserMonitorDetail } from '@/api/channelMonitor'
import MonitorCard from './MonitorCard.vue'

const props = defineProps<{
  items: UserMonitorView[]
  window: '7d' | '15d' | '30d'
  loading: boolean
  detailCache: Record<number, UserMonitorDetail>
}>()

const emit = defineEmits<{
  (e: 'cardClick', item: UserMonitorView): void
}>()

function resolveAvailability(item: UserMonitorView): number | null {
  if (props.window === '7d') {
    return item.availability_7d ?? null
  }
  const detail = props.detailCache[item.id]
  if (!detail) return null
  const primary = detail.models.find(m => m.model === item.primary_model)
  if (!primary) return null
  return props.window === '15d' ? primary.availability_15d ?? null : primary.availability_30d ?? null
}

const grouped = computed(() => props.items.some(item => !!item.group_name))
const fields = [
  { key: 'availability', label: '可用率' },
  { key: 'response', label: '模型响应' },
  { key: 'ping', label: '网络延迟' },
] as const

type Field = typeof fields[number]['key']
const order = ref<Field>()
const direction = ref<'ascending' | 'descending'>('ascending')

// First click brings the best measured channels to the top. Third restores server order.
function toggleSort(key: Field) {
  const initial = key === 'availability' ? 'descending' : 'ascending'
  if (order.value !== key) {
    order.value = key
    direction.value = initial
  } else if (direction.value === initial) {
    direction.value = initial === 'ascending' ? 'descending' : 'ascending'
  } else {
    order.value = undefined
  }
}

const rows = computed(() => {
  const key = order.value
  if (!key) return props.items
  const sign = direction.value === 'ascending' ? 1 : -1
  const value = (item: UserMonitorView) => key === 'availability' ? resolveAvailability(item)
    : key === 'response' ? item.primary_latency_ms : item.primary_ping_latency_ms
  return [...props.items].sort((a, b) => {
    const left = value(a)
    const right = value(b)
    if (left == null || right == null) return Number(left == null) - Number(right == null)
    return sign * (left - right)
  })
})
</script>

<style scoped>
.monitor-card-grid {
  --time: 80px;
  --columns: minmax(160px,1.25fr) var(--group,) 72px repeat(3,minmax(84px,.6fr)) minmax(158px,1.55fr) var(--time,) 16px;
  border:1px solid var(--rule);
  background:var(--ui-surface,#11151e);
  border-radius:9px;
}
.monitor-card-grid.grouped { --group:minmax(84px,.65fr) }
.monitor-card-grid :deep(.monitor-columns) {
  display:grid;
  grid-template-columns:var(--columns);
  align-items:center;
  column-gap:clamp(10px,1.45cqi,28px);
  padding:0 clamp(12px,1.3cqi,24px);
}
.monitor-heading { position:sticky; top:0; z-index:3; font-size:12px; color:var(--ui-quiet,#9eabc1); height:36px; background:var(--ui-subtle,#171c27); border-radius:8px 8px 0 0; box-shadow:0 1px var(--rule) }
.monitor-heading button { display:flex; align-items:center; justify-content:flex-end; width:100%; color:inherit; gap:5px; white-space:nowrap }
.monitor-heading button:hover,[aria-sort=ascending],[aria-sort=descending] { color:var(--ui-ink-light,#d5e3ff) }
.monitor-heading svg { fill:var(--ui-neutral,#59667c) }
[aria-sort=ascending] .up,[aria-sort=descending] .down { fill:var(--ui-link,#9fbfff) }
.history-title { display:flex; align-items:center; justify-content:space-between; padding-inline:1cqi }
.history-title small { font-size:11px; color:var(--ui-quiet,#8994aa) }
.time-col { text-align:right }
.monitor-card-skeleton { border-top:1px solid var(--rule); height:52px; background:var(--ui-surface,#141a26) }
@container board (max-width: 980px) {
  .monitor-card-grid { --time:initial }
  .monitor-card-grid :deep(.time-col) { display:none }
}
@container board (max-width: 875px) {
  .monitor-card-grid.grouped { --group:initial }
  .monitor-card-grid :deep(.group-col) { display:none }
}
@container board (max-width: 740px) {
  .monitor-card-grid { --columns:minmax(140px,1fr) 60px repeat(3,76px) minmax(126px,1fr) 16px }
  .monitor-card-grid :deep(.monitor-columns) { column-gap:8px }
  .history-title small { display:none }
}
@container board (max-width: 660px) {
  .monitor-card-grid :deep(.monitor-columns) { grid-template-columns:repeat(3,minmax(0,1fr)); padding-inline:12px; column-gap:8px }
  .monitor-card-grid :deep(.channel-card) { padding-block:12px; row-gap:10px }
  .monitor-heading > span { display:none }
  .monitor-heading button { justify-content:flex-start }
}
</style>
