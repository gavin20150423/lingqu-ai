<template>
  <UserWorkspaceLayout>
    <div class="subscription-usage-page w-full space-y-5">
      <header class="usage-heading">
        <h1>套餐用量</h1>
        <div class="usage-controls">
          <button type="button" class="btn btn-secondary" :disabled="loading" @click="loadAll">
            <Icon name="refresh" size="sm" :class="{ 'animate-spin': loading }" />刷新
          </button>
          <button v-if="canPurchase" type="button" class="btn btn-primary" @click="router.push('/subscription-plans')">
            <Icon name="badge" size="sm" />订阅套餐
          </button>
        </div>
      </header>
      <div v-if="loading && subscriptions.length === 0" class="flex justify-center py-16"><div class="h-8 w-8 animate-spin rounded-full border-4 border-primary-500 border-t-transparent"></div></div>
      <section v-else-if="loadError" class="text-center py-10" role="alert">订阅信息加载失败，请刷新重试。</section>
      <section v-else-if="!selectedSubscription" class="rounded-lg border border-gray-200 bg-white px-6 py-14 text-center"><Icon name="creditCard" size="xl" class="mx-auto text-gray-400" /><h2 class="mt-4 text-lg font-semibold text-gray-900">暂无可查看的订阅</h2><p class="mt-1 text-sm text-gray-500">购买套餐后，可在这里查看额度与详细用量。</p><button v-if="canPurchase" type="button" class="btn btn-primary mt-5" @click="router.push('/subscription-plans')">查看可用套餐</button></section>
      <template v-else>
        <section class="plan-rows" aria-label="各套餐用量">
          <SubscriptionUsageRow
            v-for="(item, index) in subscriptions" :key="item.id"
            :item="item" :index="index + 1" :name="planName(item)"
            :selected="selectedSubscriptionId === item.id" :progress="progress.get(item.id)"
            @select="selectedSubscriptionId = $event"
          />
        </section>
        <header class="detail-heading">
          <h2>{{ planName(selectedSubscription) }} <span>近 30 天</span></h2>
          <div class="usage-controls">
            <button v-if="selectedSubscription.status === 'active'" type="button" class="btn btn-secondary btn-sm"
              :disabled="usingResetCard || resetCards <= 0"
              :title="resetCards > 0 ? '清零今日与本周额度，本月额度不变' : '暂无重置卡'"
              @click="resetCardDialogOpen = true">重置卡 ×{{ resetCards }}</button>
            <button v-if="canPurchase" type="button" class="btn btn-secondary btn-sm"
              @click="router.push({ path: '/subscription-plans', query: { group: String(selectedSubscription.group_id) } })">续费套餐</button>
          </div>
        </header>
        <p v-if="usageLoading" role="status" class="usage-state">正在读取用量…</p>
        <p v-else-if="usageError" role="alert" class="usage-state">无法读取明细，请刷新重试。</p>
        <template v-else>
          <section class="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
            <article class="usage-stat-card">
              <span class="usage-stat-icon usage-stat-icon--green"><Icon name="chart" size="sm" /></span>
              <p>缓存命中率</p><strong>{{ cacheHitRate }}</strong><small>缓存读取占全部输入 Token</small>
            </article>
            <article class="usage-stat-card">
              <span class="usage-stat-icon"><Icon name="database" size="sm" /></span>
              <p>缓存读取</p><strong>{{ formatNumber(usageStats?.total_cache_read_tokens || 0) }}</strong><small>近 30 天命中 Token</small>
            </article>
            <article class="usage-stat-card">
              <span class="usage-stat-icon usage-stat-icon--amber"><Icon name="database" size="sm" /></span>
              <p>缓存创建</p><strong>{{ formatNumber(usageStats?.total_cache_creation_tokens || 0) }}</strong><small>近 30 天写入 Token</small>
            </article>
            <article class="usage-stat-card">
              <span class="usage-stat-icon usage-stat-icon--gray"><Icon name="clock" size="sm" /></span>
              <p>请求与实际费用</p><strong>{{ formatNumber(usageStats?.total_requests || 0) }}</strong><small>US$ {{ (usageStats?.total_actual_cost || 0).toFixed(2) }}</small>
            </article>
          </section>
        <section class="overflow-hidden rounded-lg border border-gray-200 bg-white shadow-sm"><div class="border-b border-gray-200 px-5 py-4"><h2 class="font-semibold text-gray-950">按模型统计</h2><p class="mt-1 text-xs text-gray-500">仅统计当前订阅分组产生的调用。</p></div><div class="overflow-x-auto"><table class="usage-table"><thead><tr><th>模型</th><th>服务商</th><th class="text-right">请求数</th><th class="text-right">输入 Token</th><th class="text-right">输出 Token</th><th class="text-right">缓存读取</th><th class="text-right">费用</th></tr></thead><tbody><tr v-for="row in modelRows" :key="row.model"><td class="font-medium text-gray-900">{{ row.model }}</td><td>{{ platformLabel(selectedSubscription.group?.platform || '') }}</td><td class="text-right tabular-nums">{{ formatNumber(row.requests) }}</td><td class="text-right tabular-nums">{{ formatNumber(row.input_tokens) }}</td><td class="text-right tabular-nums">{{ formatNumber(row.output_tokens) }}</td><td class="text-right tabular-nums">{{ formatNumber(row.cache_read_tokens) }}</td><td class="text-right tabular-nums">US$ {{ row.actual_cost.toFixed(4) }}</td></tr><tr v-if="modelRows.length === 0"><td colspan="7" class="py-10 text-center text-gray-400">近 30 天暂无模型用量</td></tr></tbody></table></div></section>
        <section class="overflow-hidden rounded-lg border border-gray-200 bg-white shadow-sm"><div class="border-b border-gray-200 px-5 py-4"><h2 class="font-semibold text-gray-950">每日统计</h2></div><div class="max-h-[420px] overflow-auto"><table class="usage-table"><thead class="sticky top-0"><tr><th>日期</th><th class="text-right">请求数</th><th class="text-right">输入 Token</th><th class="text-right">输出 Token</th><th class="text-right">总 Token</th><th class="text-right">费用</th></tr></thead><tbody><tr v-for="row in dailyRows" :key="row.date"><td class="font-medium text-gray-900">{{ formatUsageDate(row.date) }}</td><td class="text-right tabular-nums">{{ formatNumber(row.requests) }}</td><td class="text-right tabular-nums">{{ formatNumber(row.input_tokens) }}</td><td class="text-right tabular-nums">{{ formatNumber(row.output_tokens) }}</td><td class="text-right tabular-nums">{{ formatNumber(row.total_tokens) }}</td><td class="text-right tabular-nums">US$ {{ row.actual_cost.toFixed(4) }}</td></tr><tr v-if="dailyRows.length === 0"><td colspan="6" class="py-10 text-center text-gray-400">近 30 天暂无每日用量</td></tr></tbody></table></div></section>
        </template>
      </template>
      <ConfirmDialog
        :show="resetCardDialogOpen"
        title="使用订阅重置卡"
        :message="resetCardConfirmMessage"
        confirm-text="确认使用 1 张"
        danger
        @confirm="handleUseResetCard"
        @cancel="resetCardDialogOpen = false"
      />
    </div>
  </UserWorkspaceLayout>
