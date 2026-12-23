<template>
  <div class="dispatch-panel">
    <div class="dp-bar">
      <select v-model.number="hours" aria-label="时间范围">
        <option v-for="value in [1, 3, 12, 24]" :key="value" :value="value">近 {{ value }} 小时</option>
      </select>
      <select v-model="filter" aria-label="调度结果">
        <option value="">全部结果</option><option value="success">请求成功</option>
        <option value="failure">请求失败</option><option value="no_channel">无可用账号</option>
        <option value="switch">发生切换</option><option value="fallback">降级与兜底</option>
      </select>
      <input type="search" v-model.trim="text" aria-label="搜索调度记录" placeholder="请求 ID、模型、账号或原因" />
      <span class="dp-push dp-note" v-if="report?.summary">
        {{ report.summary.totalDecisions }} 次决策 · {{ report.summary.switches }} 次切换 ·
        {{ report.summary.retriedRequests ?? 0 }} 个请求重试
      </span>
    </div>
    <p v-if="error" class="dp-alert" role="alert">{{ error }}</p>
    <div v-else-if="!report" class="dp-empty" role="status">正在读取调度记录…</div>
    <template v-else>
      <div class="dp-scroll">
        <table class="dp-table">
          <thead><tr>
            <th>决策时间</th><th>模型 / 请求 ID</th><th>分组</th><th>选中账号</th><th>选择原因</th>
            <th>调度耗时</th><th>结果</th><th>操作</th>
          </tr></thead>
          <tbody>
            <tr v-for="(row, index) in slice" :key="index">
              <td>{{ time(row.createdAt) }}</td>
              <td><b>{{ row.model || '—' }}</b><small class="dp-name" :title="row.requestId">{{ row.requestId }}</small></td>
              <td>{{ row.groupName || '#' + row.groupId }}</td><td>{{ account(row) }}</td>
              <td><span class="dp-name dp-reason" :title="reason(row)">{{ reason(row) }}</span></td><td>{{ ms(row.selectionLatencyMs) }}</td>
              <td><i class="dp-dot" :data-state="row.decision === 'no_channel' ? 'failed' : row.outcome"></i>{{ outcome(row) }}</td>
              <td><button type="button" class="dp-link" @click="selected = row">决策详情</button></td>
            </tr>
          </tbody>
        </table>
        <p v-if="!rows.length" class="dp-empty">{{ report.records?.length ? '没有符合条件的记录' : '此时段暂无调度记录' }}</p>
      </div>
      <div class="dp-bar">
        <span class="dp-note">共 {{ rows.length }} 条 · 近期记录可展开候选评分与排除原因</span>
        <template v-if="pages > 1">
          <span class="dp-push">{{ page }} / {{ pages }}</span>
          <button type="button" class="dp-btn" :disabled="page === 1" @click="page--">上一页</button>
          <button type="button" class="dp-btn" :disabled="page >= pages" @click="page++">下一页</button>
        </template>
      </div>
    </template>
    <BaseDialog v-if="selected" :show="true" title="调度决策详情" width="wide" @close="selected = undefined">
      <div class="dispatch-panel">
        <b>{{ selected.model }} · {{ account(selected) }} · {{ outcome(selected) }}</b>
        <span class="dp-note">{{ selected.requestId }} · {{ time(selected.createdAt) }}</span>
        <p>{{ reason(selected) }}</p>
        <div class="dp-bar">
          <span>调度耗时 {{ ms(selected.selectionLatencyMs) }}</span>
          <span>请求耗时 {{ ms(selected.outcomeLatencyMs) }}</span>
          <span>同请求切换 {{ selected.requestSwitchCount ?? 0 }} 次</span>
          <span v-if="selected.retryAttempt">第 {{ selected.retryAttempt }} 次尝试</span>
          <span v-if="selected.previousAccountId">本组前一次选中 {{ selected.previousAccountName || '#' + selected.previousAccountId }}</span>
        </div>
        <div v-if="Object.keys(selected.skippedByReason || {}).length" class="dp-bar">
          <span v-for="(count, key) in selected.skippedByReason" :key="key" class="dp-tag">{{ skipped[key] || key }} · {{ count }}</span>
        </div>
        <div v-if="selected.scores?.length || selected.excludedAccounts?.length" class="dp-scroll">
          <table class="dp-table">
            <thead><tr><th>候选账号</th><th>评分</th><th>结果</th></tr></thead>
            <tbody>
              <tr v-for="item in selected.scores" :key="item.AccountID">
                <td>{{ item.accountName || '#' + item.AccountID }}</td><td>{{ item.Total.toFixed(2) }}</td>
                <td>{{ selected.selectedAccountId === item.AccountID ? '选中' : '参与评分' }}</td>
              </tr>
              <tr v-for="item in selected.excludedAccounts" :key="'excluded-' + item.AccountID">
                <td>{{ item.accountName || '#' + item.AccountID }}</td><td>—</td><td>{{ skipped[item.reason] || item.reason }}</td>
              </tr>
            </tbody>
          </table>
        </div>
        <p v-else class="dp-note">该条记录未附逐账号评分与排除详情。</p>
        <template v-if="attempts.length > 1">
          <strong>同一请求的其他决策</strong>
          <button v-for="(item, index) in attempts" :key="index" type="button" class="dp-link" :disabled="item === selected" @click="selected = item">
            {{ time(item.createdAt) }} · {{ account(item) }} · {{ outcome(item) }}
          </button>
        </template>
      </div>
    </BaseDialog>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, shallowRef, watch } from 'vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { pilotGet } from './api'
