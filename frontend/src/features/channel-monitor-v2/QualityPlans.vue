<template>
  <section class="plans" aria-label="模型巡检">
    <header>
      <div>
        <h2><Icon name="beaker" size="md" />鹈鹕骑车 <span>SVG 动画巡检</span></h2>
        <p>生成 SVG 动画，可选用视觉模型评审实际画面。结果仅供排查，不参与账号调度。</p>
      </div>
      <div class="actions">
        <RouterLink to="/admin/upstreams?tab=tasks">后台任务中心</RouterLink>
        <RouterLink to="/monitor?source=live">用户端效果 <Icon name="arrowRight" size="xs" /></RouterLink>
        <button class="btn btn-secondary" type="button" :disabled="busy || loading" aria-label="刷新巡检计划" @click="refresh(); loadGroups()">
          <Icon name="refresh" size="sm" :class="{ 'motion-safe:animate-spin':loading }" />
        </button>
        <button class="btn btn-primary" type="button" :disabled="busy || loading || !!error" @click="edit(null)">
          <Icon name="plus" size="sm" />新建计划
        </button>
      </div>
    </header>

    <section v-if="!error && (plans.length || !loading)" class="participation" aria-label="参与巡检的分组">
      <div class="group-heading">
        <strong>参与巡检的分组</strong>
        <span>已选 {{ groups.filter(g => g.participating).length }} / {{ groups.length }}</span>
        <p>勾选控制被测分组，评审密钥可独立选择。取消勾选会停止本人在该组的定时和手动检测，保留配置与历史。</p>
      </div>
      <div v-if="groups.length" class="group-options">
        <label v-for="group in groups" :key="group.id" :class="{ checked:group.participating }">
          <input type="checkbox" :checked="group.participating" :disabled="busy || loading || !!confirmation"
                 :aria-label="group.name + ' #' + group.id + ' 参与巡检'" @change="changeParticipation(group, $event)" />
          <span>{{ group.name }}</span>
          <small>#{{ group.id }} · {{ group.plans.length ? group.plans.length + ' 项' : '未配置' }}</small>
        </label>
      </div>
      <p v-else>新建计划时可以勾选分组，未勾选的分组不会发起检测。</p>
    </section>

    <section class="list">
      <p v-if="error" role="alert">{{ error }} <button class="link" type="button" @click="refresh()">重试</button></p>
      <p v-else-if="!plans.length && loading" class="empty" role="status">读取巡检计划…</p>
      <div v-else-if="!plans.length" class="empty">
        <strong>还没有巡检计划</strong>
        <p>选择监控分组、计费密钥、模型和间隔。默认关闭定时检测与用户端展示。</p>
        <p>勾选参与巡检后，可先手动检测一次。每次调用会消耗所选密钥的余额或订阅额度。</p>
      </div>
      <template v-else>
        <div class="tools">
          <strong>{{ plans.length }} 项计划</strong>
          <span>{{ plans.filter(p => p.participating && p.enabled).length }} 项已开启定时检测</span>
          <span>{{ plans.filter(p => p.published).length }} 项对用户展示</span>
          <input v-model.trim="search" type="search" class="input" placeholder="搜索分组或模型" aria-label="搜索分组或模型" />
        </div>
        <p v-if="!filtered.length" class="empty">未找到符合条件的计划</p>
        <article v-for="row in filtered" :key="row.id" :aria-label="row.group_name + ' ' + row.model">
          <div class="name">
            <strong>{{ row.model }}</strong><span>{{ row.group_name }} · #{{ row.group_id }}</span>
            <span v-if="row.can_edit">{{ row.judge_model ? '评审 · ' + row.judge_model : '仅生成作品' }}</span>
          </div>
          <div class="timeline">
            <QualityGallery v-if="row.history?.length" :result="row" admin>
              <template #reading="{ view }"><QualityReading :result="row" :on-inspect="view" /></template>
            </QualityGallery>
            <QualityReading v-else :result="row" />
          </div>
          <div class="schedule">
            <template v-if="!row.participating">
              <strong>分组未参加巡检</strong>
              <span v-if="row.running">等待已发出的请求结束</span>
              <span v-else-if="row.enabled">已保留每 {{ cadence(row.interval_minutes) }} 的设置</span>
            </template>
            <template v-else>
              <b v-if="row.running">检测中…</b>
              <b v-else-if="row.enabled">每 {{ cadence(row.interval_minutes) }}</b>
              <span v-else>定时已关闭</span>
              <span v-if="row.enabled && row.next_run_at">下次 {{ checkTime(row.next_run_at) }}</span>
            </template>
            <span>{{ row.published ? '已允许展示' : '仅管理员' }}</span>
          </div>
          <div class="actions">
            <template v-if="row.can_edit">
              <button class="link run" :disabled="busy || row.running || !row.participating"
                      :title="row.participating ? undefined : '请先勾选该分组参与巡检'" @click="ask('run', row)">立即检测</button>
              <button class="link" :disabled="busy || row.running" @click="edit(row)">编辑</button>
              <button v-if="row.participating" class="link" :disabled="busy || row.running" @click="toggle(row)">{{ row.enabled ? '暂停' : '启用' }}</button>
            </template>
            <span v-else>仅创建人可编辑</span>
            <button class="link delete" :disabled="busy || row.running" @click="ask('delete', row)">删除</button>
          </div>
          <small v-if="row.last_error" class="problem">{{ row.last_error }}</small>
        </article>
      </template>
    </section>
    <section class="guide">
      <div><strong>如何评分</strong><p>编辑计划开启视觉评审后，评审模型查看动画首帧和六帧拼图，检查鹈鹕、自行车、骑行动作与连贯性。已有计划默认仅生成作品。</p></div>
      <div><strong>何时提示下降</strong><p>同一评审配置下，前 3 次有效结果建立基线，随后取此前最多 7 次参考分数的中位数。低于基线至少 15 分时冻结基线，连续两轮才提示下降。</p></div>
      <div><strong>如何查看</strong><p>点击趋势柱查看最近 12 次作品和评分依据。旧版结构分与新评分分开统计。单项巡检无法判定模型身份或通用能力。</p></div>
    </section>

    <QualityPlanForm v-if="editing" :plan="selected" :plans="plans" :initial-group="initialGroup" @close="editing = false" @saved="saved" />
    <ConfirmDialog v-if="confirmation" :show="true" :title="confirmation.title" :message="confirmation.body"
                   :danger="confirmation.kind === 'delete'" :confirm-text="confirmation.button"
                   @cancel="confirmation = null" @confirm="confirm">
      <ul v-if="confirmation.kind === 'join'" class="resume-list">
        <li v-for="plan in confirmation.resume" :key="plan.id">
          <strong>{{ plan.model }}</strong>
          <span>每 {{ cadence(plan.interval_minutes) }} · {{ plan.judge_model ? '评审 ' + plan.judge_model : '仅生成' }}</span>
        </li>
      </ul>
    </ConfirmDialog>
  </section>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, shallowRef } from 'vue'
