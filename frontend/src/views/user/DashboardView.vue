<template>
  <UserWorkspaceLayout>
    <StudioOverview
      :stats="stats" :trend="trend" :models="models" :recent="recentUsage"
      :status="serviceStatus.label" :health="serviceStatus.health" :base-url="baseUrl"
      :days="days" :loading="dashboardLoading" :failed="statsFailed"
      @reload="loadStats" />
  </UserWorkspaceLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import UserWorkspaceLayout from '@/components/layout/UserWorkspaceLayout.vue'
import StudioOverview from '@/components/studio/StudioOverview.vue'
import { useAuthStore } from '@/stores/auth'
import { useAppStore } from '@/stores/app'
import { usageAPI, type UserDashboardStats as UserStatsType } from '@/api/usage'
import { channelMonitorUserAPI } from '@/api/channelMonitor'
import { getSnapshot, type HealthState } from '@/api/channelMonitorV2'
import { probeState } from '@/components/user/monitor/probeStatus'
import { isChannelMonitorRouteEnabled, getChannelMonitorMode } from '@/utils/featureFlags'
import { extractApiErrorCode } from '@/utils/apiError'
import type { ModelStat, TrendDataPoint, UsageLog } from '@/types'
import { formatDateLocalInput } from '@/utils/format'

const authStore = useAuthStore()
const appStore = useAppStore()
const stats = ref<UserStatsType | null>(null)
const trend = ref<TrendDataPoint[]>([])
const models = ref<ModelStat[]>([])
const recentUsage = ref<UsageLog[]>([])
const dashboardLoading = ref(false)
const baseUrl = computed(() => {
  const configured = appStore.cachedPublicSettings?.api_base_url || appStore.apiBaseUrl
  return configured || `${window.location.origin}/v1`
})

const serviceStatus = ref<{ label: string; health: HealthState }>({ label: '', health: 'unknown' })
const monitorMode = computed(() => {
  if (!appStore.publicSettingsLoaded || !isChannelMonitorRouteEnabled() ||
      appStore.cachedPublicSettings?.user_menu_config?.visibility?.monitor === false) return null
  return getChannelMonitorMode()
})

// Keep the status badge independent of the dashboard's 7/30-day usage charts.
// The monitor link opens the same default, unfiltered 90-minute window.
watch([monitorMode, () => authStore.isAdmin], async ([mode, admin], _, onCleanup) => {
  if (!mode) {
    serviceStatus.value = { label: '', health: 'unknown' }
    return
  }
  const request = new AbortController()
  onCleanup(() => request.abort())
  const show = (label: string, health: HealthState = 'unknown') => {
    if (!request.signal.aborted) serviceStatus.value = { label, health }
  }
  show('正在获取服务状态')
  try {
    if (mode === 'v2') {
      const snapshot = await getSnapshot({ range: '90m', platforms: [], groupIds: [], models: [] }, admin, request.signal)
      // Public snapshots redact request counts, so trust the server's assessment.
      const state = snapshot.health.overall
      const labels = {
        healthy: '服务运行正常',
        warning: '服务出现波动',
        critical: '服务表现异常',
        unknown: snapshot.coverage.bootstrap?.active ? '正在汇总服务数据' : '调用样本不足'
      }
      show('近 90 分钟 · ' + labels[state], state)
      return
    }
    const { items } = await channelMonitorUserAPI.list({ signal: request.signal })
    const states = items.map(item => probeState(item.primary_status))
    if (states.includes('critical')) show('部分服务异常', 'critical')
    else if (states.includes('warning')) show('部分服务波动', 'warning')
    else if (!states.length || states.includes('unknown')) show('等待服务检测')
    else show('服务运行正常', 'healthy')
  } catch (error) {
    show(extractApiErrorCode(error) === 'CHANNEL_MONITOR_DISABLED' ? '服务监控暂未开放' : '暂时无法更新服务状态')
  }
}, { immediate: true })
const days = ref(7)
const statsFailed = ref(false)
async function loadStats(period = 7) {
  if (dashboardLoading.value) return
  days.value = period
  statsFailed.value = false
  dashboardLoading.value = true
  try {
    await authStore.refreshUser()
    const endDate = new Date()
    const startDate = new Date()
    startDate.setDate(endDate.getDate() - period + 1)
    const dateParams = {
      start_date: formatDateLocalInput(startDate),
      end_date: formatDateLocalInput(endDate),
      timezone: Intl.DateTimeFormat().resolvedOptions().timeZone
    }
    const [dashboardResult, snapshotResult, usageResult] = await Promise.allSettled([
      usageAPI.getDashboardStats(),
      usageAPI.getDashboardSnapshotV2({
        ...dateParams,
        granularity: 'day',
        include_trend: true,
        include_model_stats: true
      }),
      usageAPI.query({ page: 1, page_size: 8, sort_by: 'created_at', sort_order: 'desc' })
    ])
    statsFailed.value = [dashboardResult, snapshotResult, usageResult].some(r => r.status === 'rejected')
    if (dashboardResult.status === 'fulfilled') {
      stats.value = dashboardResult.value
    }
    if (snapshotResult.status === 'fulfilled') {
      trend.value = snapshotResult.value.trend || []
      models.value = snapshotResult.value.models || []
    } else {
      trend.value = []
      models.value = []
    }
    if (usageResult.status === 'fulfilled') {
      recentUsage.value = usageResult.value.items || []
    }
  } catch (error) {
    statsFailed.value = true
    console.warn('Failed to load user dashboard data:', error)
  } finally {
    dashboardLoading.value = false
  }
}

onMounted(() => {
  if (!appStore.publicSettingsLoaded) {
    appStore.fetchPublicSettings()
  }
  loadStats()
})
</script>
