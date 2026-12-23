<template>
  <BaseDialog :show="true" :title="row.name + ' · #' + row.id" width="wide" @close="close">
    <div class="dispatch-panel">
      <div class="dp-bar">
        <span>{{ row.group.name }} · {{ row.providerLabel || row.provider }}</span>
        <span class="dp-push"><i class="dp-dot" :data-state="grade(row, now)"></i>{{ healthReason(row, now) }}</span>
      </div>
      <div class="dp-bar">
        <button v-for="item in tabs" :key="item.id" type="button" class="dp-btn"
          :aria-pressed="section === item.id" @click="section = item.id">{{ item.label }}</button>
      </div>
      <template v-if="section === 'health'">
        <div v-if="row.healthWindows?.length" class="dp-scroll">
          <table class="dp-table">
            <thead><tr><th>统计窗口</th><th>请求</th><th>失败</th><th>成功率</th><th>慢请求</th></tr></thead>
            <tbody><tr v-for="w in row.healthWindows" :key="w.window">
              <td>{{ w.window }}</td><td>{{ w.requests }}</td><td>{{ w.failures }}</td>
              <td>{{ w.requests ? w.successRate + '%' : '—' }}</td><td>{{ w.requests ? w.slowRate + '%' : '—' }}</td>
            </tr></tbody>
          </table>
        </div>
        <div class="dp-bar" v-if="row.dispatchScore && row.healthDataAvailable !== false">
          <strong>综合分 {{ row.dispatchScore.total.toFixed(1) }}</strong>
          <span v-for="(value, key) in row.dispatchScore.components" :key="key" class="dp-tag">{{ scoreLabels[key] || key }} {{ value.toFixed(1) }}</span>
        </div>
        <div v-if="row.errorDetails?.length" class="dp-block">
          <strong>近 30 分钟错误</strong>
          <div class="dp-bar" v-for="(err, i) in row.errorDetails.slice(0, 8)" :key="i">
            <span>{{ err.statusCode || '—' }} · {{ err.errorType }}</span>
            <span class="dp-push">{{ err.count30m }} 次 · {{ time(err.lastSeenAt) }}</span>
          </div>
        </div>
        <details class="dp-block" @toggle="readCache">
          <summary>近 24 小时缓存读写</summary>
          <div v-if="cache" class="dp-bar">
            <span>读取 {{ cache.readTokens24h.toLocaleString() }} Token</span>
            <span>写入 {{ cache.creationTokens24h.toLocaleString() }} Token</span>
            <span>读取占比 {{ cache.hitRate24h == null ? '—' : cache.hitRate24h + '%' }}</span>
          </div>
          <p v-else class="dp-note">{{ cacheHint }}</p>
        </details>
        <div class="dp-block">
          <div class="dp-bar">
            <strong>探测历史</strong>
            <span class="dp-note">{{ row.probeModel || row.model }}</span>
            <button v-if="probeAllowed" class="dp-btn dp-push" type="button" :disabled="busy || dirty" @click="probe">{{ busy ? '检测中…' : '手动探测' }}</button>
          </div>
          <p v-if="!timeline" class="dp-note">{{ timelineHint }}</p>
          <template v-else>
            <div v-if="timeline.usageTimeline?.length" class="dp-bar">
              <span>真实请求</span>
              <div class="dp-track"><i v-for="(point, i) in timeline.usageTimeline" :key="i" :data-state="point.status"
                :title="time(point.checkedAt) + ' · ' + (statusLabels[point.status] || point.status) + ' · ' + ms(point.ttftMs)"></i></div>
            </div>
            <div v-if="timeline.probeTimeline?.length" class="dp-bar">
              <span>主动探测</span>
              <div class="dp-track"><i v-for="(point, i) in timeline.probeTimeline" :key="i" :data-state="point.status"
                :title="time(point.checkedAt) + ' · ' + (statusLabels[point.status] || point.status) + ' · ' + ms(point.pingMs)"></i></div>
            </div>
            <div class="dp-bar" v-for="(log, index) in timeline.probeLogs?.slice(0, 10)" :key="index">
              <span><i class="dp-dot" :data-state="log.status"></i>{{ statusLabels[log.status] || log.status }}</span>
              <span>{{ log.model }}</span><span>{{ ms(log.latencyMs) }}</span><span class="dp-push dp-note">{{ time(log.time) }}</span>
            </div>
            <p v-if="!timeline.probeLogs?.length" class="dp-note">暂无探测明细</p>
          </template>
        </div>
      </template>
      <template v-else>
        <p v-if="!draft" class="dp-note">{{ configHint }}</p>
        <form v-else class="dispatch-panel" @submit.prevent="save">
          <p class="dp-note">账号设置对所有关联分组有效。{{ editable ? '' : writable && draft._can_edit_routing === false ? '外接旧版未配置采购成本，暂不可编辑。' : '当前配置只读。' }}</p>
          <fieldset class="dp-block" :disabled="!editable || busy">
            <div class="dp-bar">
              <label class="dp-toggle"><input type="checkbox" v-model="draft.enabled" /> 参与智能调度</label>
              <label class="dp-toggle"><input type="checkbox" v-model="draft.probe_as_claude_code" /> 使用 Claude Code 探测</label>
            </div>
            <div class="dp-fields">
              <label>手动优先级<input type="number" v-model.number="draft.manual_priority" required /></label>
              <label>并发上限<input type="number" min="0" v-model.number="draft.max_concurrency" required /></label>
              <label>客户端限制<select v-model="draft.client_type">
                <option value="">不限</option><option value="claude_code">仅 Claude Code</option><option value="normal">仅普通客户端</option>
              </select></label>
              <label>探测间隔 (秒)<input type="number" v-model.number="draft.probe_interval_seconds" min="0" placeholder="0 表示继承分组" /></label>
              <label>探测模型<input v-model.trim="draft.probe_model" :placeholder="row.probeModel || '默认模型'" /></label>
            </div>
            <label>探测提示词<textarea v-model="draft.probe_prompt" rows="3" placeholder="使用系统默认" /></label>
          </fieldset>
          <p class="dp-note">填 0 或留空时，使用已启用分组中最短的探测间隔。分组未设置时沿用全局或图片探测间隔。</p>
          <div class="dp-bar" v-if="editable">
            <button type="button" class="dp-btn dp-push" :disabled="!dirty || busy" @click="reset">撤销修改</button>
            <button class="dp-btn dp-primary" :disabled="!dirty || busy">{{ busy ? '处理中…' : '保存账号设置' }}</button>
          </div>
        </form>
      </template>
      <p class="dp-note" role="status" v-if="message">{{ message }}</p>
      <p class="dp-alert" role="alert" v-if="error">{{ error }}</p>
    </div>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { pilotGet, pilotPost, pilotPut } from './api'
