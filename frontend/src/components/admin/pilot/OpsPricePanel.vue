<template>
  <div class="op-stack">
    <OpsPriceReview v-if="manage" :kind="tab" :isolated="isolated" :probe-allowed="probeAllowed" @changed="reload" />
    <div v-if="!manage && costs?.settings" class="op-bar">
      <span>原同步周期 · {{ mins(costs.settings.interval_minutes) }}</span>
      <span class="op-meta">变动告警 · {{ costs.settings.alert_enabled ? num(costs.settings.alert_threshold_percent) + '%' : '已关闭' }}</span>
    </div>
    <div v-if="!manage && video?.settings" class="op-bar">
      <span>原监控任务 · {{ active(video.settings.enabled) }}</span>
      <span class="op-meta">检查间隔 · {{ mins(video.settings.interval_minutes) }}</span>
      <span class="op-meta">涨价告警 · {{ active(video.settings.alert_enabled) }}</span>
    </div>

    <section class="op-box">
      <div class="op-top">
        <h3>{{ tab === 'costs' ? '账号成本' : '上游视频报价' }}</h3>
        <span class="op-meta">{{ rows.length }} 条</span>
        <input v-model="search" type="search" class="op-push" placeholder="搜索账号、模型或分组" aria-label="搜索账号、模型或分组" />
        <select v-model="filter" aria-label="筛选状态">
          <option value="all">全部状态</option>
          <option value="risk">需关注</option>
          <option value="down">价格下降</option>
          <option value="ok">正常</option>
        </select>
      </div>

      <div v-if="rows.length" class="op-table">
        <table>
          <thead>
            <tr>
              <th>{{ costs ? '账号 / 上游' : '模型 / 账号' }}</th><th>状态</th>
              <th>{{ costs ? '分组' : '规格' }}</th><th>{{ costs ? '当前配置' : '原配置价' }}</th>
              <th>{{ costs ? '折算成本' : '上游价' }}</th><th>变动</th><th>最近检查</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(row, index) in rows" :key="index">
              <td><b>{{ row.name }}</b><small>{{ row.subtitle }}</small></td>
              <td><span class="op-dot" :class="row.tone">{{ row.label }}</span></td>
              <td>{{ row.spec }}<small v-if="row.rates">{{ row.rates }}</small></td>
              <td>{{ row.local }}</td>
              <td><b>{{ row.upstream }}</b></td>
              <td :class="row.tone">{{ row.change }}</td>
              <td>{{ when(row.updated) }}</td>
            </tr>
          </tbody>
        </table>
      </div>
      <p v-else class="op-state">{{ emptyText }}</p>
      <p class="op-notice">{{ costs ? '原调度成本按账号系数折算，仅供参考。实际采购规则、用户售价和分时倍率在价格中心管理。'
        : '展示上次检查结果。原配置价取自旧监控记录，请到视频定价核对当前售价。' }} 刷新仅读取记录，不会修改价格。</p>
    </section>

    <OpsCacheTrends v-if="costs" :groups="costs.cache_groups ?? []" />

    <section class="op-box">
      <div class="op-top">
        <h3>{{ tab === 'costs' ? '成本同步记录' : '视频变更记录' }}</h3>
        <span class="op-meta">{{ history.length }} 条</span>
        <span v-if="historyFailed" class="op-warn op-meta">完整记录读取失败，仅显示概览数据</span>
        <input v-model="historyQuery" type="search" class="op-push" aria-label="搜索变更记录" placeholder="搜索变更记录" />
      </div>
      <div v-if="history.length" class="op-table">
        <table>
          <thead><tr><th>变更对象</th><th>时间</th><th>检查结果</th><th>变更前</th><th>变更后</th><th>说明</th></tr></thead>
          <tbody>
            <tr v-for="(entry, index) in history" :key="index">
              <td><b>{{ entry.name }}</b><small>{{ entry.subtitle }}</small></td><td>{{ when(entry.at) }}</td>
              <td :class="entry.tone">{{ entry.label }}</td><td>{{ entry.before }}</td><td>{{ entry.after }}</td><td>{{ entry.note }}</td>
            </tr>
          </tbody>
        </table>
      </div>
      <p v-else class="op-state">{{ historyQuery ? '没有匹配的记录' : historyPending && tab === 'costs' ? '正在读取记录…' : '暂无变更记录' }}</p>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { active, matches, mins, num, useOpsQuery, when, type OpsChange, type OpsCosts, type OpsVideo } from './OpsData'
import OpsCacheTrends from './OpsCacheTrends.vue'
import OpsPriceReview from './OpsPriceReview.vue'

