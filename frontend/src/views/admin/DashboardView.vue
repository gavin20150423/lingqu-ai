<template>
  <AppLayout>
    <div class="admin-dashboard">
      <div v-if="loading" class="dashboard-message" role="status">
        <LoadingSpinner />
      </div>
      <div v-else-if="!stats" class="dashboard-message panel" role="alert">
        {{ t('admin.dashboard.failedToLoad') }}
        <button class="refresh-button" type="button" @click="loadDashboardStats">
          <Icon name="refresh" size="sm" />{{ t('common.refresh') }}
        </button>
      </div>

      <template v-else>
        <header class="section-bar">
          <h2>{{ english ? 'Overview' : '运行概况' }}</h2>
          <span v-if="stats.stats_stale" class="freshness warning" role="status">{{ english ? 'Data may be delayed' : '统计可能有延迟' }}</span>
          <span v-if="updatedAt" class="freshness">{{ english ? 'Updated' : '更新于' }} {{ updatedAt }}</span>
          <button class="refresh-button" type="button" :disabled="chartsLoading" @click="loadDashboardStats">
            <Icon name="refresh" size="sm" :class="{ 'motion-safe:animate-spin': chartsLoading }" />
            {{ t('common.refresh') }}
          </button>
        </header>

        <section class="panel summary">
          <dl class="figures">
            <div v-for="item in figures" :key="item.label">
              <dt>{{ item.label }}</dt>
              <dd :title="item.exact">{{ item.value }}</dd>
              <dd class="secondary">{{ item.hint }}</dd>
            </div>
          </dl>
          <div class="resource-row">
            <button class="account-link" type="button" @click="router.push('/admin/accounts')">
              <Icon name="server" size="sm" />
              {{ english ? 'Normal accounts' : '正常账号' }}
              <b>{{ formatNumber(stats.normal_accounts) }} / {{ formatNumber(stats.total_accounts) }}</b>
              <Icon name="chevronRight" size="xs" />
            </button>
            <span v-for="status in accountStates" :key="status.label" :class="status.value > 0 && status.tone">
              <i />{{ status.label }} <b>{{ formatNumber(status.value) }}</b>
            </span>
            <span class="keys">
              <Icon name="key" size="sm" />{{ english ? 'Active API keys' : '启用密钥' }}
              <b>{{ formatNumber(stats.active_api_keys) }} / {{ formatNumber(stats.total_api_keys) }}</b>
            </span>
            <span>{{ t('admin.dashboard.avgResponse') }} <b>{{ stats.total_requests ? formatDuration(stats.average_duration_ms) : '—' }}</b></span>
          </div>
        </section>

        <header class="section-bar range-bar">
          <h2>{{ english ? 'Usage analysis' : '用量分析' }}</h2>
          <button class="usage-link" type="button" @click="goToUserUsage()">
            {{ t('nav.usage') }} <Icon name="arrowRight" size="xs" />
          </button>
          <div class="range-controls">
            <DateRangePicker
              v-model:start-date="startDate"
              v-model:end-date="endDate"
              @change="onDateRangeChange"
            />
            <div class="segmented" role="group" :aria-label="t('admin.dashboard.granularity')">
              <button v-for="interval in (['hour', 'day'] as const)" :key="interval" type="button"
                :aria-pressed="granularity === interval" @click="setGranularity(interval)">
                {{ t('admin.dashboard.' + interval) }}
              </button>
            </div>
          </div>
        </header>

        <div v-if="snapshotFailed" class="dashboard-message panel" role="alert">
          {{ t('admin.dashboard.failedToLoad') }}
          <button class="refresh-button" type="button" @click="loadDashboardStats">{{ t('common.refresh') }}</button>
        </div>
        <section v-else class="charts" :aria-busy="chartsLoading">
          <TokenUsageTrend :key="String(isDarkMode)" compact :trend-data="trendData" :loading="chartsLoading" />
          <ModelDistributionChart
            class="model-panel"
            :model-stats="modelStats"
            :enable-ranking-view="true"
            :ranking-items="rankingItems"
            :ranking-total-actual-cost="rankingTotalActualCost"
            :ranking-total-requests="rankingTotalRequests"
            :ranking-total-tokens="rankingTotalTokens"
            :loading="chartsLoading"
            :ranking-loading="rankingLoading"
            :ranking-error="rankingError"
            :start-date="startDate"
            :end-date="endDate"
            @ranking-click="goToUserUsage"
          />
        </section>

        <section class="panel user-trend" :aria-busy="userTrendLoading">
          <header class="section-bar">
            <h3>{{ t('admin.dashboard.userUsageTrend') }}</h3>
            <div class="segmented" role="group" :aria-label="t('admin.dashboard.recentUsage')">
              <button v-for="metric in (['tokens', 'actual_cost'] as const)" :key="metric" type="button"
                :aria-pressed="userTrendMetric === metric" @click="setUserTrendMetric(metric)">
                {{ t(metric === 'tokens' ? 'admin.dashboard.tokens' : 'admin.dashboard.actualSpending') }}
              </button>
            </div>
          </header>
          <div class="trend-plot">
            <div v-if="userTrendLoading" class="dashboard-message"><LoadingSpinner size="md" /></div>
            <div v-else-if="userTrendFailed" class="dashboard-message" role="alert">
              {{ t('admin.dashboard.failedToLoad') }}
              <button class="refresh-button" type="button" @click="loadUsersTrend">{{ t('common.refresh') }}</button>
            </div>
            <Line v-else-if="userTrendChartData" :data="userTrendChartData" :options="lineOptions" />
            <div v-else class="dashboard-message">
              {{ t('admin.dashboard.noDataAvailable') }}
            </div>
          </div>
        </section>
      </template>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { ref, computed, onMounted } from 'vue'
