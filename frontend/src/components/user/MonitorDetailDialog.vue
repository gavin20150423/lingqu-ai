<template>
  <BaseDialog
    :show="show"
    :title="title"
    width="wide"
    @close="$emit('close')"
  >
    <section v-if="show && timeline?.length" class="history">
      <div class="legend">
        <span>{{ english ? 'Model response' : '模型响应' }}</span>
        <span>{{ english ? 'Network latency' : '网络延迟' }}</span>
      </div>
      <MonitorTimeline :buckets="timeline" :countdown-seconds="0" />
    </section>
    <div v-if="loading" class="py-8 text-center text-sm text-gray-500">
      {{ t('common.loading') }}
    </div>
    <div v-else-if="!detail" class="py-8 text-center text-sm text-gray-500">
      {{ t('channelStatus.detailLoadError') }}
    </div>
    <div v-else-if="!detail.models?.length" class="py-8 text-center text-sm text-gray-400">
      {{ t('channelStatus.empty.title') }}
    </div>
    <div v-else class="model-details">
      <section v-for="m in detail.models" :key="m.model">
        <header>
          <strong>{{ formatMonitorModel(m.model) }}</strong>
          <span :data-state="probeState(m.latest_status)">
            {{ english ? statusLabel(m.latest_status) : probeLabels[probeState(m.latest_status)] }}
          </span>
        </header>
        <dl>
          <div>
            <dt>{{ english ? 'Latest response' : '最新响应时间' }}</dt>
            <dd>{{ displayLatency(m.latest_latency_ms) }}</dd>
          </div>
          <div>
            <dt>{{ english ? '7-day average' : '7 天平均响应' }}</dt>
            <dd>{{ displayLatency(m.avg_latency_7d_ms) }}</dd>
          </div>
          <div>
            <dt>{{ t('channelStatus.detailColumns.availability7d') }}</dt>
            <dd>{{ formatPercent(m.availability_7d) }}</dd>
          </div>
          <div>
            <dt>{{ t('channelStatus.detailColumns.availability15d') }}</dt>
            <dd>{{ formatPercent(m.availability_15d) }}</dd>
          </div>
          <div>
            <dt>{{ t('channelStatus.detailColumns.availability30d') }}</dt>
            <dd>{{ formatPercent(m.availability_30d) }}</dd>
          </div>
        </dl>
      </section>
    </div>

    <template #footer>
      <div class="flex justify-end">
        <button @click="$emit('close')" class="btn btn-secondary">
          {{ t('channelStatus.closeDetail') }}
        </button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'
import {
  status as fetchChannelMonitorDetail,
  type UserMonitorDetail,
  type MonitorTimelinePoint,
} from '@/api/channelMonitor'
import MonitorTimeline from './monitor/MonitorTimeline.vue'
import { probeLabels, probeLatency, probeState } from './monitor/probeStatus'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { useChannelMonitorFormat } from '@/composables/useChannelMonitorFormat'

const props = defineProps<{
  show: boolean
  monitorId: number | null
  title: string
  timeline?: MonitorTimelinePoint[]
  detailOverride?: UserMonitorDetail | null
}>()

defineEmits<{
  (e: 'close'): void
}>()

const { t, locale } = useI18n()
const english = computed(() => locale?.value?.startsWith('en'))
const appStore = useAppStore()
const { statusLabel, formatPercent, formatMonitorModel } = useChannelMonitorFormat()

function displayLatency(ms: number | null) {
  const { value, unit } = probeLatency(ms)
  if (!unit) return value
  return value + ' ' + (english.value ? (unit === '秒' ? 's' : 'ms') : unit)
}

const detail = ref<UserMonitorDetail | null>(null)
const loading = ref(false)
let requestVersion = 0

async function load(id: number) {
  const version = ++requestVersion
  detail.value = null
  loading.value = true
  try {
    const result = await fetchChannelMonitorDetail(id)
    if (version === requestVersion) detail.value = result
  } catch (err: unknown) {
    if (version !== requestVersion) return
    appStore.showError(extractApiErrorMessage(err, t('channelStatus.detailLoadError')))
  } finally {
    if (version === requestVersion) loading.value = false
  }
}

watch(
  () => [props.show, props.monitorId] as const,
  ([show, id], _, onCleanup) => {
    onCleanup(() => { requestVersion++ })
    if (!show) {
      detail.value = null
      return
    }
    if (props.detailOverride) {
      detail.value = props.detailOverride
      loading.value = false
      return
    }
    if (id != null) void load(id)
  },
  { immediate: true },
)
</script>

<style scoped>
.history { container:channel / inline-size; margin-bottom:20px }
.legend { display:flex; gap:18px; color:#a3b0c6; font-size:12px; margin:0 0 8px }
.legend span::before { content:''; display:inline-block; width:13px; height:2px; background:#7bb2ff; margin:0 6px 3px 0 }
.legend span + span::before { background:#b097ff }
.model-details section + section { margin-top: 16px; padding-top: 16px; border-top: 1px solid #283143; }
header { display: flex; flex-wrap: wrap; justify-content: space-between; gap: 8px; align-items: center; }
header strong { font-size: 15px; font-weight: 600; overflow-wrap: anywhere; color: #e7efff; }
header span { border-radius: 7px; padding: 4px 9px; color: #b8c5da; background: #202b3b; font-size: 12px; }
[data-state="healthy"] { color: #5de0c3; background: #123333; }
[data-state="warning"] { color: #ffca79; background: #382d22; }
[data-state="critical"] { color: #ff889e; background: #39212e; }
dl { margin-top: 12px; display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100px, 100%), 1fr)); gap: 12px; }
dt { font-size: 12px; color: #a9b7cf; }
dd { font-size: 15px; color: #ecf1fb; font-variant-numeric: tabular-nums; }
</style>