const props = defineProps<{ tab: string; manage?: boolean; probeAllowed?: boolean; isolated?: boolean }>()
const search = ref('')
const filter = ref('all')
const historyQuery = ref('')
const { data: costs, read: getCosts, failed: costFailed } = useOpsQuery<OpsCosts>('cost-management/overview')
const { data: changes, read: getHistory, failed: historyFailed, pending: historyPending } = useOpsQuery<OpsChange[]>('cost-management/history')
const { data: video, read: getVideo, failed: videoFailed } = useOpsQuery<OpsVideo>('video-price-monitor/overview')
function reload() {
  if (props.tab === 'costs') {
    void getCosts()
    void getHistory({ limit: 100 })
  } else {
    void getVideo()
  }
}
reload()

const labels: Record<string, string> = {
  ok: '正常', locked: '已锁定', failed: '检查失败', increased: '上游涨价', decreased: '上游降价', cost_increased: '成本上升',
  cost_decreased: '成本下降', above_config: '高于原配置价', upstream_error: '上游异常', upstream_model_removed: '模型下架',
  upstream_spec_removed: '规格下架', local_missing: '原配置缺失', model_removed: '移除模型', spec_removed: '移除规格', price_updated: '价格更新'
}
function state(status: string) {
  const down = status === 'cost_decreased' || status === 'decreased'
  const key = status === 'ok' ? 'ok' : down ? 'down' : status === 'locked' ? 'locked' : 'risk'
  return {
    key, label: labels[status] ?? '待核对',
    tone: key === 'ok' || down ? 'op-ok' : key === 'locked' ? 'op-meta' : status === 'failed' || status === 'above_config' ? 'op-bad' : 'op-warn'
  }
}
function price(n?: number, currency?: string) {
  if (n == null || !Number.isFinite(n)) return '—'
  return (currency ? currency + ' ' : '') + num(n, 8)
}
function change(n?: number) {
  return n == null ? '—' : (n > 0 ? '+' : '') + num(n, 2) + '%'
}
function spec(row: { resolution: string; billing_unit: string }) {
  const unit = row.billing_unit === 'per_second' ? '秒' : row.billing_unit === 'per_request' ? '次' : row.billing_unit
  return [row.resolution, unit].filter(Boolean).join(' / ') || '—'
}
const rows = computed(() => {
  const result = costs.value
    ? (costs.value.upstreams || []).flatMap(s => s.accounts || []).map(row => ({
        name: row.account_name || '#' + row.account_id, subtitle: row.balance_account_name, spec: row.group_name || '—',
        rates: '分组 ×' + num(row.effective_multiplier) + ' · 充值 ×' + num(row.recharge_multiplier),
        local: price(row.current_config_cost), upstream: row.status === 'failed' ? '—' : price(row.calculated_cost),
        change: row.status === 'failed' ? '—' : change(row.change_percent), updated: row.last_sync_time, ...state(row.locked ? 'locked' : row.status)
      }))
    : (video.value?.items || []).map(row => {
        const valid = !['failed','upstream_error','upstream_model_removed','upstream_spec_removed'].includes(row.status)
        return {
          name: row.model, subtitle: row.account_name, spec: spec(row), rates: '',
          local: row.status === 'local_missing' ? '—' : price(row.local_price, row.local_currency),
          upstream: valid ? price(row.upstream_price, row.currency) : '—',
          change: valid && row.currency && row.currency === row.local_currency ? change(row.change_percent) : '—',
          updated: row.last_checked_at, ...state(row.status)
        }
      })
  return result.filter(row => matches(search.value, row.name, row.subtitle, row.spec) && (filter.value === 'all' || filter.value === row.key))
})
const emptyText = computed(() => {
  if (costFailed.value || videoFailed.value) return '报价记录加载失败，请刷新后重试。'
  if (!costs.value && !video.value) return '正在读取报价记录…'
  if (search.value || filter.value !== 'all') return '没有符合筛选条件的记录'
  return props.tab === 'video' ? '当前没有视频报价监控记录' : '当前没有上游成本记录'
})
const history = computed(() => {
  const result = props.tab === 'costs'
    ? (changes.value ?? costs.value?.recent_changes ?? []).map(row => ({
        name: row.account_name || '#' + row.account_id, subtitle: row.balance_account_name, at: row.sync_time,
        before: price(row.previous_cost), after: row.success ? price(row.calculated_cost) : '—', note: row.notified ? '已通知' : '—',
        ...state(row.success ? row.status : 'failed')
      }))
    : (video.value?.history || []).map(row => ({
        name: row.model, subtitle: row.account_name, at: row.created_at,
        before: price(row.previous_upstream_price, row.currency), after: row.type.endsWith('_removed') ? '—' : price(row.current_upstream_price, row.currency),
        note: spec(row), ...state(row.type)
      }))
  return result.filter(row => matches(historyQuery.value, row.name, row.subtitle, row.note))
})
</script>