</template>
<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import SubscriptionUsageRow from '@/components/studio/SubscriptionUsageRow.vue'
import { paymentAPI } from '@/api/payment'
import type { SubscriptionPlan } from '@/types/payment'
import subscriptionsAPI, { type SubscriptionProgressInfo } from '@/api/subscriptions'
import usageAPI from '@/api/usage'
import { useAppStore } from '@/stores/app'
import type { ModelStat, TrendDataPoint, UsageStatsResponse, UserSubscription } from '@/types'
import UserWorkspaceLayout from '@/components/layout/UserWorkspaceLayout.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import { platformLabel } from '@/utils/platformColors'

const router = useRouter()
const appStore = useAppStore()
const paymentEnabled = computed(() => appStore.cachedPublicSettings?.payment_enabled === true)
const canPurchase = computed(() => paymentEnabled.value &&
  appStore.cachedPublicSettings?.subscription_enabled !== false &&
  appStore.cachedPublicSettings?.user_menu_config?.visibility?.['subscription-plans'] !== false)
const subscriptions = ref<UserSubscription[]>([])
const selectedSubscriptionId = ref(0)
const selectedSubscription = computed(() => subscriptions.value.find(item => item.id === selectedSubscriptionId.value))
const progress = ref(new Map<number, SubscriptionProgressInfo['progress']>())
const plans = ref<SubscriptionPlan[]>([])
const usageStats = ref<UsageStatsResponse | null>(null)
const modelRows = ref<ModelStat[]>([])
const dailyRows = ref<TrendDataPoint[]>([])
const loading = ref(true)
const usageLoading = ref(false)
const usageError = ref(false)
const loadError = ref(false)
const resetCards = ref(0)
const resetCardDialogOpen = ref(false)
const usingResetCard = ref(false)

