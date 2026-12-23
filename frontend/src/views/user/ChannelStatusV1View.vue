<template>
  <div class="channel-board">
    <MonitorHero
      :items="items"
      :filter="statusFilter"
      :loading="loading"
      :load-failed="loadFailed"
      :updated-at="updatedAt"
      :auto-refresh="autoRefresh"
      @filter="statusFilter = $event"
      @update:window="handleWindowChange"
      @refresh="refresh()"
    />

    <MonitorNextSteps v-if="!items.length && !loading" />

    <section v-if="items.length" class="channel-tools" aria-label="渠道筛选">
      <div class="filter-controls">
        <label class="channel-search">
          <Icon name="search" size="sm" />
          <input v-model="query" type="search" placeholder="搜索渠道、模型或分组" aria-label="搜索渠道或模型" />
        </label>
        <select v-if="providerOptions.length > 1 || providerFilter" v-model="providerFilter" aria-label="按平台筛选">
          <option value="">全部平台</option>
          <option v-for="provider in providerOptions" :key="provider" :value="provider">
            {{ providerLabel(provider) }}
          </option>
        </select>
        <select v-if="groupOptions.length > 1 || groupFilter" v-model="groupFilter" aria-label="按渠道分组筛选">
          <option value="">全部分组</option>
          <option v-for="group in groupOptions" :key="group" :value="group">{{ group }}</option>
        </select>
        <button v-if="query || providerFilter || groupFilter || statusFilter" type="button" class="reset" @click="resetFilters">
          清空筛选
        </button>
      </div>
      <div class="range-tools">
        <RouterLink to="/available-channels">可用渠道 <Icon name="arrowRight" size="xs" /></RouterLink>
        <div class="window-picker" role="group" aria-label="可用率统计范围">
          <span>可用率</span>
          <button
            v-for="option in windowOptions"
            :key="option"
            type="button"
            :aria-pressed="currentWindow === option"
            @click="handleWindowChange(option)"
          >
            {{ t(`channelStatus.windowTab.${option}`) }}
          </button>
        </div>
      </div>
    </section>

    <p v-if="detailFailed && currentWindow !== '7d'" role="status" class="detail-warning">
      部分渠道的可用率暂时无法更新，请稍后刷新。
    </p>
    <div v-if="items.length && !filteredItems.length" class="no-match" role="status">
      没有符合条件的渠道
      <button class="reset" type="button" @click="resetFilters">显示全部渠道</button>
    </div>
    <MonitorCardGrid
      v-else-if="filteredItems.length || loading"
      :items="filteredItems"
      :window="currentWindow"
      :loading="loading"
      :detail-cache="detailCache"
      @card-click="openDetail"
    />

    <details v-if="items.length" class="monitor-help">
      <summary>如何看懂这些指标？</summary>
      <div>
        <h3><Icon name="chartBar" size="sm" />检测记录</h3>
        <p>从左到右展示最近 36 次检测。悬停查看单次结果，点击渠道查看完整曲线。</p>
      </div>
      <div>
        <h3><Icon name="checkCircle" size="sm" />可用率</h3>
        <p>所选天数内，检测结果为可用的比例。数值越高，说明这段时间越稳定。</p>
      </div>
      <div>
        <h3><Icon name="clock" size="sm" />响应时间</h3>
        <p>模型响应是完成检测请求的耗时，网络延迟反映连接速度。点击表头可以按耗时排序。</p>
      </div>
    </details>

    <MonitorDetailDialog
      :show="showDetail"
      :monitor-id="detailTarget?.id ?? null"
      :title="detailTitle"
      :timeline="detailTarget?.timeline"
      :detail-override="detailTarget ? detailCache[detailTarget.id] : null"
      @close="closeDetail"
    />
  </div>
</template>

