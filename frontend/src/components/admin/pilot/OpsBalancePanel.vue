<template>
  <div class="op-stack">
    <OpsEditor v-if="editing" v-bind="editing" :probe-allowed="probeAllowed"
      :isolated="isolated" @close="editing = undefined" @saved="saved" />
    <div v-if="manage" class="op-bar">
      <button class="op-btn" type="button" @click="editing = { kind:'account' }">＋ 新增上游账号</button>
      <button class="op-btn" type="button" @click="editing = { kind:'schedule' }">自动刷新设置</button>
      <button v-if="probeAllowed && !isolated" type="button" class="op-btn" :disabled="refreshing !== null || !data?.summary?.monitored" @click="refreshAll">
        {{ refreshing === -1 ? '查询中…' : '更新全部余额' }}
      </button>
      <span class="op-push op-meta">上游账号用于余额监控与采购核对，不会创建网关调度账号。</span>
    </div>
    <div v-if="data?.summary" class="op-metrics">
      <div><span>上游账号</span><strong>{{ num(data.summary.total) }}</strong></div>
      <div><span>监控中</span><strong>{{ num(data.summary.monitored) }}</strong></div>
      <div><span>余额不足</span><strong :class="{ 'op-warn': lowCount }">{{ num(lowCount) }}</strong></div>
      <div><span>余额告警已开启</span><strong>{{ num(data.summary.alert_enabled) }}</strong></div>
    </div>
    <section class="op-box">
      <div class="op-top">
        <h3>上游余额</h3>
        <span v-if="data?.settings" class="op-meta">自动刷新配置 · {{ mins(data.settings.auto_refresh_minutes) }}</span>
        <input v-model="search" type="search" class="op-push" placeholder="搜索上游名称或类型" aria-label="搜索上游名称或类型" />
        <select v-model="filter" aria-label="余额状态">
          <option value="all">全部状态</option>
          <option value="low">余额不足</option>
          <option value="active">监控中</option>
          <option value="off">已停用</option>
        </select>
      </div>
      <p v-if="notice" role="status" class="op-notice">{{ notice }}</p>
      <div v-if="rows.length" class="op-table">
        <table>
          <thead><tr><th>上游账号</th><th>状态</th><th>原始余额</th><th>折算余额</th><th>告警阈值</th><th>更新时间</th><th v-if="probeAllowed || manage">操作</th></tr></thead>
          <tbody>
            <tr v-for="row in rows" :key="row.id">
              <td><b>{{ row.name }}</b><small>{{ row.type }} · #{{ row.id }}</small></td>
              <td><span class="op-dot" :class="!row.enabled || !row.balance_updated_time ? 'op-meta' : row.low_balance ? 'op-bad' : 'op-ok'">
                {{ !row.enabled ? '已停用' : !row.balance_updated_time ? '待同步' : row.low_balance ? '余额不足' : '监控中' }}
              </span></td>
              <td>{{ row.balance_updated_time ? num(row.balance) + ' ' + row.unit : '待同步' }}</td>
              <td><b>{{ row.balance_updated_time ? num(row.converted_balance) + ' ' + row.unit : '—' }}</b></td>
              <td>{{ row.alert_enabled ? num(row.threshold) : '未开启' }}</td>
              <td>{{ when(row.balance_updated_time) }}</td>
              <td v-if="probeAllowed || manage">
                <button v-if="probeAllowed && !isolated" type="button" class="op-action" :disabled="!row.enabled || refreshing !== null" @click="refresh(row)">
                  {{ refreshing === row.id ? '查询中…' : '查询余额' }}
                </button>
                <button v-if="manage" type="button" class="op-action" :disabled="refreshing !== null" @click="editing = { kind:'account', id:String(row.id) }">编辑</button>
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
import { computed, ref } from 'vue'
import { pilotPost } from './api'
import { usePilotAction } from './usePilotAction'
import OpsEditor from './OpsEditor.vue'
import { opsMessage, type OpsKind } from './OpsForm'
import { matches, mins, num, useOpsQuery, when, type OpsBalance, type OpsBalances } from './OpsData'

const runAction = usePilotAction()
const props = defineProps<{ probeAllowed: boolean; manage?:boolean; isolated?:boolean }>()
const editing = ref<{kind:OpsKind; id?:string}>()
const search = ref('')
const filter = ref('all')
const refreshing = ref<number | null>(null)
const notice = ref('')
const { data, failed, read } = useOpsQuery<OpsBalances>('channel-balances/overview')
void read()
async function saved(message:string){
  editing.value = undefined
  notice.value = message
  await read()
}
function refreshError(e: unknown) {
  return (e as { status?: number })?.status === 409 ? '余额刷新正在执行，可在后台任务中查看进度。' : opsMessage(e)
}
async function refreshAll(){
  if(!props.probeAllowed || props.isolated || refreshing.value !== null) return
  if(!window.confirm('立即查询全部监控账号的余额？这可能触发低余额通知。')) return
  refreshing.value = -1
  notice.value = ''
  try {
    const report = await runAction(() => pilotPost<{succeeded:number;failed:number}>('channel-balances/accounts/refresh'))
    await read()
    notice.value = '已更新 ' + report.succeeded + ' 个，失败 ' + report.failed + ' 个。'
  } catch (e) { notice.value = refreshError(e) }
  finally { refreshing.value = null }
}

// A new account has a zero placeholder until the first successful sync.
const isLow = (row: OpsBalance) => row.balance_updated_time > 0 && row.low_balance
const lowCount = computed(() => data.value?.items?.filter(isLow).length ?? 0)
const rows = computed(() => (data.value?.items ?? []).filter(row => {
  if (!matches(search.value, row.name, row.type)) return false
  if (filter.value === 'active') return row.enabled
  if (filter.value === 'low') return isLow(row)
  if (filter.value === 'off') return !row.enabled
  return true
}))

async function refresh(row: OpsBalance) {
  if (!props.probeAllowed || props.isolated || !row.enabled || refreshing.value !== null) return
  if (!window.confirm('查询上游余额将更新余额记录，可能触发已配置的低余额通知。确认继续？')) return
  refreshing.value = row.id
  notice.value = ''
  try {
    const response = await runAction(() => pilotPost<{ success: boolean }>('channel-balances/accounts/' + row.id + '/refresh'))
    if (!response.success) throw new Error()
    await read()
    notice.value = row.name + (failed.value ? ' 已查询，请刷新后查看结果。' : ' 余额已更新。')
  } catch (e) {
    if ((e as { code?: string })?.code === 'STEP_UP_CANCELLED') return
    notice.value = refreshError(e)
  } finally {
    refreshing.value = null
  }
}
</script>

<style scoped>
.op-action + .op-action{margin-left:12px}
</style>