function planName(item: UserSubscription) {
  const group = item.group?.name || '订阅 #' + item.group_id
  const plan = plans.value.find(plan => plan.id === item.plan_id)
  return plan ? group.replace(/\s*订阅$/, '') + ' ' + plan.name : group
}

const cacheHitRate = computed(() => {
  const read = usageStats.value?.total_cache_read_tokens || 0
  const input = usageStats.value?.total_input_tokens || 0
  const create = usageStats.value?.total_cache_creation_tokens || 0
  const total = read + input + create
  return total > 0 ? (read / total * 100).toFixed(1) + '%' : '-'
})
function dateParam(date: Date): string { return date.getFullYear() + '-' + String(date.getMonth() + 1).padStart(2, '0') + '-' + String(date.getDate()).padStart(2, '0') }
function dateRange() { const end = new Date(); const start = new Date(); start.setDate(start.getDate() - 29); return { start: dateParam(start), end: dateParam(end) } }
let usageVersion = 0
async function loadUsage(item?: UserSubscription) {
  const version = ++usageVersion
  usageError.value = false
  usageLoading.value = !!item
  if (!item) return
  const range = dateRange()
  const params = { start_date: range.start, end_date: range.end, group_id: item.group_id }
  try {
    const [stats, snapshot] = await Promise.all([
      usageAPI.getStats(params),
      usageAPI.getDashboardSnapshotV2({ ...params, granularity: 'day', include_trend: true, include_model_stats: true })
    ])
    if (version !== usageVersion) return
    usageStats.value = stats
    modelRows.value = snapshot.models || []
    dailyRows.value = [...(snapshot.trend || [])].sort((a,b) => b.date.localeCompare(a.date))
  } catch {
    if (version === usageVersion) usageError.value = true
  } finally {
    if (version === usageVersion) usageLoading.value = false
  }
}

async function loadAll() {
  loading.value = true
  loadError.value = false
  try {
    const [items, details] = await Promise.all([
      subscriptionsAPI.getMySubscriptions(),
      subscriptionsAPI.getSubscriptionsProgress().catch(() => []),
      loadResetCards()
    ])
    progress.value = new Map(details.map(({ subscription, progress }) => [subscription.id, progress]))
    subscriptions.value = items
    if (!items.some(item => item.id === selectedSubscriptionId.value)) {
      selectedSubscriptionId.value = items.find(item => item.status === 'active')?.id || items[0]?.id || 0
    }
  } catch {
    loadError.value = true
  } finally {
    loading.value = false
  }
}

