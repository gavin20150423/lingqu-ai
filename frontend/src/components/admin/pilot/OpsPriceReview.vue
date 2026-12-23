<template>
  <section class="op-box review-box">
    <div class="op-top">
      <h3>采购成本审核</h3>
      <button class="review-tab" :aria-pressed="!history" @click="history = false">待确认 {{ pending.length }}</button>
      <button class="review-tab" :aria-pressed="history" @click="history = true">已处理 {{ closed.length }}</button>
      <span class="op-push" />
      <button v-if="isolated" class="op-btn" :disabled="busy || !available.length" @click="example">试用示例</button>
      <button class="op-btn" :disabled="busy || !available.length" @click="toggle('quote')">录入报价</button>
      <button class="op-btn" :disabled="busy || !view" @click="toggle('settings')">检查设置</button>
      <template v-if="probeAllowed && !isolated">
        <select v-if="!video" v-model="balanceID" class="review-scope" aria-label="检查范围" :disabled="busy">
          <option :value="0">全部上游</option>
          <option v-for="row in suppliers" :key="row.id" :value="row.id">{{ row.name }} · #{{ row.id }}</option>
        </select>
        <button class="op-btn accent" :disabled="busy || !view || (!!balanceID && !selected)" @click="scan">{{ balanceID ? '检查此上游' : '检查上游报价' }}</button>
      </template>
    </div>
    <div v-if="view" class="op-bar review-meta">
      <span>检查周期 <b>{{ mins(view.settings.interval_minutes) }}</b></span>
      <span>变动提醒 <b>{{ !view.settings.alert_enabled ? '关闭' : view.settings.alert_threshold_percent ? '≥ ' + view.settings.alert_threshold_percent + '%' : '全部变动' }}</b></span>
      <span v-if="view.inherited" class="op-meta">沿用原设置</span>
      <span v-if="isolated" class="op-warn">预览库 · 对外检查与通知已停用</span>
      <span v-if="view.checked" class="op-meta op-push">{{ when(view.checked) }} · {{ view.balance_account_id ? '上游 #' + view.balance_account_id : '全部上游' }} · 检查 {{ view.observed }} 项 <span v-if="view.failures" class="op-warn"> · {{ view.failures }} 项失败</span></span>
      <span v-if="supplierFailed" class="op-warn">上游列表读取失败，暂时只能检查全部上游。</span>
    </div>
    <form v-if="panel === 'quote'" class="review-edit" @submit.prevent="propose">
      <label class="target">选择{{ video ? '账号与规格' : '账号' }}
        <select v-model="targetID" :disabled="busy" required @change="draftCost = ''">
          <option v-for="row in available" :key="row.id" :value="row.id">{{ label(row) }}</option>
        </select>
      </label>
      <label>现有{{ video ? '采购单价' : '调度成本系数' }}<strong>{{ value(target?.cost) }}</strong></label>
      <label>{{ video ? '采购单价' : '调度成本系数' }}{{ unit(target) }}
        <input v-model.number="draftCost" required type="number" step="0.00000001" min="0.00000001" max="9999999999" placeholder="正数，最多 8 位小数" :disabled="busy" />
      </label>
      <button class="op-btn accent" :disabled="busy || !validQuote">提交待确认</button>
      <button class="op-action" type="button" :disabled="busy" @click="panel = ''">取消</button>
    </form>
    <form v-if="panel === 'settings'" class="review-edit" @submit.prevent="saveSettings(false)">
      <label>检查间隔（分钟，0 为关闭）
        <input v-model.number="settings.interval_minutes" type="number" min="0" max="10080" step="1" required :disabled="busy" />
      </label>
      <label class="toggle"><input v-model="settings.alert_enabled" type="checkbox" :disabled="busy" />变动提醒</label>
      <label v-if="settings.alert_enabled">提醒阈值（%，0 为全部）
        <input v-model.number="settings.alert_threshold_percent" type="number" min="0" max="1000" step="1" required :disabled="busy" />
      </label>
      <button class="op-btn accent" :disabled="busy">保存设置</button>
      <button v-if="!view?.inherited" type="button" class="op-action" :disabled="busy" @click="saveSettings(true)">恢复原设置</button>
      <button type="button" class="op-action" :disabled="busy" @click="panel = ''">取消</button>
      <span class="op-meta wide">仅配置内置检查任务。自动检查只会生成待确认报价，不会直接改价。任务运行需服务端启用后台任务及外部访问。</span>
    </form>
    <p v-if="message || error" class="op-notice" :class="error ? 'op-bad' : 'op-ok'" role="status">{{ error || message }}</p>
    <div v-if="rows.length" class="op-table">
      <table>
        <thead><tr><th>变更对象</th><th>来源</th><th>原成本</th><th>新成本</th><th>变动</th><th>提交时间</th><th>{{ history ? '处理结果' : '操作' }}</th></tr></thead>
        <tbody>
          <tr v-for="item in rows" :key="item.id">
            <td><b>{{ item.target.name }}</b> #{{ item.target.account_id }}<small v-if="item.target.model">{{ item.target.model }} · {{ item.target.resolution }}{{ unit(item.target) }}</small></td>
            <td>{{ item.source === 'upstream' ? '上游报价' : item.source === 'example' ? '本地示例' : '手工录入' }}
              <small v-if="item.balance_id">上游 #{{ item.balance_id }} · {{ num(item.multiplier, 8) }} × {{ num(item.recharge, 8) }}</small>
              <small v-else-if="item.created_by">管理员 #{{ item.created_by }}</small></td>
            <td>{{ value(item.target.cost) }}</td><td><b>{{ value(item.after) }}</b> {{ item.currency }}</td>
            <td :class="item.after > (item.target.cost ?? 0) ? 'op-warn' : 'op-ok'">{{ delta(item) }}</td>
            <td>{{ when(item.created) }}</td>
            <td v-if="history">{{ states[item.status] }}<small>{{ when(item.decided) }} {{ item.decided_by ? ' · #' + item.decided_by : '' }}</small></td>
            <td v-else>
              <button v-if="validTargets.has(item.target.id)" type="button" class="op-btn accent" :disabled="busy" @click="decide(item, true)">确认应用</button>
              <span v-else class="op-warn">配置已变或已锁定</span>
              <button type="button" class="op-action reject" :disabled="busy" @click="decide(item, false)">拒绝</button>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
    <p v-else-if="!error" class="review-empty op-meta">
      {{ busy ? '读取中…' : history ? '暂无已处理报价' : !available.length ? (video ? '暂未配置可审核的视频规格' : '当前没有可修改成本的账号') : '暂无待确认变动' }}
    </p>
    <p class="op-notice">{{ video ? '只调整对应渠道与规格的采购成本，保留统一售价、模型映射及其他规格。人民币与美元按 1∶1 录入。' : '审核通过后调整账号成本系数，可能影响调度排序和动态分组。用户售价、分组倍率和历史账单保持不变。' }}</p>
  </section>
