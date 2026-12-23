<template>
  <section class="ops-workspace task-center" aria-label="后台任务中心">
    <header class="op-bar">
      <strong>后台任务中心</strong>
      <span v-if="data" class="op-meta">{{ data.tasks.length }} 项任务 · {{ running }} 项执行中</span>
      <span class="op-push op-meta">北京时间 · 每 10 秒刷新</span>
      <button class="op-btn" type="button" :disabled="loading" @click="refresh">
        <Icon name="refresh" size="sm" :class="{ 'animate-spin': loading }" />刷新记录
      </button>
    </header>
    <p v-if="readError" role="alert" class="op-warn">
      {{ data ? '刷新失败，当前显示上次记录。请刷新后再操作。' : '无法读取后台任务，请检查连接后刷新。' }}
    </p>
    <p v-else-if="!data" role="status" class="op-state">正在读取任务…</p>
    <template v-if="data">
      <div class="op-box">
        <div class="op-top">
          <b>{{ data.isolated ? '隔离预览' : '当前环境' }}</b>
          <span>{{ data.embedded ? '内置引擎' : '内置引擎未启用' }}</span>
          <span class="op-meta">网关调度{{ active(data.gateway_dispatch) }}</span>
          <span class="op-dot" :class="data.background ? 'op-ok' : 'op-warn'">
            内置后台任务{{ data.background ? '已开启' : '已暂停' }}
          </span>
        </div>
        <p v-if="data.isolated || !data.background || !data.embedded" class="op-notice">
          <template v-if="!data.embedded">当前仅展示可用的计划和历史记录。</template>
          <template v-else-if="data.isolated">隔离预览允许刷新调度快照。保存的配置仅在预览库有效，真实上游调用已暂停。</template>
          <template v-else>任务开关只表示已保存的配置。环境暂停期间，标有“环境暂停”的任务不会自动执行。</template>
        </p>
      </div>

      <p v-if="!data.tasks.length" class="op-state">当前没有可展示的任务。</p>
      <div v-else class="op-box">
        <div class="task-grid task-head op-meta" aria-hidden="true">
          <span>任务与运行状态</span><span>自动执行</span><span>最近一次结果</span><span>操作</span>
        </div>
        <article v-for="task in data.tasks" :key="task.id" :aria-label="task.label" :data-task="task.id">
          <div class="task-grid">
            <div>
              <h3>{{ task.label }}</h3>
              <div class="task-state">
                <b v-if="task.running" class="op-dot op-ok">执行中</b>
                <b v-else-if="!task.available" class="op-dot op-warn">{{ unavailableStatus(task) }}</b>
                <span v-else-if="task.enabled" class="op-dot op-ok">已调度</span>
                <span v-else class="op-dot op-meta">未启用</span>
              </div>
              <small>{{ task.description }}</small>
              <small v-if="task.reason" class="op-warn">{{ task.reason }}</small>
              <RouterLink v-if="task.href && task.id !== 'pelican'" :to="task.href">查看详情 ↗</RouterLink>
              <RouterLink v-else-if="task.id === 'probe' || task.id === 'retention'" to="/admin/upstreams?tab=diagnostics">
                {{ task.id === 'probe' ? '探测参数' : '保留天数' }} ↗
              </RouterLink>
            </div>

            <div class="schedule">
              <div class="op-bar">
                <button v-if="task.can_toggle" type="button" class="task-switch" role="switch"
                  :aria-checked="task.enabled" :aria-label="task.label + '自动执行'"
                  :disabled="locked(task)" @click="configure(task, { enabled: !task.enabled })"><i /></button>
                <span v-if="task.id === 'pelican'">按巡检计划</span>
                <span v-else>{{ readFailed(task) ? '配置未知' : active(task.enabled) }}</span>
              </div>
              <div class="op-bar" v-if="task.id !== 'pelican' && !readFailed(task)">
                <span class="op-meta">{{ cadence(task) }}</span>
                <button v-if="task.can_edit_interval" type="button" class="op-action" :disabled="locked(task)"
                  :aria-label="'修改' + task.label + '间隔'" @click="edit(task)">修改间隔</button>
              </div>
              <small v-if="task.next_at > 0 && task.available && task.enabled">
                {{ task.id === 'probe' ? '下次检查' : '下次执行' }} {{ when(task.next_at, true) }}
              </small>
            </div>

            <div class="latest">
              <strong class="op-meta">最近一次结果</strong>
              <PilotTaskResult v-if="task.last" :result="task.last" />
              <span v-else class="op-meta">暂无执行记录</span>
            </div>

            <div class="actions">
              <RouterLink v-if="task.id === 'pelican'" :to="task.href || '/admin/channels/monitor?tab=quality'" class="op-btn">管理计划 ↗</RouterLink>
              <button v-else-if="task.can_run" type="button" class="op-btn"
                :disabled="!canRun(task)" @click="run(task)">{{ task.running ? '执行中' : '立即执行' }}</button>
              <button type="button" class="op-action" :aria-expanded="expanded[task.id] || false"
                @click="expanded[task.id] = !expanded[task.id]">
                {{ expanded[task.id] ? '收起历史' : '执行历史' }}（{{ task.history?.length ?? 0 }}）
              </button>
            </div>
          </div>

          <form v-if="draft?.id === task.id" class="op-notice op-bar" @submit.prevent="saveInterval(task)">
            <label>执行间隔（分钟）
              <input v-model.number="draft.minutes" required type="number" step="1" :min="task.min_minutes"
                :max="task.max_minutes" :disabled="!!pending[task.id]" />
            </label>
            <span>{{ task.min_minutes }} 至 {{ task.max_minutes }} 分钟</span>
            <button type="submit" class="op-btn" :disabled="!canSave(task)">保存间隔</button>
            <button type="button" class="op-action" :disabled="!!pending[task.id]" @click="draft = undefined">取消</button>
          </form>
          <p v-if="pending[task.id]" class="op-notice" role="status">正在提交…</p>
          <p v-else-if="messages[task.id]" class="op-notice" role="status">{{ messages[task.id] }}</p>
          <section v-if="expanded[task.id]" class="op-notice history" :aria-label="task.label + '执行历史'">
            <strong>执行历史</strong>
            <PilotTaskResult v-for="(record, index) in task.history" :key="record.started_at + '-' + index" :result="record" history />
            <p v-if="!task.history?.length">暂无历史记录</p>
          </section>
        </article>
      </div>
    </template>
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref, shallowRef } from 'vue'
import Icon from '@/components/icons/Icon.vue'
import { pilotGet, pilotPost, type PilotTask, type PilotTaskCenter } from './api'
import { active, when } from './OpsData'
import { opsMessage } from './OpsForm'
import { usePilotAction } from './usePilotAction'
import PilotTaskResult from './PilotTaskResult.vue'
import './OpsPanel.css'

