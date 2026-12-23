<template>
  <div class="op-stack">
    <p v-if="statementFailed" class="op-state op-bad" role="alert">平台用量读取失败，请刷新后重试。</p>
    <p v-else-if="!statement" class="op-state" role="status">正在汇总平台用量…</p>
    <template v-else>
      <div v-if="!statement.requests" class="op-bar">
        <span class="op-meta">所选日期没有平台调用记录。</span>
        <button v-if="statement.latestDate && statement.latestDate !== date" type="button"
          class="op-action" @click="emit('date', statement.latestDate)">查看最近有记录的一天 · {{ statement.latestDate }} →</button>
      </div>
      <div class="op-metrics" aria-label="平台用量统计">
        <div><span>当日计费用量</span><strong>{{ usd(statement.usage) }}</strong><small>{{ num(statement.requests) }} 次调用</small></div>
        <div><span>其中订阅消耗</span><strong>{{ usd(statement.subscriptionUsage) }}</strong><small>{{ num(statement.subscriptionRequests) }} 次调用</small></div>
        <div><span>有记录的成本</span><strong>{{ statement.knownRequests ? usd(statement.knownCost) : '—' }}</strong><small>{{ num(statement.knownRequests) }} 笔有成本记录</small></div>
        <div><span>成本覆盖率</span><strong>{{ statement.requests ? num(fraction(statement.knownRequests, statement.requests), 1) + '%' : '—' }}</strong>
          <small :class="{ 'op-warn': statement.requests > statement.knownRequests }">{{ num(statement.requests - statement.knownRequests) }} 笔成本未知</small></div>
      </div>
    </template>

    <section class="op-box">
      <div class="op-top">
        <h3>近 7 天用量趋势</h3>
        <button v-if="reportsAllowed" type="button" class="op-action" @click="toggleReport">{{ upstream ? '返回站内账本' : '核对调度报表' }}</button>
        <span v-if="trend?.stale" class="op-warn op-meta">{{ trendFailed ? '缓存数据 · 刷新失败' : '缓存数据 · 更新中' }}</span>
        <span class="op-push op-meta op-dot sale">{{ upstream ? '调度报表用量' : '站内计费用量' }}</span>
        <span class="op-meta op-dot cost">{{ upstream ? '上游折算成本' : '已记录成本' }}</span>
      </div>
      <div v-if="trend?.points?.length" class="trend">
        <button v-for="point in trend.points" :key="point.date" type="button"
          :aria-label="point.date + '，用量 ' + usd(point.income) + '，成本 ' + trendCost(point)"
          :aria-pressed="day === point.date" @click="day = point.date">
          <span class="trend-cols">
            <i :style="{height: fraction(point.income, maximum) + '%'}"></i>
            <i :style="{height: fraction(point.upstream_cost, maximum) + '%'}"></i>
          </span>
          {{ point.date.slice(5) }}
        </button>
      </div>
      <div v-else class="op-state" :class="{ 'op-bad': trendFailed }">{{ trendFailed ? '趋势暂不可用，请稍后刷新。' : trend ? '没有趋势记录' : '正在汇总各日数据…' }}</div>
      <div v-if="pointAtDay" class="op-notice op-bar">
        <strong>{{ pointAtDay.date }}</strong>
        <span>用量 {{ usd(pointAtDay.income) }}</span>
        <span>成本 {{ trendCost(pointAtDay) }}</span>
        <span v-if="!pointAtDay.complete" class="op-warn">{{ upstream ? '来源不全' : '部分成本未记录' }}</span>
        <button v-if="pointAtDay.date !== date" class="op-action op-push" @click="emit('date', pointAtDay.date)">查看当日明细 →</button>
      </div>
    </section>

    <section v-if="statement" class="op-box">
      <div class="op-top">
        <h3>平台模型明细</h3><span class="op-meta">{{ models.length }} 个模型</span>
        <input v-model="query" type="search" class="op-push" aria-label="搜索模型" placeholder="搜索模型" />
      </div>
      <div v-if="models.length" class="op-table">
        <table>
          <thead><tr><th>模型</th><th>调用次数</th><th>计费用量</th><th>用量占比</th><th>有记录的成本</th><th>成本覆盖</th></tr></thead>
          <tbody>
            <tr v-for="row in models" :key="row.model">
              <td><b>{{ row.model || '未识别模型' }}</b></td><td>{{ num(row.requests) }}</td><td>{{ usd(row.usage) }}</td>
              <td class="share">{{ statement.usage ? num(fraction(row.usage, statement.usage), 1) + '%' : '—' }}<div class="op-track"><i :style="{width:fraction(row.usage, statement.usage) + '%'}"></i></div></td>
              <td>{{ row.knownRequests ? usd(row.knownCost) : '—' }}</td>
              <td :class="{ 'op-warn': row.knownRequests < row.requests }">{{ num(row.knownRequests) }} / {{ num(row.requests) }} 笔</td>
            </tr>
          </tbody>
        </table>
      </div>
      <p v-else class="op-state">{{ query ? '没有符合条件的模型' : '当日没有模型用量' }}</p>
      <p class="op-notice">平台用量含订阅额度消耗，和订阅订单实收分开核算。成本仅统计有独立记录的请求，未记录的部分显示为「—」。</p>
    </section>

    <section v-if="upstream" class="op-box">
      <div class="op-top"><h3>调度报表对账</h3>
        <span v-if="report?.stale" class="op-warn op-meta">{{ reportFailed ? '缓存数据 · 刷新失败' : '缓存数据 · 更新中' }}</span>
        <span v-if="report && !report.complete" class="op-warn op-push">部分来源未完成汇总</span>
      </div>
      <div v-if="report?.summary" class="op-grid">
        <div class="op-list">
          <div><span>平台直连用量</span><b>{{ sourceAmount(report.summary.sub2api_direct_income, report.income?.sub2api_direct?.status) }}</b></div>
          <div><span>其他下游用量</span><b>{{ sourceAmount(report.summary.newapi_income, report.income?.newapi?.status) }}</b></div>
          <div><span>上游折算成本</span><b>{{ report.summary.successful_cost_sources ? usd(report.summary.upstream_cost) : '—' }}</b></div>
          <div><span>估算差额</span><b v-if="report.complete && report.summary.successful_cost_sources" :class="report.summary.profit < 0 ? 'op-bad' : 'op-ok'">{{ usd(report.summary.profit) }}</b><b v-else>成本来源不足</b></div>
        </div>
        <div v-if="report.upstream_costs?.length" class="op-table">
          <table>
            <thead><tr><th>上游来源</th><th>请求数</th><th>折算成本</th></tr></thead>
            <tbody>
              <tr v-for="row in report.upstream_costs" :key="row.balance_account_id">
                <td>{{ row.balance_account_name || '账号 #' + row.balance_account_id }}</td>
                <td>{{ row.status === 'ok' ? num(row.requests) : '—' }}</td>
                <td>{{ row.status === 'ok' ? usd(row.converted_cost) : row.status === 'duplicate' ? '重复来源' : '未获取' }}</td>
              </tr>
            </tbody>
          </table>
        </div>
        <p v-else class="op-state">未获取上游成本来源</p>
      </div>
      <p v-else class="op-state" :class="{'op-bad':reportFailed}">{{ reportFailed ? '调度报表暂不可用，请稍后刷新。' : '正在读取调度报表…' }}</p>
      <p class="op-notice">趋势和对账取自调度服务，可能包括其他下游。与平台用量存在重叠，请勿相加。估算差额仅用于对账，实际利润以订单与采购账单为准。</p>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { fraction, matches, num, usd, useOpsQuery, type OpsProfit, type OpsSettlement, type OpsTrend, type OpsUsage } from './OpsData'