import { useMutationObserver } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { useAppStore } from '@/stores/app'
import { adminAPI } from '@/api/admin'
import type {
  DashboardStats,
  TrendDataPoint,
  ModelStat,
  UserUsageTrendPoint,
  UserSpendingRankingItem
} from '@/types'
import AppLayout from '@/components/layout/AppLayout.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Icon from '@/components/icons/Icon.vue'
import DateRangePicker from '@/components/common/DateRangePicker.vue'
import ModelDistributionChart from '@/components/charts/ModelDistributionChart.vue'
import TokenUsageTrend from '@/components/charts/TokenUsageTrend.vue'
import { compactTimeTicks } from '@/components/charts/compactTimeTicks'

import {
  Chart as ChartJS,
  CategoryScale,
  LinearScale,
  PointElement,
  LineElement,
  Tooltip,
  Legend,
  Filler
} from 'chart.js'
import { Line } from 'vue-chartjs'

ChartJS.register(
  CategoryScale,
  LinearScale,
  PointElement,
  LineElement,
  Tooltip,
  Legend,
  Filler
)

const { t, locale } = useI18n()
const english = computed(() => locale?.value?.startsWith('en'))
const appStore = useAppStore()
const router = useRouter()
const stats = ref<DashboardStats | null>(null)
const loading = ref(true)
const snapshotFailed = ref(false)
const userTrendFailed = ref(false)
const chartsLoading = ref(false)
const userTrendLoading = ref(false)
const rankingLoading = ref(false)
const rankingError = ref(false)

const trendData = ref<TrendDataPoint[]>([])
const modelStats = ref<ModelStat[]>([])
const userTrend = ref<UserUsageTrendPoint[]>([])
const userTrendMetric = ref<'tokens' | 'actual_cost'>('tokens')
const rankingItems = ref<UserSpendingRankingItem[]>([])
const rankingTotalActualCost = ref(0)
const rankingTotalRequests = ref(0)
const rankingTotalTokens = ref(0)
let chartLoadSeq = 0
let usersTrendLoadSeq = 0
let rankingLoadSeq = 0
const rankingLimit = 12

