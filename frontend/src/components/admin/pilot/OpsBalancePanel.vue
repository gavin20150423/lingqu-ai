<template>
  <div class="op-stack balance-panel">
    <OpsEditor v-if="editing && editable" v-bind="editing" :probe-allowed="probeAllowed"
      :isolated="isolated" @close="editing = undefined" @saved="saved" />
    <div v-if="data?.summary" class="balance-counts" role="group" aria-label="按余额状态筛选">
      <button v-for="item in counts" :key="item.value" type="button" :data-tone="item.tone"
        :aria-pressed="filter === item.value" @click="filter = filter === item.value ? 'all' : item.value">
        <span><Icon :name="item.icon" size="sm" />{{ item.label }}</span>
        <strong>{{ num(item.count) }}</strong>
      </button>
    </div>
    <section class="op-box">
      <div class="op-top">
        <input v-model="search" type="search" placeholder="搜索账号、服务类型或 ID" aria-label="搜索上游名称或类型" />
        <PilotSelect v-model="filter" class="balance-filter" aria-label="余额状态" :options="filters" />
        <span v-if="data?.settings" class="op-meta">自动刷新 · {{ mins(data.settings.auto_refresh_minutes) }}</span>
        <div class="op-push op-bar">
          <button type="button" class="op-btn" title="重新读取余额记录，不发起外部查询" :disabled="busy" @click="reload">
            <Icon name="refresh" size="sm" :class="{ 'animate-spin': loading }" />刷新数据
          </button>
          <button v-if="editable" class="op-btn" type="button" :disabled="busy" @click="editing = { kind: 'schedule' }">
            <Icon name="clock" size="sm" />自动刷新设置
          </button>
          <button v-if="canQuery && (manage || demo)" type="button" class="op-btn"
            :disabled="busy || !data?.summary?.monitored" @click="query()">
            {{ refreshing === 'all' ? '查询中…' : '更新全部余额' }}
          </button>
          <button v-if="editable" class="op-btn add-account" type="button" :disabled="busy" @click="editing = { kind: 'account' }">
            <Icon name="plus" size="sm" />新增上游账号
          </button>
        </div>
      </div>
      <div v-if="notice" class="balance-notice" :data-tone="notice.tone" :role="notice.tone === 'ok' ? 'status' : 'alert'">
        <Icon :name="notice.tone === 'ok' ? 'checkCircle' : 'exclamationCircle'" size="sm" />
        <span>{{ notice.message }}</span>
        <button v-if="hasFailures && filter !== 'error'" type="button" @click="filter = 'error'; search = ''">只看失败</button>
        <button class="op-push" type="button" aria-label="关闭提示" @click="notice = undefined"><Icon name="x" size="sm" /></button>
      </div>
      <div v-if="rows.length" class="op-table">
        <table aria-label="上游余额">
          <thead>
            <tr>
              <th>上游账号</th><th>监控状态</th><th class="amount">原始余额</th><th class="amount">折算余额</th>
              <th>低余额告警</th><th>余额更新时间</th><th v-if="canQuery || editable">操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="{ row, state, queryState } in rows" :key="row.id" :data-state="state"
              :aria-busy="queryState === 'pending'">
              <td>
                <b>{{ row.name }}</b>
                <small>{{ serviceName(row.type) }} · #{{ row.id }}</small>
              </td>
              <td>
                <span class="balance-state" :data-tone="states[state].tone">
                  <Icon v-if="state === 'low'" name="exclamationTriangle" size="xs" />
                  <i v-else aria-hidden="true" />{{ states[state].label }}
                </span>
              </td>
              <td class="amount"><span class="mobile-label">原始余额</span>{{ amount(row.balance, row) }}</td>
              <td class="amount"><span class="mobile-label">折算余额</span><b :data-tone="state === 'low' ? 'bad' : undefined">{{ amount(row.converted_balance, row) }}</b></td>
              <td>
                <span class="balance-alert" :data-tone="!row.alert_enabled || !row.enabled ? 'muted' : 'warn'">
                  <Icon v-if="row.alert_enabled" name="bell" size="xs" />
                  <span class="mobile-label">告警</span>{{ !row.alert_enabled ? '未开启' : !row.enabled ? '已暂停' : row.threshold > 0 ? '已开启' : '未设阈值' }}
                </span>
                <small v-if="row.threshold > 0">低于 {{ num(row.threshold) }} {{ row.unit }}</small>
              </td>
              <td>
                <span class="op-meta"><span class="mobile-label">更新于 </span>{{ when(row.balance_updated_time, true) }}</span>
                <small v-if="queryState" class="query-state" :data-tone="outcomes[queryState].tone" role="status">
                  <Icon :name="outcomes[queryState].icon" size="xs" :class="{ 'animate-spin': queryState === 'pending' }" />
                  {{ outcomes[queryState].label }}
                </small>
              </td>
              <td v-if="canQuery || editable">
                <button v-if="canQuery" type="button" class="op-action" :disabled="!row.enabled || busy" @click="query(row)">
                  {{ queryState === 'pending' ? '查询中…' : queryState === 'error' ? '重新查询' : '查询余额' }}
                </button>
                <button v-if="editable" type="button" class="op-action" :disabled="busy" @click="editing = { kind: 'account', id: String(row.id) }">编辑</button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <p v-else class="op-state">{{ failed ? '余额数据加载失败，请刷新后重试。' : !data ? '正在读取余额…' : !data.items?.length ? '尚未接入上游余额账号' : '没有符合筛选条件的账号' }}</p>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, onScopeDispose, ref } from 'vue'
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores/app'
import { pilotPost } from './api'
import { usePilotAction } from './usePilotAction'
import OpsEditor from './OpsEditor.vue'
import PilotSelect from './PilotSelect.vue'
import { opsMessage, type OpsKind } from './OpsForm'
import { createBalancePreview } from './OpsBalancePreview'
import { matches, mins, num, useOpsQuery, when, type OpsBalance, type OpsBalances } from './OpsData'