const props = defineProps<{ date: string; reportsAllowed?: boolean }>()
const emit = defineEmits<{ date: [value: string] }>()
const day = ref(props.date)
const query = ref('')
const { data: statement, read: getStatement, failed: statementFailed } = useOpsQuery<OpsSettlement>('settlement')
const { data: report, read: getReport, failed: reportFailed } = useOpsQuery<OpsProfit>('daily-profit/overview')
const upstream = ref(false)
const { data: remoteTrend, read: getTrend, failed: remoteFailed } = useOpsQuery<OpsTrend>('daily-profit/trend')
const { data: week, read: getWeek, failed: weekFailed } = useOpsQuery<(OpsUsage & { date: string })[]>('settlement')
const trend = computed<OpsTrend | undefined>(() => upstream.value ? remoteTrend.value : (Array.isArray(week.value) ? {
  points: week.value.map(row => ({ date: row.date, income: row.usage, upstream_cost: row.knownCost,
    complete: row.requests === row.knownRequests, knownRequests: row.knownRequests, requests: row.requests }))
} : undefined))
const trendFailed = computed(() => upstream.value ? remoteFailed.value : weekFailed.value)
void getStatement({ date: props.date })
void getWeek({ date: props.date, trend: 7 })
function toggleReport() {
  if (!props.reportsAllowed) return
  if (!upstream.value && !window.confirm('调度服务可能查询已绑定上游的用量数据，确认读取报表？')) return
  upstream.value = !upstream.value
  if (upstream.value) {
    void getReport({ date: props.date })
    void getTrend({ date: props.date, days: 7 })
  }
}

const models = computed(() => (statement.value?.byModel || []).filter(row => matches(query.value, row.model)).sort((a,b) => b.usage - a.usage))
const maximum = computed(() => Math.max(0, ...(trend.value?.points || []).flatMap(p => [p.income, p.upstream_cost])))
const pointAtDay = computed(() => trend.value?.points?.find(row => row.date === day.value) ?? trend.value?.points?.at(-1))
function trendCost(point: OpsTrend['points'][number]) {
  if (!upstream.value && !point.knownRequests) return point.requests ? '未记录' : '无调用'
  return point.upstream_cost || point.knownRequests ? usd(point.upstream_cost) : '无已计成本'
}
function sourceAmount(n: number, status?: string) {
  if (status === 'unconfigured') return '未接入'
  return status && status !== 'ok' ? '未获取' : usd(n)
}
</script>

<style scoped>
.op-dot.sale::before, .trend-cols i:first-child { background:var(--op-sale) }
.op-dot.cost::before, .trend-cols i:last-child { background:var(--op-cost) }
.trend { display:grid; grid-template-columns:repeat(7,minmax(0,1fr)); padding:12px; gap:4px }
.trend button { min-width:0; padding:4px; border-radius:6px; color:var(--adm-muted); font-size:12px }
.trend button:hover, .trend button[aria-pressed=true] { background:var(--adm-hover); color:var(--adm-accent) }
.trend-cols { display:flex; justify-content:center; align-items:flex-end; height:138px; gap:4px; margin-bottom:5px; border-bottom:1px solid var(--adm-line); background:linear-gradient(transparent calc(100% - 1px),var(--adm-line) 1px) 0 0/100% 33.333% }
.trend-cols i { width:min(24%,28px); border-radius:4px 4px 0 0 }
.share { width:20% }
@media(max-width:600px){ .trend { gap:0; padding:10px 4px }.trend button { font-size:10px; padding:3px 0 } }
</style>