const formatLocalDate = (date: Date): string => {
  return `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, '0')}-${String(date.getDate()).padStart(2, '0')}`
}

const getLast24HoursRangeDates = (): { start: string; end: string } => {
  const end = new Date()
  const start = new Date(end.getTime() - 24 * 60 * 60 * 1000)
  return {
    start: formatLocalDate(start),
    end: formatLocalDate(end)
  }
}

const granularity = ref<'day' | 'hour'>('hour')
const defaultRange = getLast24HoursRangeDates()
const startDate = ref(defaultRange.start)
const endDate = ref(defaultRange.end)

const isDarkMode = ref(document.documentElement.classList.contains('dark'))
useMutationObserver(document.documentElement, () => {
  isDarkMode.value = document.documentElement.classList.contains('dark')
}, { attributes: true, attributeFilter: ['class'] })

const chartColors = computed(() => ({
  text: isDarkMode.value ? '#a5b5cc' : '#475569',
  grid: isDarkMode.value ? '#293449' : '#e2e8f0'
}))

const updatedAt = computed(() => {
  const timestamp = stats.value?.stats_updated_at
  if (!timestamp) return ''
  const date = new Date(timestamp)
  // The server sends the Unix epoch when the aggregation watermark is missing.
  if (!(date.getTime() > 0)) return ''
  const today = date.toDateString() === new Date().toDateString()
  return date.toLocaleString(locale?.value || 'zh-CN', {
    month: today ? undefined : '2-digit', day: today ? undefined : '2-digit',
    hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false
  })
})

const figures = computed(() => {
  const data = stats.value
  if (!data) return []
  const cumulative = english.value ? 'Total' : '累计'
  return [
    {
      label: t('admin.dashboard.todayRequests'),
      value: formatNumber(data.today_requests),
      hint: `${cumulative} ${formatNumber(data.total_requests)}`
    },
    {
      label: t('admin.dashboard.todayTokens'),
      value: formatTokens(data.today_tokens),
      exact: formatNumber(data.today_tokens),
      hint: `${cumulative} ${formatTokens(data.total_tokens)}`
    },
    {
      label: english.value ? 'Charged today' : '今日实际扣费',
      value: money(data.today_actual_cost),
      exact: Number.isFinite(data.today_actual_cost) ? '$' + data.today_actual_cost : undefined,
      hint: `${cumulative} ${money(data.total_actual_cost)}`
    },
    {
      label: english.value ? 'Account cost today' : '今日账号成本',
      value: money(data.today_account_cost),
      exact: Number.isFinite(data.today_account_cost) ? '$' + data.today_account_cost : undefined,
      hint: `${cumulative} ${money(data.total_account_cost)}`
    },
    {
      label: english.value ? 'Active users today' : '今日活跃用户',
      value: formatNumber(data.active_users),
      hint: english.value
        ? `New ${formatNumber(data.today_new_users)} · Total ${formatNumber(data.total_users)}`
        : `新增 ${formatNumber(data.today_new_users)} · 共 ${formatNumber(data.total_users)} 人`
    },
    {
      label: english.value ? 'RPM · Last 5 min' : '每分钟请求 · 近 5 分钟',
      value: formatNumber(data.rpm),
      hint: `${formatTokens(data.tpm)} TPM`
    }
  ]
})

// Rate-limit and overload windows can overlap with the account's status.
const accountStates = computed(() => {
  const data = stats.value
  if (!data) return []
  return [
    { label: english.value ? 'Errors' : '异常', value: data.error_accounts, tone: 'danger' },
    { label: english.value ? 'Rate limited' : '限流', value: data.ratelimit_accounts, tone: 'warning' },
    { label: english.value ? 'Overloaded' : '过载', value: data.overload_accounts, tone: 'warning' }
  ]
})