<script setup lang="ts">
import { ref, reactive, computed, onMounted, onBeforeUnmount, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'
import {
  list as listChannelMonitorViews,
  status as fetchChannelMonitorDetail,
  type UserMonitorView,
  type UserMonitorDetail,
} from '@/api/channelMonitor'
import MonitorHero, { type MonitorWindow } from '@/components/user/monitor/MonitorHero.vue'
import { probeState } from '@/components/user/monitor/probeStatus'
import MonitorNextSteps from '@/components/user/monitor/MonitorNextSteps.vue'
import Icon from '@/components/icons/Icon.vue'
import { useChannelMonitorFormat } from '@/composables/useChannelMonitorFormat'
import MonitorCardGrid from '@/components/user/monitor/MonitorCardGrid.vue'
import MonitorDetailDialog from '@/components/user/MonitorDetailDialog.vue'
import { DEFAULT_INTERVAL_SECONDS } from '@/constants/channelMonitor'
import { useAutoRefresh } from '@/composables/useAutoRefresh'

const { t } = useI18n()
const appStore = useAppStore()
const { providerLabel, formatMonitorModel } = useChannelMonitorFormat()

// ── State ──
const items = ref<UserMonitorView[]>([])
const loading = ref(true)
const loadFailed = ref(false)
const updatedAt = ref('')
const currentWindow = ref<MonitorWindow>('7d')
const detailCache = reactive<Record<number, UserMonitorDetail>>({})
const showDetail = ref(false)
const detailTarget = ref<UserMonitorView | null>(null)

let abortController: AbortController | null = null

const autoRefresh = useAutoRefresh({
  storageKey: 'channel-status-auto-refresh',
  intervals: [30, 60, 120] as const,
  defaultInterval: DEFAULT_INTERVAL_SECONDS,
  defaultEnabled: true,
  onRefresh: () => refresh(true),
  shouldPause: () => document.hidden || loading.value,
})

// ── Computed ──
const statusFilter = ref<ReturnType<typeof probeState> | ''>('')
const providerFilter = ref('')
const groupFilter = ref('')
const query = ref('')
const providerOptions = computed(() => Array.from(new Set(items.value.map(item => item.provider).filter(Boolean))))

const groupOptions = computed(() => {
  const preferredOrder = ['aws', 'kiro', 'max', 'plus', 'pro', '福利特价', '福利特价！！！']
  const groups = Array.from(new Set(items.value.map(item => item.group_name).filter(Boolean)))
  groups.sort((a, b) => {
    const aIndex = preferredOrder.indexOf(a)
    const bIndex = preferredOrder.indexOf(b)
    if (aIndex === -1 && bIndex === -1) return a.localeCompare(b)
    if (aIndex === -1) return 1
    if (bIndex === -1) return -1
    return aIndex - bIndex
  })
  return groups
})

const windowOptions: MonitorWindow[] = ['7d', '15d', '30d']

const filteredItems = computed(() => {
  const term = query.value.trim().toLowerCase()
  return items.value.filter(item => {
    if (statusFilter.value && probeState(item.primary_status) !== statusFilter.value) return false
    if (providerFilter.value && item.provider !== providerFilter.value) return false
    if (groupFilter.value && item.group_name !== groupFilter.value) return false
    return !term || [
      item.name, item.group_name, providerLabel(item.provider), formatMonitorModel(item.primary_model),
      ...(item.extra_models || []).map(entry => formatMonitorModel(entry.model)),
    ].some(text => text?.toLowerCase().includes(term))
  })
})

function resetFilters() {
  statusFilter.value = ''
  providerFilter.value = ''
  groupFilter.value = ''
  query.value = ''
}

const detailTitle = computed(() => {
  return detailTarget.value?.name || t('channelStatus.detailTitle')
})

// ── Loaders ──
async function reload(silent = false) {
  if (abortController) abortController.abort()
  const ctrl = new AbortController()
  abortController = ctrl
  if (!silent) loading.value = true
  try {
    const res = await listChannelMonitorViews({ signal: ctrl.signal })
    if (ctrl.signal.aborted || abortController !== ctrl) return
    const nextItems = Array.isArray(res.items) ? res.items : []
    // Keep the last populated board during a transient empty background
    // response; only a manual refresh may intentionally clear the list.
    if (!silent || nextItems.length > 0 || items.value.length === 0) {
      items.value = nextItems
      loadFailed.value = false
      updatedAt.value = new Date().toLocaleTimeString('zh-CN', { hour12: false })
      if (currentWindow.value === '7d') {
        for (const id of Object.keys(detailCache)) delete detailCache[Number(id)]
      }
      if (!providerOptions.value.some(p => p === providerFilter.value)) providerFilter.value = ''
      if (!groupOptions.value.includes(groupFilter.value)) groupFilter.value = ''
      return true
    } else {
      loadFailed.value = true
    }
  } catch (err: unknown) {
    const e = err as { name?: string; code?: string }
    if (e?.name === 'AbortError' || e?.code === 'ERR_CANCELED') return
    loadFailed.value = true
    if (!silent) appStore.showError(extractApiErrorMessage(err, t('channelStatus.loadError')))
  } finally {
    if (abortController === ctrl) {
      loading.value = false
      autoRefresh.resetCountdown()
      abortController = null
    }
  }
}

async function refresh(silent = false) {
  if (!(await reload(silent))) return
  await ensureDetailsForWindow(!silent || !batch)
}

// The list already includes 7-day availability. Both longer periods use
// the same detail response. Bound fan-out for accounts with many channels.
const detailFailed = ref(false)
let batch: Promise<void> | undefined
let detailController: AbortController | undefined

function stopDetails() {
  detailController?.abort()
  detailController = undefined
  batch = undefined
}

function ensureDetailsForWindow(force = false) {
  if (currentWindow.value === '7d') {
    stopDetails()
    return
  }
  if (batch && !force) return batch
  stopDetails()
  const ctrl = new AbortController()
  detailController = ctrl
  detailFailed.value = false
  const pending = items.value.filter(row => force || !detailCache[row.id])
  let index = 0
  async function worker() {
    while (!ctrl.signal.aborted && index < pending.length) {
      const { id } = pending[index++]
      try {
        const result = await fetchChannelMonitorDetail(id, { signal: ctrl.signal })
        if (!ctrl.signal.aborted) detailCache[id] = result
      } catch {
        if (ctrl.signal.aborted) return
        delete detailCache[id]
        detailFailed.value = true
      }
    }
  }
  batch = Promise.all(Array.from({ length: Math.min(4, pending.length) }, worker))
    .then(() => {
      if (detailController === ctrl) {
        batch = undefined
        detailController = undefined
      }
    })
  return batch
}

// ── Handlers ──
function handleWindowChange(value: MonitorWindow) {
  currentWindow.value = value
  return ensureDetailsForWindow()
}

function openDetail(row: UserMonitorView) {
  detailTarget.value = row
  showDetail.value = true
}

function closeDetail() {
  showDetail.value = false
  detailTarget.value = null
}

watch(
  () => appStore.cachedPublicSettings?.channel_monitor_enabled,
  (enabled) => {
    if (enabled === false) autoRefresh.stop()
    else if (autoRefresh.enabled.value) autoRefresh.start()
  },
)

onMounted(() => {
  void reload(false)
  if (appStore.cachedPublicSettings?.channel_monitor_enabled !== false) {
    autoRefresh.setEnabled(autoRefresh.enabled.value)
  }
})

onBeforeUnmount(() => {
  stopDetails()
  if (abortController) abortController.abort()
})
</script>

<style scoped>
.channel-board { container:board / inline-size; font-variant-numeric:tabular-nums; color:var(--fg); --rule:#262d3b }
.channel-board :deep([data-state=healthy]) { --probe:#50cfa6 }
.channel-board :deep([data-state=warning]) { --probe:#efb964 }
.channel-board :deep([data-state=critical]) { --probe:#ff818b }
.channel-tools,.channel-tools a,.filter-controls,.channel-search,.window-picker,.range-tools,.monitor-help h3 { display:flex; align-items:center; gap:8px }
.channel-tools { justify-content:space-between; flex-wrap:wrap; margin:14px 0; font-size:12px }
.filter-controls { flex-wrap:wrap; flex:auto; min-width:0 }
.channel-search,.filter-controls select { height:32px; padding:0 10px; color:#bdc8dc; border-radius:6px; background:#131823; border:1px solid #2b3344 }
.channel-search { width:clamp(205px,22cqi,295px); max-width:100%; color:#92a1ba }
.channel-search input { width:100%; min-width:0; font-size:13px; color:var(--fg); border:none; padding:0; box-shadow:none; outline:none; background:none }
.channel-search input::placeholder { font-size:12px; color:#8391ab }
.filter-controls select { min-width:100px; max-width:min(165px,100%); cursor:pointer; text-overflow:ellipsis }
.channel-search:focus-within,.filter-controls select:focus { border-color:#7597d6 }
.channel-tools a,.reset { color:#a9c6ff; gap:4px }
.channel-tools a:hover,.reset:hover { text-decoration:underline }
.range-tools { gap:20px; margin-left:auto }
.window-picker { gap:1px; padding:2px; color:#a4b1c6; background:#121722; border:1px solid #2b3344; border-radius:7px }
.window-picker span { padding:0 7px }
.window-picker button { color:#a4b1c9; height:26px; padding:0 10px; border-radius:4px }
.window-picker button:hover { color:#e1ecff }
.window-picker [aria-pressed=true] { color:#e2edff; background:#2a364e }
.no-match { padding:48px 8px; text-align:center; font-size:13px; border:1px solid var(--rule); border-radius:9px; color:var(--soft) }
.no-match .reset { margin-left:6px }
.detail-warning { font-size:12px; color:#ebba75; margin-bottom:8px }
.monitor-help { margin-top:14px; font-size:12px; color:var(--soft) }
.monitor-help summary { width:fit-content; cursor:pointer }
.monitor-help div { display:inline-block; width:33.3%; padding:12px 22px 0 0; vertical-align:top }
.monitor-help h3 { font-weight:500; color:#cdd7e8; margin-bottom:5px }
.monitor-help p { line-height:1.7 }
@container board (max-width: 760px) {
  .filter-controls select { min-width:90px; padding-inline:6px }
  .range-tools { gap:9px }
  .window-picker button { padding:0 6px }
}
@container board (max-width: 700px) {
  .channel-tools { margin-block:10px }
  .filter-controls { width:100% }
  .filter-controls select { flex:1; min-width:0 }
  .channel-search { flex:auto }
  .range-tools { width:100%; justify-content:space-between; gap:4px }
  .window-picker button { padding:0 7px }
  .monitor-help div { width:100% }
}
@container board (max-width: 510px) {
  .channel-search { width:100% }
}
@container board (max-width: 320px) {
  .window-picker span { display:none }
}
</style>