import { deleteQualityPlan, listQualityPlans, runQualityPlan, saveQualityPlan, setQualityParticipation, type QualityPlan } from '@/api/monitorQuality'
import Icon from '@/components/icons/Icon.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import { extractApiErrorMessage } from '@/utils/apiError'
import { useAppStore } from '@/stores/app'
import { getAvailable } from '@/api/groups'
import { getConfig } from '@/api/channelMonitorV2'
import QualityReading from './QualityReading.vue'
import QualityGallery from './QualityGallery.vue'
import QualityPlanForm from './QualityPlanForm.vue'
import { cadence, checkTime, generateCost, usageNote, visionCost } from './qualityFormat'

const app = useAppStore()
const plans = shallowRef<QualityPlan[]>([])
const loading = ref(true)
const error = ref('')
const busy = ref(false)
const search = ref('')
const editing = ref(false)
const selected = shallowRef<QualityPlan | null>(null)
const initialGroup = shallowRef<{ id:number; name:string } | null>(null)
const choices = shallowRef<{ id:number; name:string }[]>([])
type Action = 'enable' | 'delete' | 'run'
type ParticipationGroup = { id:number; name:string; participating:boolean; plans:QualityPlan[] }
type Confirmation = { title:string; body:string; button:string } & (
  { kind:Action; row:QualityPlan } | { kind:'join'; group:ParticipationGroup; resume:QualityPlan[] }
)
const confirmation = shallowRef<Confirmation | null>(null)
const groups = computed(() => {
  const own = new Map<number, ParticipationGroup>()
  for (const row of plans.value) {
    if (!row.can_edit) continue
    const group = own.get(row.group_id)
    if (group) group.plans.push(row)
    else own.set(row.group_id, { id:row.group_id, name:row.group_name, participating:!!row.participating, plans:[row] })
  }
  for (const group of choices.value) {
    if (!own.has(group.id)) own.set(group.id, { ...group, participating:false, plans:[] })
  }
  return Array.from(own.values())
})
const filtered = computed(() => plans.value.filter(row =>
  (row.group_name + ' ' + row.model).toLowerCase().includes(search.value.toLowerCase())
))

let request: AbortController | undefined
let timer: number | undefined
let closed = false