const lineOptions = computed(() => ({
  responsive: true,
  maintainAspectRatio: false,
  interaction: {
    intersect: false,
    mode: 'index' as const
  },
  plugins: {
    legend: {
      position: 'top' as const,
      labels: {
        color: chartColors.value.text,
        usePointStyle: true,
        pointStyle: 'circle',
        boxHeight: 7,
        pointStyleWidth: 8,
        padding: 12,
        font: {
          size: 11
        }
      }
    },
    tooltip: {
      itemSort: (a: any, b: any) => {
        const aValue = typeof a?.raw === 'number' ? a.raw : Number(a?.parsed?.y ?? 0)
        const bValue = typeof b?.raw === 'number' ? b.raw : Number(b?.parsed?.y ?? 0)
        return bValue - aValue
      },
      callbacks: {
        label: (context: any) => {
          return `${context.dataset.label}: ${formatUserTrendValue(Number(context.raw))}`
        }
      }
    }
  },
  scales: {
    x: {
      grid: {
        display: false
      },
      ticks: {
        ...compactTimeTicks,
        color: chartColors.value.text,
        font: {
          size: 10
        }
      }
    },
    y: {
      grid: {
        color: chartColors.value.grid
      },
      ticks: {
        color: chartColors.value.text,
        font: {
          size: 10
        },
        callback: (value: string | number) => formatUserTrendValue(Number(value))
      }
    }
  }
}))

const userTrendChartData = computed(() => {
  if (!userTrend.value?.length) return null

  const getDisplayName = (point: UserUsageTrendPoint): string => {
    const username = point.username?.trim()
    if (username) {
      return username
    }

    const email = point.email?.trim()
    if (email) {
      return email
    }

    return t('admin.redeem.userPrefix', { id: point.user_id })
  }

  const userGroups = new Map<number, { name: string; data: Map<string, number> }>()
  const allDates = new Set<string>()

  userTrend.value.forEach((point) => {
    allDates.add(point.date)
    const key = point.user_id
    if (!userGroups.has(key)) {
      userGroups.set(key, { name: getDisplayName(point), data: new Map() })
    }
    userGroups.get(key)!.data.set(point.date, userTrendMetric.value === 'tokens' ? point.tokens : point.actual_cost)
  })

  const sortedDates = Array.from(allDates).sort()
  const colors = [
    '#6595f5',
    '#23b493',
    '#a484f1',
    '#e5a54e',
    '#ea6e84',
    '#14b8a6',
    '#f97316',
    '#6366f1',
    '#84cc16',
    '#06b6d4',
    '#ec4899',
    '#64748b'
  ]

  const datasets = Array.from(userGroups.values()).map((group, idx) => ({
    label: group.name,
    data: sortedDates.map((date) => group.data.get(date) || 0),
    borderColor: colors[idx % colors.length],
    backgroundColor: `${colors[idx % colors.length]}18`,
    fill: false,
    borderWidth: 2,
    pointRadius: sortedDates.length < 2 ? 3 : 0,
    pointHoverRadius: 4,
    tension: 0.2
  }))

  return {
    labels: sortedDates,
    datasets
  }
})

// Format helpers
const formatUserTrendValue = (value: number): string =>
  userTrendMetric.value === 'tokens' ? formatTokens(value) : `$${formatCost(value)}`

const formatTokens = (value: number | undefined): string => {
  if (value === undefined || value === null) return '0'
  if (value >= 1_000_000_000) {
    return `${(value / 1_000_000_000).toFixed(2)}B`
  } else if (value >= 1_000_000) {
    return `${(value / 1_000_000).toFixed(2)}M`
  } else if (value >= 1_000) {
    return `${(value / 1_000).toFixed(2)}K`
  }
  return value.toLocaleString()
}

const toFiniteNumber = (value: unknown): number => {
  const numberValue = Number(value)
  return Number.isFinite(numberValue) ? numberValue : 0
}

const formatNumber = (value: number | null | undefined): string => {
  return toFiniteNumber(value).toLocaleString()
}

const formatCost = (value: number | null | undefined): string => {
  const safeValue = toFiniteNumber(value)
  if (safeValue >= 1000) {
    return (safeValue / 1000).toFixed(2) + 'K'
  } else if (safeValue >= 1) {
    return safeValue.toFixed(2)
  } else if (safeValue >= 0.01) {
    return safeValue.toFixed(3)
  }
  return safeValue.toFixed(4)
}

