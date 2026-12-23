<template>
  <header class="monitor-head">
    <div role="status" :class="{ 'sr-only': items.length && !loadFailed }">
      <h1>{{ summary.title }}</h1>
      <p v-if="!items.length || loadFailed">{{ summary.description }}</p>
    </div>
    <dl v-if="items.length" class="status-counts" aria-label="按最近检测结果筛选">
      <div :class="{ selected: !filter }">
        <dt><button type="button" :aria-pressed="!filter" @click="emit('filter', '')">全部</button></dt>
        <dd>{{ items.length }}</dd>
      </div>
      <div v-for="(label, state) in probeLabels" :key="state" :data-state="state" :class="{ selected: filter === state }">
        <dt>
          <button type="button" :aria-pressed="filter === state" @click="emit('filter', state)">
            <i />{{ label }}
          </button>
        </dt>
        <dd>{{ counts[state] }}</dd>
      </div>
    </dl>
    <div class="refresh-controls">
      <span v-if="updatedAt"><span class="refresh-label">{{ loadFailed ? '上次成功更新' : '更新于' }}</span> {{ updatedAt }}</span>
      <select v-model="interval" aria-label="自动刷新间隔">
        <option :value="0">手动刷新</option>
        <option v-for="seconds in autoRefresh.intervals" :key="seconds" :value="seconds">
          每 {{ seconds }} 秒刷新
        </option>
      </select>
      <button type="button" aria-label="刷新服务状态" :disabled="busy" @click="emit('refresh')">
        <Icon name="refresh" size="sm" :class="{ 'motion-safe:animate-spin': busy }" />
        <span v-if="loadFailed">重试</span>
      </button>
    </div>
  </header>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type { UserMonitorView } from '@/api/channelMonitor'
import type { useAutoRefresh } from '@/composables/useAutoRefresh'
import Icon from '@/components/icons/Icon.vue'
import { probeLabels, probeState } from './probeStatus'

export type MonitorWindow = '7d' | '15d' | '30d'

const props = defineProps<{
  filter?: keyof typeof probeLabels | ''
  items: UserMonitorView[]
  loading: boolean
  loadFailed: boolean
  updatedAt: string
  autoRefresh: ReturnType<typeof useAutoRefresh>
}>()

const emit = defineEmits<{
  (e: 'filter', value: keyof typeof probeLabels | ''): void
  (e: 'refresh'): void
  (e: 'update:window', range: MonitorWindow): void
}>()
const busy = computed(() => props.loading || props.autoRefresh.fetching.value)
const interval = computed({
  get: () => props.autoRefresh.enabled.value ? props.autoRefresh.intervalSeconds.value : 0,
  set: (value: number) => {
    if (value) props.autoRefresh.setInterval(value)
    props.autoRefresh.setEnabled(value > 0)
  },
})

const counts = computed(() => {
  const totals = { healthy: 0, warning: 0, critical: 0, unknown: 0 }
  for (const item of props.items) totals[probeState(item.primary_status)]++
  return totals
})

const summary = computed(() => {
  const total = props.items.length
  const { healthy, warning, critical, unknown } = counts.value
  if (props.loadFailed) {
    return {
      state: 'unavailable',
      title: '暂时无法更新服务状态',
      description: total ? '下方保留了上次的检测结果。请稍后重新加载。' : '未能获取检测结果，请稍后重新加载。',
    } as const
  }
  if (!total) {
    if (busy.value) return { state: 'loading', title: '正在获取服务状态', description: '正在读取各渠道的检测结果。' } as const
    return {
      state: 'unknown',
      title: '暂无可查看的检测数据',
      description: '当前账户下没有可展示的监控渠道，暂时无法判断服务是否正常。',
    } as const
  }
  if (critical || warning) {
    return {
      state: critical ? 'critical' : 'warning',
      title: critical ? `${critical} 个渠道最近一次检测异常` : `${warning} 个渠道出现波动`,
      description: healthy ? `建议优先使用检测正常的 ${healthy} 个渠道。点击下方渠道可查看各模型的表现。` : '如遇调用失败，请稍后重试，或查看其他可用渠道。',
    } as const
  }
  if (unknown) {
    return {
      state: 'unknown',
      title: healthy ? `${healthy} 个渠道正常，${unknown} 个待检测` : '正在等待首次检测',
      description: '待检测的渠道尚无结果，暂时无法判断是否可用。',
    } as const
  }
  return {
    state: 'healthy',
    title: '服务运行正常',
    description: total === 1 ? '当前渠道已通过最近一次检测。' : `${total} 个监控渠道均已通过最近一次检测。`,
  } as const
})
</script>

<style scoped>
.monitor-head,.status-counts,.status-counts div,.status-counts button,.refresh-controls,.refresh-controls button { display:flex; align-items:center }
.monitor-head { flex-wrap:wrap; border-bottom:1px solid var(--ui-line-light,#272d3b); gap:8px 20px; font-size:13px; color:var(--ui-secondary,#a8b2c6) }
.monitor-head [role=status]:not(.sr-only) { padding:4px 0 12px; flex:auto }
.monitor-head h1 { margin:0; font-size:14px; color:var(--fg); font-weight:550 }
.monitor-head p { margin:4px 0 0; font-size:12px }
.status-counts { gap:clamp(16px,2.3cqi,30px); margin:0; max-width:100%; overflow:auto; scrollbar-width:none }
.status-counts div { position:relative; flex:none; gap:7px; height:43px; padding-bottom:6px; border-bottom:2px solid transparent }
.status-counts button { gap:6px; white-space:nowrap; color:inherit }
.status-counts button::after { position:absolute; content:''; inset:0 }
.status-counts button:focus-visible { outline:none }
.status-counts button:focus-visible::after { outline:2px solid var(--ui-link,#85adf8); outline-offset:-2px; border-radius:6px }
.status-counts dd { margin:0; font-size:12px; color:var(--ui-quiet,#8b98ae); pointer-events:none }
.status-counts div:hover,.status-counts .selected { color:var(--ui-ink-light,#edf2ff) }
.status-counts .selected { border-color:var(--ui-link,#95b4ff); font-weight:550 }
.status-counts .selected dd { color:var(--ui-link,#afcaff) }
.status-counts i { width:6px; height:6px; border-radius:50%; background:var(--probe,var(--ui-quiet,#8190a9)) }
.refresh-controls { gap:7px; margin:0 0 9px auto; color:var(--ui-quiet,#97a4ba); font-size:12px }
.refresh-controls > span { margin-right:6px }
.refresh-controls select,.refresh-controls button { height:30px; border:1px solid var(--ui-line-light,#2b3242); color:var(--ui-secondary,#c9d3e5); background:var(--ui-surface,#141923); border-radius:6px; cursor:pointer; padding-inline:8px; gap:5px }
.refresh-controls button:disabled { opacity:.5; cursor:wait }
.refresh-controls button:hover,.refresh-controls select:hover { border-color:var(--ui-neutral,#55657e) }
@container board (max-width: 740px) {
  .refresh-label { display:none }
}
@container board (max-width: 660px) {
  .refresh-controls { order:-1; margin:0 0 0 auto }
  .status-counts { width:100%; justify-content:space-between; gap:12px }
  .status-counts div { height:36px; padding-bottom:2px }
}
@container board (max-width: 390px) {
  .status-counts { font-size:12px; gap:7px }
  .status-counts div { gap:3px }
  .status-counts i { display:none }
}
</style>