const props = defineProps<{ probeAllowed: boolean; manage?: boolean; isolated?: boolean; preview?: boolean }>()
const demo = import.meta.env.DEV && props.isolated && props.preview ? createBalancePreview() : null
const editable = computed(() => props.manage && !demo)
const canQuery = computed(() => !!demo || (props.probeAllowed && !props.isolated))
const runAction = usePilotAction()
const app = useAppStore()
let disposed = false
onScopeDispose(() => { disposed = true })
const editing = ref<{ kind: OpsKind; id?: string }>()
const search = ref('')
const filter = ref('all')
const refreshing = ref<number | 'all' | null>(null)
const notice = ref<{ message: string; tone: 'ok' | 'warn' | 'bad' }>()
const { data, failed, loading, read } = useOpsQuery<OpsBalances>('channel-balances/overview', { keepPrevious: true })
const busy = computed(() => refreshing.value !== null || loading.value)
const states = {
  low: { label: '余额不足', tone: 'bad' },
  active: { label: '监控中', tone: 'ok' },
  waiting: { label: '待同步', tone: 'warn' },
  off: { label: '已停用', tone: 'muted' }
}
const outcomes = {
  pending: { label: '正在查询', tone: 'accent', icon: 'refresh' },
  success: { label: '查询成功', tone: 'ok', icon: 'checkCircle' },
  error: { label: '查询失败', tone: 'bad', icon: 'exclamationCircle' },
  skipped: { label: '已跳过', tone: 'warn', icon: 'infoCircle' }
} as const
type QueryState = keyof typeof outcomes
type QueryResults = Record<number, Exclude<QueryState, 'pending'>>
interface RefreshReport {
  success: boolean
  succeeded: number
  failed: number
  skipped?: number
  results?: { id: number; success: boolean; skipped?: boolean }[]
}
const results = ref<QueryResults>({})
const hasFailures = computed(() => Object.values(results.value).includes('error'))

// Until first successful sync the stored zero is a placeholder, not a low balance.
function stateOf(row: OpsBalance): keyof typeof states {
  if (!row.enabled) return 'off'
  if (!row.balance_updated_time) return 'waiting'
  return row.low_balance ? 'low' : 'active'
}
function serviceName(value: string) {
  return ({ sub2api: 'Sub2API', newapi: 'New API' } as Record<string, string>)[value] || '不支持的服务'
}
function amount(value: number, row: OpsBalance) {
  return row.balance_updated_time ? [num(value), row.unit].filter(Boolean).join(' ') : '—'
}
const counts = computed(() => [
  { label: '上游账号', icon: 'server', tone: 'accent', value: 'all', count: data.value?.summary?.total },
  { label: '监控中', icon: 'checkCircle', tone: 'ok', value: 'active', count: data.value?.summary?.monitored },
  { label: '余额不足', icon: 'exclamationTriangle', tone: 'bad', value: 'low', count: data.value?.items?.filter(r => stateOf(r) === 'low').length },
  { label: '告警已开启', icon: 'bell', tone: 'warn', value: 'alert', count: data.value?.summary?.alert_enabled }
] as const)
const filters = [
  { value: 'all', label: '全部状态' }, { value: 'active', label: '监控中' },
  { value: 'low', label: '余额不足' }, { value: 'alert', label: '告警已开启' },
  { value: 'waiting', label: '待同步' }, { value: 'off', label: '已停用' },
  { value: 'error', label: '查询失败' }
]
const rows = computed(() => (data.value?.items ?? []).filter(row => {
  if (!matches(search.value, row.name, serviceName(row.type), row.type, row.id)) return false
  switch (filter.value) {
    case 'all': return true
    case 'active': return row.enabled
    case 'alert': return row.alert_enabled
    case 'error': return results.value[row.id] === 'error'
    default: return stateOf(row) === filter.value
  }
}).map(row => {
  const pending = refreshing.value === row.id || (refreshing.value === 'all' && row.enabled)
  const queryState: QueryState | undefined = pending ? 'pending' : results.value[row.id]
  return { row, state: stateOf(row), queryState }
}))