const runAction = usePilotAction()
const data = shallowRef<PilotTaskCenter>()
const loading = ref(false)
const readError = ref(false)
const expanded = reactive<Record<string, boolean>>({})
const pending = reactive<Record<string, boolean>>({})
const messages = reactive<Record<string, string>>({})
const draft = ref<{ id: string; minutes: number | '' }>()
const running = computed(() => data.value?.tasks.filter(task => task.running).length || 0)
let generation = 0
let disposed = false
let timer: ReturnType<typeof setInterval>

async function refresh() {
  if (disposed) return
  const request = ++generation
  loading.value = true
  try {
    const center = await pilotGet<PilotTaskCenter>('tasks')
    if (request !== generation) return
    if (!Array.isArray(center?.tasks)) throw new Error('Invalid task list')
    data.value = center
    readError.value = false
  } catch {
    if (request === generation) readError.value = true
  } finally {
    if (request === generation) loading.value = false
  }
}
function poll() {
  if (!document.hidden && !loading.value) void refresh()
}
onMounted(() => {
  void refresh()
  timer = setInterval(poll, 10000)
  document.addEventListener('visibilitychange', poll)
})
onUnmounted(() => {
  disposed = true
  generation++
  clearInterval(timer)
  document.removeEventListener('visibilitychange', poll)
})

function readFailed(task: PilotTask) {
  return !task.available && task.reason?.includes('读取失败')
}
function unavailableStatus(task: PilotTask) {
  return readFailed(task) ? '状态未知' : '环境暂停'
}
function cadence(task: PilotTask) {
  const seconds = task.interval_seconds || (task.id === 'snapshot' ? 8 : 0)
  if (seconds > 0) return seconds % 60 === 0 ? '每 ' + seconds / 60 + ' 分钟' : '每 ' + seconds + ' 秒'
  return task.interval_minutes > 0 ? '每 ' + task.interval_minutes + ' 分钟' : '未设间隔'
}
function locked(task: PilotTask) {
  return task.running || readError.value || !!pending[task.id]
}
function canRun(task: PilotTask) {
  return task.can_run && !locked(task)
}
function canLeave() {
  return !draft.value || window.confirm('执行间隔尚未保存，确定放弃修改？')
}
defineExpose({ canLeave })
function edit(task: PilotTask) {
  if (draft.value?.id === task.id || !canLeave()) return
  const minutes = task.interval_seconds ? task.interval_seconds / 60 : task.interval_minutes
  draft.value = { id: task.id, minutes: minutes && Number.isInteger(minutes) ? minutes : '' }
}
function canSave(task: PilotTask) {
  const minutes = draft.value?.minutes
  return task.can_edit_interval && !locked(task) && draft.value?.id === task.id &&
    typeof minutes === 'number' && Number.isInteger(minutes) &&
    minutes * 60 !== (task.interval_seconds || task.interval_minutes * 60) &&
    minutes >= task.min_minutes && minutes <= task.max_minutes
}
function saveInterval(task: PilotTask) {
  if (canSave(task)) configure(task, { interval_minutes: Number(draft.value?.minutes) })
}