const money = (amount: number) =>
  Number.isFinite(amount) ? '$' + (amount === 0 ? '0.00' : formatCost(amount)) : '—'

const formatDuration = (ms: number): string => {
  if (ms >= 1000) {
    return `${(ms / 1000).toFixed(2)}s`
  }
  return `${Math.round(ms)}ms`
}

const goToUserUsage = (item?: UserSpendingRankingItem) => {
  void router.push({
    path: '/admin/usage',
    query: {
      user_id: item ? String(item.user_id) : undefined,
      start_date: startDate.value,
      end_date: endDate.value
    }
  })
}

const setGranularity = (interval: 'day' | 'hour') => {
  if (granularity.value === interval) return
  granularity.value = interval
  loadChartData()
}

const onDateRangeChange = (range: {
  startDate: string
  endDate: string
  preset: string | null
}) => {
  const start = new Date(range.startDate)
  const end = new Date(range.endDate)
  const daysDiff = Math.ceil((end.getTime() - start.getTime()) / (1000 * 60 * 60 * 24))

  if (daysDiff <= 1) {
    granularity.value = 'hour'
  } else {
    granularity.value = 'day'
  }

  loadChartData()
}

const loadDashboardSnapshot = async (includeStats: boolean) => {
  const currentSeq = ++chartLoadSeq
  if (includeStats && !stats.value) {
    loading.value = true
  }
  snapshotFailed.value = false
  chartsLoading.value = true
  try {
    const response = await adminAPI.dashboard.getSnapshotV2({
      start_date: startDate.value,
      end_date: endDate.value,
      granularity: granularity.value,
      include_stats: includeStats,
      include_trend: true,
      include_model_stats: true,
      include_group_stats: false,
      include_users_trend: false
    })
    if (currentSeq !== chartLoadSeq) return
    if (includeStats) {
      if (!response.stats) throw new Error('Missing dashboard stats')
      stats.value = response.stats
    }
    trendData.value = response.trend || []
    modelStats.value = response.models || []
  } catch (error) {
    if (currentSeq !== chartLoadSeq) return
    snapshotFailed.value = true
    appStore.showError(t('admin.dashboard.failedToLoad'))
    console.error('Error loading dashboard snapshot:', error)
  } finally {
    if (currentSeq === chartLoadSeq) {
      loading.value = false
      chartsLoading.value = false
    }
  }
}

const setUserTrendMetric = (metric: 'tokens' | 'actual_cost') => {
  if (userTrendMetric.value === metric) return
  userTrendMetric.value = metric
  userTrend.value = []
  loadUsersTrend()
}

const loadUsersTrend = async () => {
  const currentSeq = ++usersTrendLoadSeq
  userTrendLoading.value = true
  userTrendFailed.value = false
  try {
    const response = await adminAPI.dashboard.getUserUsageTrend({
      start_date: startDate.value,
      end_date: endDate.value,
      granularity: granularity.value,
      limit: 12,
      metric: userTrendMetric.value
    })
    if (currentSeq !== usersTrendLoadSeq) return
    userTrend.value = response.trend || []
  } catch (error) {
    if (currentSeq !== usersTrendLoadSeq) return
    userTrendFailed.value = true
    console.error('Error loading users trend:', error)
    userTrend.value = []
  } finally {
    if (currentSeq === usersTrendLoadSeq) {
      userTrendLoading.value = false
    }
  }
}