import { type Decision, type Report, mergeReports, ms, skipped, time } from './DispatchData'
const props = defineProps<{ recent: Decision[], groupId: string, revision: number, isolated?: boolean }>()
const text = ref('')
const filter = ref('')
const hours = ref(props.isolated ? 24 : 1)
const page = ref(1)
const report = shallowRef<Report>()
const selected = shallowRef<Decision>()
const error = ref('')
const outcomes: Record<string, string> = { success: '成功', failure: '失败', ignored: '已忽略', canceled: '已取消' }
const outcome = (row: Decision) => row.decision === 'no_channel' ? '无可用账号' : outcomes[row.outcome || ''] || row.outcome || '未回报'
const account = (row: Decision) => row.selectedAccountName || (row.selectedAccountId ? '#' + row.selectedAccountId : '—')
const reason = (row: Decision) => row.reason === 'preferred_account' ? '命中优先账号' : row.reasonText || row.reason || '—'
const all = computed(() => report.value ? mergeReports(report.value, props.recent) : [])
const attempts = computed(() => all.value.filter(d => d.requestId && d.requestId === selected.value?.requestId))
const rows = computed(() => all.value.filter(d => {
  if (filter.value === 'switch' ? d.changeType !== 'switch' :
    filter.value === 'fallback' ? !/fallback|last_resort|canary/.test(d.reason) :
      filter.value && filter.value !== d.decision && filter.value !== d.outcome) return false
  return !text.value || [d.model, d.requestId, account(d), d.selectedAccountId, reason(d), d.groupName]
    .some(value => value?.toLowerCase().includes(text.value.toLowerCase()))
}))
const pages = computed(() => Math.ceil(rows.value.length / 30))
const slice = computed(() => rows.value.slice((page.value - 1) * 30, page.value * 30))
watch([filter, text], () => { page.value = 1 })
let seq = 0
watch([() => props.groupId, () => props.revision, hours], async () => {
  const id = ++seq
  error.value = ''
  page.value = 1
  report.value = undefined
  selected.value = undefined
  try {
    const data = await pilotGet<Report>('dispatch-records', { group_id: props.groupId, hours: hours.value })
    if (id === seq) report.value = data
  } catch {
    if (id === seq) error.value = '无法读取调度记录，请稍后刷新。'
  }
}, { immediate: true })
</script>