async function loadResetCards() { try { resetCards.value = await subscriptionsAPI.getResetCardBalance() } catch (error) { console.error('Failed to load reset cards:', error) } }
const resetCardConfirmMessage = computed(() => {
  const item = selectedSubscription.value
  if (!item) return ''
  const daily = Number(item.daily_usage_usd || 0).toFixed(2)
  const weekly = Number(item.weekly_usage_usd || 0).toFixed(2)
  const monthly = Number(item.monthly_usage_usd || 0).toFixed(2)
  return `将为 ${planName(item)} 消耗 1 张重置卡（剩余 ${resetCards.value} 张），清零今日 US$ ${daily} 和本周 US$ ${weekly} 的用量。本月 US$ ${monthly} 不受影响。此操作不可撤销。`
})
async function handleUseResetCard() {
  const item = selectedSubscription.value
  if (!item || usingResetCard.value) return
  resetCardDialogOpen.value = false
  usingResetCard.value = true
  try {
    const result = await subscriptionsAPI.useResetCard(item.id)
    resetCards.value = result.remaining_cards
    appStore.showSuccess('已使用 1 张重置卡，今日与本周额度已清零（本月额度不变）')
    await loadAll()
  } catch (error) {
    const err = error as { response?: { data?: { message?: string } }, message?: string }
    appStore.showError(err.response?.data?.message || err.message || '重置失败')
  } finally {
    usingResetCard.value = false
  }
}
function formatNumber(value: number): string { return new Intl.NumberFormat('zh-CN', { notation: value >= 1000000 ? 'compact' : 'standard', maximumFractionDigits: 1 }).format(value) }
function formatUsageDate(value: string): string { const date = new Date(value); return Number.isNaN(date.getTime()) ? value : date.toLocaleDateString('zh-CN') }
watch(selectedSubscription, loadUsage)
// Plan names still belong to the usage report when the catalog shortcut is hidden.
watch(paymentEnabled, enabled => {
  if (enabled) paymentAPI.getPlans().then(res => { plans.value = res.data }).catch(() => { plans.value = [] })
}, { immediate: true })
onMounted(loadAll)
</script>
<style scoped>
.usage-heading,.usage-controls,.detail-heading { display:flex; flex-wrap:wrap; align-items:center; justify-content:space-between; gap:10px }
.usage-heading h1 { font-weight:650; font-size:21px }
.usage-controls button { display:inline-flex; align-items:center; gap:6px; font-size:13px }
.plan-rows { container-type:inline-size; border:1px solid var(--edge); border-radius:15px; overflow:hidden }
.detail-heading { padding-top:10px }
.detail-heading h2 { font-weight:600; font-size:16px }
.detail-heading h2 span { margin-left:6px; font-size:12px; font-weight:400; color:var(--soft) }
.usage-state { padding:32px 0; text-align:center; color:var(--soft) }
@media(max-width:480px) {
  .usage-controls { gap:6px }
  .usage-heading h1 { font-size:17px }
  .usage-controls button { font-size:12px; padding:8px 10px }
}
.subscription-usage-page { color:var(--fg); font-variant-numeric:tabular-nums }
.subscription-usage-page .text-gray-400, .usage-stat-card :is(p,small) { color:var(--soft) }
.usage-stat-card { border:1px solid var(--edge); border-radius:14px; background:var(--panel); padding:18px; min-width:0; overflow-wrap:anywhere }
.usage-stat-card p { margin:12px 0 4px; font-size:13px }
.usage-stat-card strong { display:block; color:var(--fg); font-size:23px; font-weight:600 }
.usage-stat-card small { font-size:12px }
.usage-stat-icon { display:inline-grid; width:32px; height:32px; place-items:center; border-radius:10px; color:var(--accent); background:var(--ui-selection,#1c2940) }
.usage-stat-icon--green { background:var(--ui-good-tint,#14302b); color:var(--ui-good,#67e8bf) }
.usage-stat-icon--amber { background:var(--ui-violet-tint,#2c2346); color:var(--ui-violet,#c5abff) }
.usage-stat-icon--gray { background:var(--ui-warning-tint,#342820); color:var(--ui-warning,#ffc084) }
.usage-table { width:100%; min-width:760px; border-collapse:collapse; font-size:13px }
.usage-table :is(th,td) { text-align:left; padding:13px 20px; color:var(--fg); border-bottom:1px solid var(--edge) }
.usage-table th { font-size:12px; font-weight:500; color:var(--soft); background:var(--tile) }
.usage-table .text-right { text-align:right }
.usage-table tbody tr:hover { background:var(--tile) }
@media(max-width:639px) {
  .subscription-usage-page > section.grid { grid-template-columns:repeat(2,minmax(0,1fr)); gap:10px }
  .usage-stat-card { padding:13px }
  .usage-stat-card strong { font-size:19px }
}
</style>