async function refresh() {
  if (closed) return
  request?.abort()
  window.clearTimeout(timer)
  const controller = new AbortController()
  request = controller
  loading.value = true
  try {
    const rows = await listQualityPlans(controller.signal)
    if (controller.signal.aborted) return
    plans.value = rows
    error.value = ''
    if (rows.some(r => r.running || (r.enabled && r.participating))) {
      timer = window.setTimeout(() => void refresh(), rows.some(r => r.running) ? 4000 : 60000)
    }
  } catch (err) {
    if (!controller.signal.aborted) error.value = extractApiErrorMessage(err, '巡检计划加载失败。')
  } finally {
    if (!controller.signal.aborted) loading.value = false
  }
}

async function loadGroups() {
  try {
    const [available, config] = await Promise.all([getAvailable(), getConfig()])
    if (closed) return
    const platforms = new Set(config.platforms?.filter(p => p.enabled).map(p => p.platform.toLowerCase()))
    choices.value = config.enabled ? available.filter(g => g.status === 'active' && platforms.has(g.platform.toLowerCase())
      && (!config.group_ids?.length || config.group_ids.includes(g.id))).map(({ id, name }) => ({ id, name })) : []
  } catch {
    // Existing plans must still be stoppable when group discovery is unavailable.
    choices.value = []
  }
}

function edit(row: QualityPlan | null, group: ParticipationGroup | null = null) {
  initialGroup.value = group ? { id:group.id, name:group.name } : null
  selected.value = row
  editing.value = true
}
function saved() {
  editing.value = false
  app.showSuccess('巡检计划已保存')
  void refresh()
}

function changeParticipation(group: ParticipationGroup, event: Event) {
  const checkbox = event.currentTarget as HTMLInputElement
  const participate = checkbox.checked
  // Reflect the server's decision only after confirmation and a successful refresh.
  checkbox.checked = group.participating
  if (busy.value || loading.value || confirmation.value || group.participating === participate) return
  if (participate && !group.plans.length) {
    edit(null, group)
    return
  }
  const resume = group.plans.filter(p => p.enabled)
  if (participate && resume.length) {
    confirmation.value = {
      kind:'join', group, resume, title:'确认启用分组巡检',
      body:'勾选「' + group.name + ' #' + group.id + '」后，以下 ' + resume.length + ' 项计划将恢复定时检测。' +
        (resume.some(p => p.judge_model) ? '每项每轮生成 1 次。启用视觉评审的计划另评审 1 次，低分时最多追加 2 次复评。' : generateCost) + usageNote,
      button:'确认费用并参加',
    }
    return
  }
  void mutate(() => setQualityParticipation(group.id, participate, false), participate ? '该分组已参加巡检' : '该分组已退出巡检')
}

function ask(kind: Action, row: QualityPlan) {
  if (kind !== 'delete' && !row.participating) return
  const target = '「' + row.group_name + ' / ' + row.model + '」'
  if (kind === 'delete') {
    confirmation.value = { kind, row, title:'删除巡检计划', body:'确认删除' + target + '的巡检计划？检测将停止，此操作无法撤回。', button:'删除计划' }
  } else {
    const frequency = kind === 'run' ? '立即检测一轮' : '每 ' + cadence(row.interval_minutes) + ' 检测一轮'
    const cost = row.judge_model ? '评审模型为「' + row.judge_model + '」。' + visionCost : generateCost
    confirmation.value = {
      kind, row, title:kind === 'run' ? '立即检测' : '启用定时检测',
      body:target + '将' + frequency + '。' + cost + usageNote,
      button:kind === 'run' ? '确认并检测' : '确认并启用',
    }
  }
}
function toggle(row: QualityPlan) {
  if (!row.participating) return
  if (row.enabled) void mutate(() => saveQualityPlan(row.id, { ...row, enabled:false }, false), '定时检测已暂停')
  else ask('enable', row)
}
function sameBilling(a: QualityPlan, b: QualityPlan) {
  return a.id === b.id && a.group_id === b.group_id && a.api_key_id === b.api_key_id &&
    a.model === b.model && a.interval_minutes === b.interval_minutes &&
    a.judge_key_id === b.judge_key_id && a.judge_model === b.judge_model
}
function confirm() {
  const entry = confirmation.value
  if (!entry) return
  confirmation.value = null
  if (entry.kind === 'join') {
    const current = groups.value.find(g => g.id === entry.group.id)
    const enabled = current?.plans.filter(p => p.enabled) ?? []
    if (!current || current.participating || entry.resume.length !== enabled.length ||
      entry.resume.some(p => !enabled.some(r => sameBilling(p, r)))) {
      app.showError('该分组的计划已变化，请核对后重新勾选。')
      return
    }
    void mutate(() => setQualityParticipation(entry.group.id, true, true), '该分组已参加巡检并启用定时检测')
    return
  }
  const { kind, row } = entry
  if (kind !== 'delete' && !plans.value.some(p => sameBilling(p, row) && p.participating && p.can_edit && !p.running)) {
    app.showError('巡检配置或状态已变更，请重新确认。')
    return
  }
  if (kind === 'run') void mutate(() => runQualityPlan(row.id, true), '已提交巡检，等待结果')
  if (kind === 'enable') void mutate(() => saveQualityPlan(row.id, { ...row, enabled:true }, true), '已启用定时检测')
  if (kind === 'delete') void mutate(() => deleteQualityPlan(row.id), '巡检计划已删除')
}
async function mutate(write: () => Promise<void>, success: string) {
  if (busy.value) return
  busy.value = true
  request?.abort()
  window.clearTimeout(timer)
  try {
    await write()
    app.showSuccess(success)
  } catch (err) {
    app.showError(extractApiErrorMessage(err, '操作失败，请核对巡检计划。'))
  } finally {
    await refresh()
    busy.value = false
  }
}
onMounted(() => {
  void refresh()
  void loadGroups()
})
onBeforeUnmount(() => {
  closed = true
  request?.abort()
  window.clearTimeout(timer)
})
</script>

