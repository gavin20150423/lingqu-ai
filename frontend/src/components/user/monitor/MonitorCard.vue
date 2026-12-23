<template>
  <div class="channel-card monitor-columns" role="row" @click="emit('click')">
    <div class="channel-head" role="cell">
      <span :title="providerLabel(item.provider)" class="provider">
        <ProviderIcon :provider="item.provider" :size="20" />
      </span>
      <div class="identity">
        <strong :title="item.name">{{ item.name }}</strong>
        <div class="models">
          <span :title="modelLabel">{{ modelLabel }}</span>
          <small v-if="item.extra_models?.length" :title="'另含 ' + item.extra_models.length + ' 个模型'">+{{ item.extra_models.length }}</small>
          <span v-if="item.group_name" class="group-inline">· {{ item.group_name }}</span>
        </div>
      </div>
    </div>
    <div v-if="grouped" role="cell" class="group-col" :title="item.group_name">{{ item.group_name || '—' }}</div>
    <div class="probe-state" role="cell" :data-state="state">
      <i />{{ probeLabels[state] }}
    </div>
    <div role="cell" class="metric">
      <span class="key">{{ window.slice(0, -1) }} 天可用率</span>
      {{ availabilityValue == null ? '—' : formatPercent(availabilityValue) }}
    </div>
    <div role="cell" class="metric">
      <span class="key">模型响应</span>
      {{ response.value }}<small>{{ response.unit }}</small>
    </div>
    <div role="cell" class="metric">
      <span class="key">网络延迟</span>
      {{ network.value }}<small>{{ network.unit }}</small>
    </div>
    <div role="cell" class="history" @click.stop>
      <MonitorTimeline compact :length="36" :buckets="item.timeline" :countdown-seconds="0" />
    </div>
    <div role="cell" class="time-col" :title="lastChecked?.full">{{ lastChecked?.label ?? '—' }}</div>
    <div role="cell" class="action">
      <button type="button" aria-haspopup="dialog" :aria-label="item.name + ' 查看详情'" @click.stop="emit('click')">
        <Icon name="chevronRight" size="sm" />
      </button>
    </div>
    <div v-if="quotaVisible" role="cell" class="quota" @click.stop>
      <MonitorQuotaView :snapshot="item.latest_quota" />
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type { UserMonitorView } from '@/api/channelMonitor'
import { useChannelMonitorFormat } from '@/composables/useChannelMonitorFormat'
import { isChannelMonitorQuotaVisible } from '@/utils/featureFlags'
import Icon from '@/components/icons/Icon.vue'
import ProviderIcon from './ProviderIcon.vue'
import MonitorTimeline from './MonitorTimeline.vue'
import MonitorQuotaView from '@/components/common/MonitorQuotaView.vue'
import { probeLabels, probeLatency, probeState } from './probeStatus'

const props = defineProps<{
  grouped?: boolean
  item: UserMonitorView
  window: '7d' | '15d' | '30d'
  availabilityValue: number | null
}>()

const emit = defineEmits<{
  (e: 'click'): void
}>()

const { providerLabel, formatMonitorModel, formatPercent } = useChannelMonitorFormat()
const response = computed(() => probeLatency(props.item.primary_latency_ms))
const network = computed(() => probeLatency(props.item.primary_ping_latency_ms))
const state = computed(() => probeState(props.item.primary_status))
const quotaVisible = computed(() => isChannelMonitorQuotaVisible() && !!props.item.latest_quota)


const modelLabel = computed(() => formatMonitorModel(props.item.primary_model))
const lastChecked = computed(() => {
  let latest = 0
  for (const point of props.item.timeline ?? []) {
    const time = Date.parse(point.checked_at)
    if (time > latest) latest = time
  }
  if (!latest) return null
  const date = new Date(latest)
  const label = date.toDateString() === new Date().toDateString()
    ? date.toLocaleTimeString('zh-CN', { hour12: false })
    : date.toLocaleDateString('zh-CN', { month: '2-digit', day: '2-digit' })
  return { label, full: date.toLocaleString('zh-CN', { hour12: false }) }
})
</script>

<style scoped>
.channel-card { font-size:13px; line-height:18px; min-height:52px; border-top:1px solid var(--rule); color:var(--ui-ink-light,#d5ddec); cursor:pointer }
.channel-card:last-child { border-radius:0 0 8px 8px }
.channel-card:hover,.channel-card:focus-within { background:var(--ui-hover,#181f2c) }
.channel-head,.models,.probe-state,.action button { display:flex; align-items:center; min-width:0 }
.channel-head { gap:11px; padding:7px 0 }
.identity { min-width:0; flex:auto }
.identity strong,.models span,.group-col { display:block; overflow:hidden; white-space:nowrap; text-overflow:ellipsis }
.identity strong { font-weight:550; color:var(--ui-ink-light,#eef3fc); font-size:13px }
.provider { display:grid; place-items:center; width:22px; flex:none }
.models { gap:5px; font-size:12px; line-height:17px; color:var(--ui-quiet,#8f9eb6); margin-top:1px }
.models .group-inline,.key { display:none }
.models small { font-size:11px; color:var(--ui-secondary,#acbdd8); flex:none; white-space:nowrap }
.probe-state { color:var(--probe,var(--ui-quiet,#9caac1)); gap:7px; font-size:12px; white-space:nowrap }
.probe-state i { background:currentColor; height:6px; width:6px; border-radius:50% }
.group-col,.time-col { color:var(--ui-secondary,#a6b2c8); font-size:12px }
.metric,.time-col { text-align:right; white-space:nowrap }
.metric small { margin-left:3px; font-size:11px; color:var(--ui-quiet,#93a2ba) }
.history { margin-inline:1cqi; min-width:0; container-type:inline-size; cursor:default }
.action button { height:30px; width:100%; justify-content:center; color:var(--ui-quiet,#8493ac) }
.channel-card:hover .action button,.action button:focus-visible { color:var(--ui-link,#afcaff) }
.quota { grid-column:1 / -1; padding:0 0 10px; min-width:0; cursor:default }
@container board (max-width: 875px) {
  .models .group-inline { display:block; flex-shrink:.5 }
}
@container board (max-width: 660px) {
  .channel-card.monitor-columns { position:relative }
  .channel-head { grid-column:span 2; padding:0; gap:7px }
  .probe-state { justify-self:end; margin-right:18px }
  .action { position:absolute; right:5px; top:15px }
  .action button { width:22px }
  .metric { text-align:left }
  .key { display:block; font-size:11px; color:var(--ui-quiet,#93a2ba) }
  .history { grid-column:1/-1; margin:0 }
}
</style>