const loadUserSpendingRanking = async () => {
  const currentSeq = ++rankingLoadSeq
  rankingLoading.value = true
  rankingError.value = false
  try {
    const response = await adminAPI.dashboard.getUserSpendingRanking({
      start_date: startDate.value,
      end_date: endDate.value,
      limit: rankingLimit
    })
    if (currentSeq !== rankingLoadSeq) return
    rankingItems.value = response.ranking || []
    rankingTotalActualCost.value = response.total_actual_cost || 0
    rankingTotalRequests.value = response.total_requests || 0
    rankingTotalTokens.value = response.total_tokens || 0
  } catch (error) {
    if (currentSeq !== rankingLoadSeq) return
    console.error('Error loading user spending ranking:', error)
    rankingItems.value = []
    rankingTotalActualCost.value = 0
    rankingTotalRequests.value = 0
    rankingTotalTokens.value = 0
    rankingError.value = true
  } finally {
    if (currentSeq === rankingLoadSeq) {
      rankingLoading.value = false
    }
  }
}

const loadDashboardStats = async () => {
  await Promise.all([
    loadDashboardSnapshot(true),
    loadUsersTrend(),
    loadUserSpendingRanking()
  ])
}

const loadChartData = async () => {
  await Promise.all([
    loadDashboardSnapshot(false),
    loadUsersTrend(),
    loadUserSpendingRanking()
  ])
}

onMounted(() => {
  loadDashboardStats()
})
</script>