function announce(message: string, tone: 'ok' | 'warn' | 'bad') {
  if (disposed) return
  notice.value = { message, tone }
  if (tone === 'bad') app.showError(message)
  if (tone === 'warn') app.showWarning(message)
}

async function load() {
  if (disposed) return
  if (demo) data.value = demo.overview()
  else await read()
}
async function reload() {
  if (busy.value) return
  notice.value = undefined
  await load()
  if (failed.value) announce('读取余额记录失败，请稍后重试。', 'bad')
  else {
    results.value = {}
    if (filter.value === 'error') filter.value = 'all'
  }
}
async function saved(message: string) {
  editing.value = undefined
  await reload()
  if (!failed.value) announce(message, 'ok')
}

function refreshError(e: unknown) {
  const status = (e as { status?: number })?.status
  if (status === 409) return '已有余额任务正在执行，请稍后再试。'
  if (status === 502) return '请检查服务连接和账号凭据后重试。'
  return opsMessage(e)
}

async function query(row?: OpsBalance) {
  if (!canQuery.value || busy.value || (row ? !row.enabled : !props.manage && !demo)) return
  const name = row ? '「' + row.name + '」' : '全部监控账号'
  if (!demo && !window.confirm('立即查询' + name + '的余额？这可能触发低余额通知。')) return
  refreshing.value = row?.id ?? 'all'
  notice.value = undefined
  try {
    let message: string
    let tone: 'ok' | 'warn' | 'bad' = 'ok'
    if (row) {
      const response = demo ? await demo.refresh(row.id) : await runAction(() =>
        pilotPost<{ success: boolean }>('channel-balances/accounts/' + row.id + '/refresh'))
      if (!response.success) throw new Error()
      results.value[row.id] = 'success'
      message = name + ' 余额已更新。'
    } else {
      const report: RefreshReport = demo ? await demo.refresh() : await runAction(() =>
        pilotPost<RefreshReport>('channel-balances/accounts/refresh'))
      if (report.success === false || !Number.isInteger(report.succeeded) || !Number.isInteger(report.failed)) throw new Error()
      const batch: QueryResults = {}
      for (const item of report.results ?? []) {
        batch[item.id] = item.skipped ? 'skipped' : item.success ? 'success' : 'error'
      }
      results.value = batch
      message = '已更新 ' + report.succeeded + ' 个，失败 ' + report.failed + ' 个，跳过 ' + (report.skipped ?? 0) + ' 个。'
      tone = report.failed ? 'bad' : report.skipped ? 'warn' : 'ok'
    }
    await load()
    if (failed.value) {
      message += ' 列表读取失败，当前显示上次记录，请刷新数据。'
      if (tone === 'ok') tone = 'warn'
    }
    announce(message, tone)
  } catch (error) {
    if ((error as { code?: string })?.code === 'STEP_UP_CANCELLED') return
    if (row) results.value[row.id] = 'error'
    announce(name + ' 查询失败。' + (demo ? '模拟连接超时。' : refreshError(error)), 'bad')
  } finally {
    refreshing.value = null
  }
}

void load()
</script>