const risks: Record<string, string> = {
  snapshot: '会重新读取调度数据并更新内存快照。',
  probe: '会调用上游模型并更新健康状态，可能产生费用。',
  balance: '会查询上游余额，可能触发低余额通知。',
  cost: '会查询上游成本，可能生成待确认的报价并发送提醒。',
  video: '会查询视频报价，可能生成待确认的报价并发送提醒。',
  retention: '会永久删除超出保留期的记录，无法撤销。'
}
type Change = { enabled: boolean } | { interval_minutes: number }
function configure(task: PilotTask, change: Change) {
  const toggle = 'enabled' in change
  if (locked(task) || !(toggle ? task.can_toggle : task.can_edit_interval)) return
  const action = toggle ? (change.enabled ? '开启自动执行' : '关闭自动执行') : '将执行间隔改为 ' + change.interval_minutes + ' 分钟'
  const risk = risks[task.id]
  const warning = (toggle ? change.enabled : task.enabled) ? risk : ''
  const effect = warning && !task.available ? '当前只保存设置。环境恢复后，' : ''
  if (window.confirm('「' + task.label + '」确认' + action + '？' + effect + (warning || ''))) {
    void submit(task, { action: 'configure', ...change })
  }
}
function run(task: PilotTask) {
  if (!canRun(task) || !window.confirm('确认立即执行「' + task.label + '」？' + (risks[task.id] || task.description))) return
  void submit(task, { action: 'run' })
}
async function submit(task: PilotTask, body: { action: 'run' } | ({ action: 'configure' } & Change)) {
  const id = task.id
  pending[id] = true
  messages[id] = ''
  try {
    await runAction(() => pilotPost('tasks/' + encodeURIComponent(id), { ...body, confirm: true }))
    if ('interval_minutes' in body && draft.value?.id === id) draft.value = undefined
    messages[id] = body.action === 'run' ? '执行请求已提交，请查看运行状态和最新记录。' : '任务设置已保存。'
  } catch (err) {
    messages[id] = (err as { status?: number })?.status === 409 ? '任务状态已变更，请核对最新记录。' : opsMessage(err)
  } finally {
    await refresh()
    pending[id] = false
  }
}
</script>

<style scoped>
.task-grid { display:grid; grid-template-columns:minmax(0,1.2fr) minmax(166px,.9fr) minmax(0,1.55fr) 96px; gap:14px; padding:16px; overflow-wrap:anywhere }
.task-head { background:var(--adm-raised); padding-block:9px }
article { border-top:1px solid var(--adm-line) }
.task-grid > div { min-width:0 }
.task-grid h3 { display:inline; font-size:14px; margin-right:10px }
.task-state { display:inline-block; font-size:12px }
.schedule, .actions { display:flex; flex-direction:column; gap:5px; align-items:flex-start }
.task-switch { width:32px; padding:3px; border-radius:12px; background:var(--adm-muted); transition:background .16s }
.task-switch[aria-checked=true] { background:var(--adm-accent) }
.task-switch i { display:block; background:white; width:14px; height:14px; border-radius:50%; transition:transform .16s }
.task-switch[aria-checked=true] i { transform:translateX(12px) }
.task-center .actions a { color:var(--adm-accent) }
.latest > strong { display:none }
.task-center form input { width:105px }
.task-center .history { max-height:340px; overflow:auto; color:var(--adm-text) }
.history > div { padding-block:10px }
.history > div + div { border-top:1px solid var(--adm-line) }
@media(max-width:1080px) {
  .task-head { display:none }
  .task-grid { grid-template-columns:minmax(0,1fr) minmax(0,1fr) }
  .latest > strong { display:block; margin-bottom:4px }
  .actions { align-self:center; flex-flow:row wrap; align-items:center; gap:10px }
}
@media(max-width:650px) {
  .task-grid { grid-template-columns:minmax(0,1fr); padding:14px 12px; gap:12px }
  .task-center .op-push { margin-left:0 }
  .task-center header .op-meta.op-push { order:1; width:100% }
  .task-center header .op-btn { margin-left:auto }
  .task-center .op-btn { min-height:36px }
  .schedule { flex-flow:row wrap; align-items:center; column-gap:12px }
  .schedule small { width:100% }
  .actions { justify-content:space-between }
}
</style>