<style scoped>
.admin-dashboard {
  container: dashboard / inline-size;
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 12px;
  color: var(--adm-text);
  font-size: 13px;
  font-variant-numeric: tabular-nums;
}
.panel, .charts :deep(.card) {
  min-width: 0;
  background: var(--adm-surface);
  border: 1px solid var(--adm-line);
  border-radius: 9px;
  box-shadow: none;
}
.section-bar, .range-controls, .dashboard-message,
.refresh-button, .usage-link, .segmented, .resource-row, .resource-row > * {
  display: flex;
  align-items: center;
}
.dashboard-message {
  justify-content: center;
  gap: 10px;
  flex-wrap: wrap;
  color: var(--adm-muted);
  min-height: 140px;
  height: 100%;
}
.section-bar { gap: 10px; flex-wrap: wrap }
.section-bar h2, .section-bar h3, .charts :deep(h3) {
  color: var(--adm-text);
  font-size: 14px;
  font-weight: 600;
  line-height: 20px;
}
.section-bar:first-child h2, .user-trend h3 { margin-right: auto }
.freshness { color: var(--adm-muted); font-size: 12px }
.refresh-button, .usage-link, .resource-row button { font-size: 12px; gap: 6px }
.usage-link, .resource-row button:hover { color: var(--adm-accent) }
.usage-link:hover { text-decoration: underline }
.refresh-button, .segmented, .range-controls :deep(.date-picker-trigger) {
  min-height: 32px;
  background: var(--adm-surface);
  border: 1px solid var(--adm-line);
  color: var(--adm-text);
  border-radius: 6px;
  font-size: 12px;
}
.refresh-button, .range-controls :deep(.date-picker-trigger) { padding: 4px 10px }
.refresh-button:enabled:hover, .range-controls :deep(.date-picker-trigger:hover) { border-color: var(--adm-accent) }
.refresh-button:disabled { opacity: .65; cursor: wait }
.segmented { padding: 2px; gap: 2px; background: var(--adm-bg) }
.segmented button { padding: 0 10px; line-height: 26px; border-radius: 4px; white-space: nowrap; color: var(--adm-muted) }
.segmented button:hover { color: var(--adm-text) }
.segmented button[aria-pressed=true] { color: var(--adm-accent); background: var(--adm-raised); font-weight: 550 }
.figures {
  display: grid;
  grid-template-columns: repeat(6, minmax(0, 1fr));
  gap: 1px;
  border-radius: 8px 8px 0 0;
  overflow: hidden;
  background: var(--adm-line);
}
.figures > div { padding: 14px clamp(12px, 1.4cqi, 22px); background: var(--adm-surface); overflow-wrap: anywhere }
.figures dt, .figures .secondary, .resource-row { font-size: 12px; line-height: 18px; color: var(--adm-muted) }
.figures dd:not(.secondary) { font-size: clamp(19px, 1.8cqi, 22px); font-weight: 600; margin-block: 5px 3px; line-height: 1.25; letter-spacing: -.02em }
.resource-row { border-top: 1px solid var(--adm-line); padding: 10px clamp(12px, 1.4cqi, 22px); flex-wrap: wrap; gap: 8px 20px }
.resource-row > * { gap: 6px }
.resource-row .keys { margin-left: auto }
.resource-row b { color: var(--adm-text); font-weight: 550 }
.resource-row i { width: 6px; height: 6px; border-radius: 50%; background: currentColor; opacity: .45 }
.resource-row .danger, .resource-row .warning, .resource-row .danger b, .resource-row .warning b, .freshness.warning {
  color: var(--status-color);
}
.danger { --status-color: #c13347 }
.warning { --status-color: #975902 }
:global(.dark .admin-dashboard .danger) { --status-color: #ff818b }
:global(.dark .admin-dashboard .warning) { --status-color: #efb964 }
.resource-row :is(.danger, .warning) i { opacity: 1 }
.range-bar { margin-top: 5px }
.range-controls { gap: 8px; margin-left: auto; flex-wrap: wrap }
.charts { display: grid; gap: 12px; grid-template-columns: minmax(0, .95fr) minmax(0, 1.15fr) }
.charts :deep(.card), .user-trend { padding: 14px 16px }
.charts :deep(.card > .mb-4) { min-height: 32px; margin-bottom: 10px; display: flex; align-items: center; flex-wrap: wrap; gap: 6px }
.charts :deep(.model-panel) { container: distribution / inline-size }
.charts :deep(.model-panel h3) { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%) }
.charts :deep(.model-panel .mb-4 .inline-flex) { background: var(--adm-bg); border: 1px solid var(--adm-line); padding: 2px; gap: 2px; border-radius: 6px }
.charts :deep(.model-panel .inline-flex button) { height: 26px; border-radius: 4px; color: var(--adm-muted) }
.charts :deep(.model-panel .inline-flex button.shadow-sm) { background: var(--adm-raised); color: var(--adm-accent); box-shadow: none }
.charts :deep(.model-panel > .flex-col) { gap: 14px; min-height: 192px }
.charts :deep(.model-panel .w-48) { width: clamp(112px, 24cqi, 172px); height: clamp(112px, 24cqi, 172px) }
.charts :deep(.model-panel table) { white-space: nowrap }
.charts :deep(.model-panel th), .charts :deep(.model-panel td) { padding-inline: 5px }
.charts :deep(.model-panel td.truncate > span) { max-width: 100%; display: block; overflow: hidden; text-overflow: ellipsis }
.charts :deep(.model-panel td svg) { display: inline-block; margin-right: 3px }
.user-trend .section-bar { margin-bottom: 10px }
.trend-plot { height: 198px }
@container distribution (max-width: 480px) {
  .charts :deep(.model-panel > .flex-col) { flex-direction: column }
  .charts :deep(.model-panel .max-h-48) { flex: auto }
}
@container dashboard (max-width: 970px) {
  .figures { grid-template-columns: repeat(3, minmax(0, 1fr)) }
  .figures > div { padding-block: 10px }
  .charts { grid-template-columns: minmax(0, 1fr) }
}
@container dashboard (max-width: 730px) {
  .resource-row .keys { margin-left: 0 }
  .resource-row { gap: 8px 14px }
  .charts :deep(.card), .user-trend { padding: 12px }
  .range-controls { width: 100%; justify-content: space-between }
  .usage-link { margin-left: auto }
}
@container dashboard (max-width: 490px) {
  .figures { grid-template-columns: repeat(2, minmax(0, 1fr)) }
  .section-bar, .range-controls { gap: 6px }
  .account-link { width: 100% }
  .figures dd:not(.secondary) { font-size: 18px }
  .freshness.warning { order: 1; width: 100% }
  .range-controls :deep(.date-picker-trigger) { padding-inline: 7px; gap: 5px }
  .segmented button { padding-inline: 7px }
  .trend-plot { height: 230px }
}
</style>