<style scoped>
.balance-panel [data-tone="accent"] { color:var(--adm-accent) }
.balance-panel [data-tone="ok"] { color:var(--op-ok) }
.balance-panel [data-tone="warn"] { color:var(--op-warn) }
.balance-panel [data-tone="bad"] { color:var(--op-bad) }
.balance-panel [data-tone="muted"] { color:var(--adm-muted) }
.balance-counts { display:grid;grid-template-columns:repeat(4,minmax(0,1fr));gap:1px;overflow:hidden;border:1px solid var(--adm-line);border-radius:10px;background:var(--adm-line) }
.balance-counts button { display:flex;gap:6px;align-items:center;justify-content:space-between;padding:12px clamp(12px,1.2vw,20px);background:var(--adm-surface) }
.balance-counts button:hover { background:var(--adm-hover) }
.balance-counts button[aria-pressed=true] { background:color-mix(in srgb,currentColor 9%,var(--adm-surface));box-shadow:inset 0 -2px currentColor }
.balance-counts button:focus-visible { outline-offset:-3px }
.balance-counts span,.balance-state,.balance-alert,.balance-panel .query-state,.balance-notice { display:flex;align-items:center;gap:6px;font-size:12px;font-weight:500 }
.balance-counts strong { font-size:18px;line-height:1.35;letter-spacing:-.02em }
.balance-panel .balance-filter { width:124px }
.balance-panel .add-account { background:var(--adm-action);border-color:var(--adm-action);color:var(--adm-on-action);font-weight:600 }
.balance-panel .add-account:hover:not(:disabled) { background:var(--adm-action);filter:brightness(1.07) }
.balance-panel .op-bar { gap:8px }
.balance-panel .balance-notice { padding:10px 16px;gap:8px;overflow-wrap:anywhere;background:color-mix(in srgb,currentColor 7%,var(--adm-surface));border-bottom:1px solid var(--adm-line) }
.balance-notice svg,.balance-notice button { flex-shrink:0 }
.balance-notice button:first-of-type:not(.op-push) { text-decoration:underline;text-underline-offset:2px }
.balance-panel .op-table { max-height:clamp(340px,calc(100dvh - 330px),1000px);scrollbar-width:thin }
.balance-panel .op-table td { padding-block:9px }
.balance-panel .amount { text-align:right }
.balance-panel .mobile-label { display:none }
.balance-panel td.amount { font-variant-numeric:tabular-nums }
.balance-panel .op-table :is(th,td):last-child { text-align:right }
.balance-panel .op-table :is(th,td):last-child small { justify-content:flex-end }
.balance-panel .balance-state { display:inline-flex;padding:3px 8px;border-radius:6px;background:color-mix(in srgb,currentColor 10%,transparent) }
.balance-state i { width:6px;height:6px;border-radius:50%;background:currentColor }
.balance-panel tr[data-state=low] td:first-child { box-shadow:inset 3px 0 var(--op-bad) }
.balance-panel tr[aria-busy=true] td { background:var(--adm-selected) }
.balance-panel td:last-child .op-action { min-width:4em;white-space:nowrap }
.balance-panel td:last-child .op-action + .op-action { min-width:0;margin-left:16px }
@media (max-width:720px) {
  .balance-counts { grid-template-columns:repeat(2,minmax(0,1fr)) }
  .balance-panel .op-bar { margin-left:0;gap:6px }
  .balance-panel .op-btn { padding-inline:8px }
}
@media (max-width:680px) {
  .balance-panel .op-table { max-height:none }
  .balance-panel table,.balance-panel tbody { display:block }
  .balance-panel thead { position:absolute;width:1px;height:1px;overflow:hidden;clip-path:inset(50%) }
  .balance-panel table tr { display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:9px;padding:12px;align-items:center }
  .balance-panel table tr + tr { border-top:1px solid var(--adm-line) }
  .balance-panel table tr td { display:block;max-width:none;min-width:0;padding:0;border:0;white-space:normal;overflow-wrap:anywhere }
  .balance-panel table tr td:nth-child(even) { text-align:right }
  .balance-panel table tr td:nth-child(odd).amount { text-align:left }
  .balance-panel table tr td:nth-child(6) small { justify-content:flex-end }
  .balance-panel table tr td:nth-child(7) { grid-column:1 / -1 }
  .balance-panel table tr td .op-action { padding:5px 9px;border:1px solid var(--adm-line);border-radius:6px;background:var(--adm-surface) }
  .balance-panel table tr[data-state=low] td:first-child { box-shadow:none }
  .balance-panel table tr[data-state=low] { box-shadow:inset 3px 0 var(--op-bad) }
  .balance-panel table tr[aria-busy=true] { background:var(--adm-selected) }
  .balance-panel .mobile-label { display:inline }
  .balance-panel .amount .mobile-label { display:block;color:var(--adm-muted);font-size:12px }
}
</style>