<style scoped>
.plans { color:var(--adm-text); display:grid; gap:16px; grid-template-columns:minmax(0,1fr); font-size:13px }
header,.tools,.actions,h2,.actions a { display:flex; align-items:center; flex-wrap:wrap; gap:10px }
header { justify-content:space-between }
h2 { font-size:17px; font-weight:600; margin-bottom:4px }
h2 svg,.actions a,.link, .schedule b { color:var(--adm-accent) }
h2 span, p, small, .schedule span,.name span,.tools span, .actions span { font-weight:400; font-size:12px; color:var(--adm-muted) }
.actions a,.link { font-size:12px; line-height:2; gap:5px }
.actions a:hover,.link:hover { text-decoration:underline }
.link:disabled { cursor:not-allowed; opacity:.54 }
.link.delete,.problem,[role=alert] { color:#c1394e }
.dark :is(.link.delete,.problem,[role=alert]) { color:#ff8798 }
.participation,.list { background:var(--adm-surface); border:1px solid var(--adm-line); border-radius:12px }
.participation { display:grid; gap:10px; padding:14px 16px }
.group-heading,.group-options,.group-options label,.resume-list li { display:flex; align-items:center; gap:8px; flex-wrap:wrap }
.group-heading span { color:var(--adm-accent); font-size:12px }
.group-options label { max-width:100%; padding:6px 10px; border-radius:8px; border:1px solid var(--adm-line); cursor:pointer; gap:6px }
.group-options label.checked { background:var(--adm-selected); color:var(--adm-accent) }
.group-options input { flex:none; accent-color:var(--adm-action); cursor:pointer }
.group-options input:disabled { cursor:wait }
.group-options span,.resume-list strong { overflow-wrap:anywhere }
.resume-list { font-size:13px; max-height:36vh; overflow-y:auto; overflow-wrap:anywhere }
.resume-list li { justify-content:space-between; padding:7px 0; border-top:1px solid var(--adm-line) }
.list > p,.tools,article { padding:14px 16px }
.empty { padding:44px 14px; display:grid; justify-items:center; gap:6px; text-align:center }
.empty strong { margin-bottom:4px; font-size:15px; font-weight:600 }
.tools input { width:224px; margin-left:auto; font-size:12px }
article { display:grid; gap:10px 16px; align-items:center; grid-template-columns:minmax(130px,1fr) minmax(530px,1.95fr) minmax(116px,.55fr) minmax(150px,190px); border-top:1px solid var(--adm-line) }
.name,.schedule { display:grid; gap:3px; overflow-wrap:anywhere; min-width:0 }
.name strong,.schedule b,.guide strong { font-weight:550 }
article .actions { justify-content:end }
.timeline { display:flex; gap:10px; align-items:center; min-width:0 }
.timeline .reading { flex:auto }
.problem { grid-column:1/-1; overflow-wrap:anywhere }
.guide { display:grid; grid-template-columns:repeat(3,minmax(0,1fr)); gap:16px }
.guide p { margin-top:4px; line-height:1.7 }
@media(max-width:1380px) {
  article { grid-template-columns:1fr 1fr }
  .timeline { grid-column:1/-1; grid-row:2 }
  .schedule { grid-column:2; grid-row:1; justify-items:end }
  article .actions { grid-column:1/-1; justify-content:start }
}
@media(max-width:700px) {
  .timeline { flex-direction:column; align-items:start }
  .timeline .reading { width:100% }
  .guide { grid-template-columns:1fr }
  .tools input { width:100% }
  .empty { padding:22px 10px }
}
</style>