import { usePilotAction } from './usePilotAction'
import { type AccountConfig, type Channel, type Timeline, accountKeys, changes, configPatch, grade, healthReason,
  ms, scoreLabels, statusLabels, time } from './DispatchData'

const props = defineProps<{ row: Channel, writable: boolean, probeAllowed: boolean }>()
const emit = defineEmits<{ close: [], saved: [] }>()
const runAction = usePilotAction()
const tabs = [{ id: 'health', label: '健康与探测' }, { id: 'config', label: '账号设置' }]
const section = ref('health')
const timeline = ref<Timeline>()
const timelineHint = ref('')
const cache = ref<{ readTokens24h: number, creationTokens24h: number, hitRate24h?: number }>()
const cacheHint = ref('')
const now = Date.now()
const configHint = ref('')
const error = ref('')
const message = ref('')
const busy = ref(false)
const before = ref<AccountConfig>()
const draft = ref<AccountConfig>()
const path = 'channels/' + encodeURIComponent(props.row.id)
const editable = computed(() => !!(props.writable && before.value?._revision && before.value._can_edit_routing !== false))
const dirty = computed(() => !!(before.value && draft.value && changes(before.value, draft.value, accountKeys).length))
function canLeave() { return !busy.value && (!dirty.value || window.confirm('账号设置尚未保存，确定放弃修改？')) }
defineExpose({ canLeave })
function close() { if (canLeave()) emit('close') }
function reset() {
  draft.value = before.value && { ...before.value }
  error.value = ''
}
let readingConfig = false
async function config() {
  readingConfig = true
  configHint.value = '正在读取账号配置…'
  try {
    const original = await pilotGet<AccountConfig>(path + '/config')
    before.value = { ...original, client_type: original.client_type || '' }
    reset()
    return true
  } catch {
    configHint.value = '无法读取账号配置。'
    return false
  } finally {
    readingConfig = false
  }
}
async function history() {
  timelineHint.value = '正在读取历史…'
  try {
    const data = await pilotGet<{channels: Timeline[]}>('dashboard/groups/' + encodeURIComponent(props.row.group.id) + '/timelines')
    timeline.value = data.channels?.find(c => c.accountId === props.row.id)
    timelineHint.value = '暂无探测明细'
  } catch { timelineHint.value = '探测历史读取失败。' }
}
async function readCache(event: Event) {
  if (!(event.target as HTMLDetailsElement).open || cache.value) return
  cacheHint.value = '正在读取缓存指标…'
  try {
    cache.value = await pilotGet<{ readTokens24h: number, creationTokens24h: number, hitRate24h?: number }>(
      'dashboard/channels/' + encodeURIComponent(props.row.id) + '/cache-metrics', { group_id: props.row.group.id })
  } catch { cacheHint.value = '暂无缓存指标。' }
}
watch(section, current => {
  if (current === 'config' && !draft.value && !readingConfig) void config()
  if (current === 'health' && !timeline.value) void history()
}, { immediate: true })
async function save() {
  if (busy.value || !before.value || !draft.value || !editable.value) return
  const next = { ...draft.value }
  if (String(next.probe_interval_seconds) === '') next.probe_interval_seconds = 0
  const patch = configPatch(before.value, next, accountKeys)
  if (!patch || !window.confirm('确认保存账号设置？所有关联分组将使用新设置。')) return
  error.value = message.value = ''
  busy.value = true
  try {
    await runAction(() => pilotPut(path + '/config', patch))
    draft.value = before.value = undefined
    emit('saved')
    message.value = await config() ? '已保存账号设置' : '已保存，请重新打开详情。'
  } catch (e) {
    if ((e as { code?: string })?.code === 'STEP_UP_CANCELLED') return
    error.value = '保存失败，请核对账号权限和配置版本。'
  } finally { busy.value = false }
}
async function probe() {
  if (!props.probeAllowed || busy.value || dirty.value) return
  if (!window.confirm('手动探测会更新账号健康状态并可能产生费用，确定继续？')) return
  busy.value = true
  message.value = error.value = ''
  try {
    const response = await runAction(() => pilotPost<{success: boolean, latencyMs?: number, errorMessage?: string}>(
      path + '/probe', {}))
    if (!response.success) error.value = response.errorMessage || '检测失败'
    else message.value = '检测成功 · ' + ms(response.latencyMs)
    emit('saved')
    await history()
  } catch (e) {
    if ((e as { code?: string })?.code === 'STEP_UP_CANCELLED') return
    error.value = '本次检测未获得结果，请检查连接。'
  } finally { busy.value = false }
}
</script>