</template>

<script setup lang="ts">
import { computed, onUnmounted, ref, shallowRef } from 'vue'
import { pilotGet, pilotPost } from './api'
import { mins, num, useOpsQuery, when, type OpsBalances } from './OpsData'
import { usePilotAction } from './usePilotAction'

type Target = {
  id: string; name: string; account_id: string; cost: number | null; locked?: boolean
  model?: string; resolution?: string; unit: string
}
type Proposal = {
  id: string; target: Target; after: number; source: string; status: string; created: number; created_by?: number
  decided?: number; decided_by?: number; balance_id?: number; recharge?: number; multiplier?: number; currency?: string
}
type Settings = { interval_minutes: number; alert_enabled: boolean; alert_threshold_percent: number }
type Review = { targets: Target[]; items: Proposal[]; settings: Settings; inherited: boolean; checked: number; observed: number; failures: number; balance_account_id?: number }
type ScanSummary = { observed?: number; failures?: number; added?: number }
const props = defineProps<{ kind: string; isolated?: boolean; probeAllowed?: boolean }>()
const emit = defineEmits<{ changed: [] }>()
const runAction = usePilotAction()
const view = shallowRef<Review>()
const panel = ref('')
const busy = ref(false)
const history = ref(false)
const error = ref('')
const message = ref('')
const states: Record<string,string> = { approved: '已应用', rejected: '已拒绝', superseded: '已替代' }
const settings = ref<Settings>({ interval_minutes: 0, alert_enabled: false, alert_threshold_percent: 20 })
const targetID = ref('')
const draftCost = ref<number | string>('')
const video = computed(() => props.kind === 'video')
const balanceID = ref(0)
const { data: balances, read: loadSuppliers, failed: supplierFailed } = useOpsQuery<OpsBalances>('channel-balances/overview')
const suppliers = computed(() => (balances.value?.items ?? []).filter(row => row.enabled && row.cost_sync_enabled))
const selected = computed(() => suppliers.value.find(row => row.id === balanceID.value))
if (!video.value && props.probeAllowed && !props.isolated) void loadSuppliers()
const pending = computed(() => (view.value?.items ?? []).filter(row => row.status === 'pending'))
const closed = computed(() => (view.value?.items ?? []).filter(row => row.status !== 'pending').sort((a,b) => (b.decided || 0) - (a.decided || 0)))
const rows = computed(() => history.value ? closed.value : pending.value)
const available = computed(() => (view.value?.targets ?? []).filter(row => !row.locked))
const validTargets = computed(() => new Set(available.value.map(t => t.id)))
const target = computed(() => available.value.find(row => row.id === targetID.value))
const validQuote = computed(() => target.value && Number(draftCost.value) > 0 && target.value.cost !== draftCost.value)
function value(n?: number | null) { return n == null ? '未设置' : num(n, 8) }
function unit(t?: Target) { return video.value ? (t?.unit === 'per_request' ? ' / 次' : ' / 秒') : '' }
function label(t: Target) { return t.name + ' #' + t.account_id + (t.model ? ' · ' + t.model + ' · ' + t.resolution + unit(t) : '') }
function delta(q: Proposal) {
  if (!q.target.cost) return '新增'
  const v = (q.after / q.target.cost - 1) * 100
  return (v > 0 ? '+' : '') + num(v, 2) + '%'
}
let alive = true
onUnmounted(() => { alive = false })
async function read() {
  const next = await pilotGet<Review>('price-review', { kind: props.kind })
  if (!next?.settings || !Array.isArray(next.targets) || !Array.isArray(next.items)) throw new Error('invalid response')
  if (alive) view.value = next
}
async function initialize() {
  busy.value = true
  try { await read() }
  catch { error.value = '无法读取审核列表。请核对内置服务版本和权限。' }
  finally { busy.value = false }
}
void initialize()
function toggle(next: string) {
  panel.value = panel.value === next ? '' : next
  error.value = message.value = ''
  if (next === 'settings' && view.value) settings.value = { ...view.value.settings }
  if (next === 'quote') {
    targetID.value = available.value[0]?.id || ''
    draftCost.value = ''
  }
}
async function submit(payload: { action: string; [key: string]: unknown }, confirmation: string, result: string) {
  if (busy.value || !window.confirm(confirmation)) return
  busy.value = true
  message.value = error.value = ''
  try {
    const request = { ...payload, kind: props.kind }
    const summary = await runAction(() => pilotPost<ScanSummary>('price-review', request))
    if (!alive) return
    panel.value = ''
    if (payload.action === 'scan') {
      history.value = false
      if (summary?.observed === 0) {
        result = '没有可检查的报价，请核对上游是否启用、参与成本核对并已绑定账号。'
      } else if (summary?.observed != null) {
        result = '已检查 ' + summary.observed + ' 项，失败 ' + (summary.failures ?? 0) + ' 项，新增 ' + (summary.added ?? 0) + ' 条待确认报价。'
      }
    }
    message.value = result
    emit('changed')
    try { await read() }
    catch { view.value = undefined; error.value = result + '，列表更新失败，请刷新核对。' }
  } catch (e) {
    const failure = e as { status?: number; code?: string }
    if (failure?.code === 'STEP_UP_CANCELLED') return
    if (failure?.status === 409) {
      error.value = payload.action === 'scan' ? '报价检查正在执行，可在后台任务中查看进度。' : '存在相同候选、成本锁定或配置已更新。请重新核对。'
      panel.value = ''
      try { await read() } catch { view.value = undefined }
    } else {
      error.value = '操作未获得确认，请先刷新核对。'
    }
  } finally { busy.value = false }
}
async function quote(t: Target, after: number, demo: boolean) {
  history.value = false
  await submit({ action: 'propose', target: t.id, after, example: demo },
    (demo ? '在隔离预览中生成示例报价？' : '提交报价等待审核？') + '\n' + label(t) + ' · ' + value(t.cost) + ' → ' + value(after) + '\n已有的待确认报价会被新报价替代。', '报价已提交，审批后才会生效。')
}
function propose() {
  if (validQuote.value && target.value) void quote(target.value, Number(draftCost.value), false)
}
function example() {
  const t = available.value.find(row => (video.value ? row.model === 'local-demo-video' : row.account_id === '9')) ?? available.value[0]
  if (t && props.isolated) void quote(t, Number(((t.cost || (video.value ? 0.05 : 1)) * 1.1).toFixed(8)), true)
}
function scan() {
  if (!props.probeAllowed || props.isolated || (balanceID.value && !selected.value)) return
  const scope = selected.value
  const prompt = scope ? '仅检查 ' + scope.name + '（#' + scope.id + '）的报价？' : '确认检查全部已启用的上游报价？'
  void submit({ action: 'scan', ...(scope ? { balance_account_id: scope.id } : {}) }, prompt + '检查可能触发变动通知，审核通过后才会改价。', '检查完成，请核对待确认报价和检查结果。')
}
function saveSettings(reset: boolean) {
  const next = reset ? null : { ...settings.value }
  void submit({ action: 'settings', settings: next }, reset ? '恢复继承原任务的检查设置？' : '保存内置检查设置？不会修改原服务的检查周期。', '已保存检查设置。')
}
function decide(item: Proposal, approve: boolean) {
  const note = video.value ? '只写入此规格的采购单价，保留统一售价。' : '将调整调度成本及相应动态分组，保留现有用户计费规则。'
  void submit({ action: approve ? 'approve' : 'reject', id: item.id },
    (approve ? '确认应用新成本？' : '拒绝此报价？') + '\n' + label(item.target) + ' · ' + value(item.target.cost) + ' → ' + value(item.after) + (approve ? '\n' + note : ''),
    approve ? '已应用新成本。' : '已拒绝此报价。')
}
</script>

<style scoped>
.review-box { min-width:0 }
.ops-workspace .review-scope { max-width:min(240px,100%); text-overflow:ellipsis }
.review-tab { font-size:12px; padding:5px 10px; border-radius:7px; color:var(--adm-muted) }
.review-tab[aria-pressed=true] { color:var(--adm-accent); background:var(--adm-raised) }
.review-meta,.review-edit { padding:12px 16px; border-bottom:1px solid var(--adm-line); font-size:12px }
.review-edit { display:flex; align-items:flex-end; flex-wrap:wrap; gap:12px; background:var(--adm-raised) }
.review-edit label { display:grid; gap:6px; color:var(--adm-muted); min-width:0 }
.review-edit label.target { flex:1 1 220px }
.review-edit strong { padding:6px 0; min-height:32px }
.review-edit .toggle { display:flex; align-items:center; min-height:32px }
.review-edit .toggle input { min-height:0; accent-color:var(--adm-accent) }
.review-edit .wide { flex-basis:100% }
.review-empty { text-align:center; padding:20px 12px }
.ops-workspace .review-box .accent { color:var(--adm-accent); border-color:color-mix(in srgb,var(--adm-accent) 40%,var(--adm-line)) }
.reject { margin-left:12px }
</style>
