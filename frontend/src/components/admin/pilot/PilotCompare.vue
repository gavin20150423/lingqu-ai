<template>
  <section class="dispatch-panel compare">
    <div class="dp-bar" aria-live="polite">
      <template v-if="example">
        <strong>延迟与成本示例</strong>
        <span class="dp-note">3 个模拟账号，每个近一小时成功 160 次，首字目标 2.5 秒。</span>
        <button type="button" class="dp-link" @click="switchExample(false)">返回分组试算</button>
      </template>
      <template v-else>
        <p v-if="!members.length" class="dp-note">当前分组尚未关联账号，可先保存策略。</p>
        <p v-else-if="!model.trim()" class="dp-note">选择或输入模型名称后自动试算。</p>
        <p v-else-if="invalidModel" class="dp-alert">模型名称过长，请重新选择。</p>
        <p v-else-if="error" class="dp-alert" role="alert">
          {{ error }} <button type="button" class="dp-link" @click="compare">重试</button>
        </p>
        <span v-else-if="busy" class="dp-note">自动试算中…</span>
        <template v-else-if="result">
          <strong>{{ summary }}</strong>
          <span class="dp-note">{{ result.candidates.length }} 个候选</span>
          <span v-if="!result.dispatchEnabled || !result.groupEnabled" class="dp-note">按启用调度时试算</span>
          <span v-if="result.stale" class="dp-alert">快照已过期</span>
          <span v-else-if="result.observedAt" class="dp-note">{{ time(result.observedAt) }}</span>
        </template>
      </template>
      <button v-if="example || members.length" type="button" class="dp-btn dp-push" :aria-expanded="filters" aria-controls="compare-filters"
        @click="filters = !filters">
        <Icon name="filter" size="sm" /> 模拟条件{{ filterCount ? ' · ' + filterCount : '' }}
        <Icon :name="filters ? 'chevronUp' : 'chevronDown'" size="xs" />
      </button>
    </div>
    <p v-if="example && error" class="dp-alert" role="alert">
      {{ error }} <button type="button" class="dp-link" @click="compare">重试</button>
    </p>
    <p v-if="otherChanges && !example" class="dp-note">仅比较三种策略，其他选项按分组已保存的配置试算。</p>

    <section v-if="filters && (members.length || example)" id="compare-filters" class="dp-block">
      <div class="dp-bar">
        <label v-if="!example" class="dp-toggle">客户端
          <select v-model="client" :disabled="testing">
            <option value="">不限</option><option value="normal">普通</option><option value="claude_code">Claude Code</option>
          </select>
        </label>
        <span class="dp-note">勾选后模拟排除，仅对本次试算和试运行有效</span>
        <button type="button" v-if="filterCount" class="dp-link dp-push" :disabled="testing" @click="resetFilters">清除条件</button>
      </div>
      <div class="accounts">
        <label v-for="member in example ? sampleMembers : members" :key="member.id" class="dp-toggle">
          <input v-model="exclude" type="checkbox" :value="member.id" :disabled="testing || (exclude.length >= 500 && !exclude.includes(member.id))" />
          {{ member.name }} <span class="dp-note">#{{ member.id }}</span>
        </label>
      </div>
    </section>

    <fieldset class="dp-policy" :disabled="disabled || example">
      <div class="dp-options" role="radiogroup" aria-label="选择账号调度策略" :aria-busy="busy">
        <label v-for="{ item, line, chosen } in cards" :key="item.id" :class="{ chosen: !example && item.id === strategyId }">
          <span class="dp-choice-head">
            <Icon :name="icons[item.id] || 'chart'" size="md" aria-hidden="true" />
            <b>{{ item.label }}</b>
            <span v-if="!example && item.id === savedStrategy" class="dp-current">已保存</span>
            <span v-else-if="!example && item.id === legacyStrategy && item.id !== strategyId" class="dp-current">预览方案</span>
            <input v-if="!example" class="dp-push" name="strategy" type="radio" :checked="item.id === strategyId"
              :value="item.id" :aria-label="item.label" @change="emit('select', item.id)" />
          </span>
          <small>{{ item.hint }}</small>
          <span v-if="line" class="dp-choice-result">
            <span class="dp-pick">
              <span class="dp-note">预计选中</span>
              <strong :class="{ unavailable: !line.id }">{{ chosen?.name || (line.id ? '#' + line.id : '无可用账号') }}</strong>
            </span>
            <span class="dp-note">{{ reasons[line.reason] || line.reason }}</span>
            <span v-if="chosen" class="dp-metrics">
              <span><small>首字延迟</small>{{ chosen.ttftMs == null ? '暂无样本' : ms(chosen.ttftMs) }}</span>
              <span v-if="line.purchases?.[chosen.id]" title="本时段每百万 Token 采购价，依次为输入和输出">
                <small>采购价 / 百万</small>{{ purchaseText(line.purchases[chosen.id]) }}
              </span>
              <span v-else><small>成本系数</small>{{ chosen.cost ?? '—' }}</span>
              <span><small>并发</small>{{ chosen.inflight }} / {{ chosen.limit }}</span>
            </span>
            <span v-else class="flags">
              <span v-for="(count, reason) in line.skipped" :key="reason">{{ skipped[reason] || reason }} {{ count }}</span>
            </span>
          </span>
          <span v-else-if="busy" class="dp-choice-result dp-note">试算中…</span>
        </label>
      </div>
    </fieldset>
    <div class="dp-bar">
      <span v-if="example" class="dp-note">仅使用示例数据，不会改动分组策略。</span>
      <span v-else class="dp-note">根据模型与模拟条件自动试算，不占并发、不调用上游、不扣费。</span>
      <button v-if="isolated && !example" type="button" class="dp-link dp-push" :disabled="testing || saving" @click="switchExample(true)">查看延迟与成本示例</button>
    </div>

    <details v-show="!!result?.candidates.length" class="dp-block details" @toggle="toggleDetails">
      <summary><Icon name="chevronRight" size="sm" /> 候选明细 <span class="dp-note">查看评分和排除原因</span></summary>
      <div v-if="detailsOpen && result" class="dp-scroll">
        <table class="dp-table">
          <thead><tr><th>候选账号</th><th>并发</th><th>首字延迟</th><th>成本系数</th>
            <th v-for="r in result.results" :key="r.strategy">{{ strategy(r.strategy) }}</th>
          </tr></thead>
          <tbody><tr v-for="item in result.candidates" :key="item.id">
            <td>{{ item.name }} <small>#{{ item.id }}</small></td>
            <td>{{ item.inflight }} / {{ item.limit }}</td><td>{{ ms(item.ttftMs) }}</td><td>{{ item.cost ?? '—' }}</td>
            <td v-for="r in result.results" :key="r.strategy">
              <b v-if="r.id === item.id">选中</b>
              {{ verdict(r, item) }}
              <small v-if="r.purchases?.[item.id]" class="purchase">{{ purchaseDetail(r.purchases[item.id]) }}</small>
            </td>
          </tr></tbody>
        </table>
      </div>
      <div v-for="r in skippedLines" :key="r.strategy" class="flags dp-note">
        <span>{{ strategy(r.strategy) }}</span>
        <span v-for="(count, reason) in r.skipped" :key="reason">{{ skipped[reason] || reason }} {{ count }}</span>
      </div>
      <p class="dp-note">成本优先在健康、质量相近的账号中比较当前时段的采购价。单价按每百万 Token 展示，先输入、后输出，已包含账号倍率。候选缺价、价格交叉或计费方式不可比时沿用成本系数。</p>
      <p class="dp-note">分数仅用于同策略内比较。按一次新请求试算，未模拟已有会话、后续重试及并发抢占。</p>
    </details>

    <details v-if="embedded && isolated && !example && members.length" class="dp-block trial">
      <summary><Icon name="chevronRight" size="sm" /> 隔离试运行 <span class="dp-note">使用已保存策略，模拟一次本地请求</span></summary>
      <div class="dp-bar">
        <select v-model="outcome" aria-label="试运行结果" :disabled="testing">
          <option value="release">仅选取并释放</option>
          <option value="success">模拟成功 · 首字 350 ms</option>
          <option value="failure">模拟失败 · HTTP 503</option>
        </select>
        <button type="button" class="dp-btn" :disabled="saving || testing || busy || !ready" @click="trial">
          <Icon name="play" size="sm" />{{ testing ? '试运行中…' : '运行一次' }}
        </button>
        <span class="dp-note" :class="{ warning: outcome !== 'release' }">
          {{ outcome === 'release' ? '短暂占用本地并发并写入调度记录，不计入成功或失败。' : '回报会更新本地健康记录，可能影响下次选取。' }}
        </span>
      </div>
      <p v-if="trialError" class="dp-alert" role="alert">{{ trialError }}</p>
      <div v-else-if="trialResult" class="trial-line" role="status">
        <strong>{{ trialResult.id ? '选中 ' + trialName : '未选中账号' }}</strong>
        <span v-if="trialResult.outcome">{{ outcomeLabels[trialResult.outcome] }}</span>
        <span>{{ reasons[trialResult.reason] }}</span>
        <span v-for="(count, key) in trialResult.skipped" :key="key" class="dp-note">{{ skipped[key] || key }} {{ count }}</span>
        <span v-if="trialResult.retry_after_ms" class="dp-note">建议 {{ trialResult.retry_after_ms }} ms 后重试</span>
        <small class="dp-push">{{ trialResult.request_id }}</small>
      </div>
    </details>
  </section>
</template>

<script setup lang="ts">
import { computed, onUnmounted, ref, shallowRef, watch } from 'vue'
import Icon from '@/components/icons/Icon.vue'
import { pilotPost } from './api'
import { usePilotAction } from './usePilotAction'
import { skipped, strategies, strategy, ms, time, type Channel } from './DispatchData'

interface Candidate { id: string; name: string; enabled: boolean; cost: number | null; inflight: number; limit: number; ttftMs: number | null }
interface Purchase {
  input: number; output: number; cacheRead?: number; cacheWrite?: number; cacheWrite1h?: number; cacheWrite12h?: number
}
function perMillion(value: number) {
  return Number((value * 1e6).toPrecision(7)).toString()
}
function purchaseText(price: Purchase) {
  return perMillion(price.input) + ' / ' + perMillion(price.output)
}
function purchaseDetail(price: Purchase) {
  const details = ['采购 ' + purchaseText(price)]
  if (price.cacheRead != null) details.push('读缓存 ' + perMillion(price.cacheRead))
  if (price.cacheWrite != null) details.push('写缓存 ' + perMillion(price.cacheWrite))
  if (price.cacheWrite1h != null) details.push('写 1h ' + perMillion(price.cacheWrite1h))
  if (price.cacheWrite12h != null) details.push('写 12h ' + perMillion(price.cacheWrite12h))
  return details.join(' · ')
}
interface Result {
  purchases?: Record<string, Purchase>
  id: string; reason: string; strategy: string; skipped: Record<string, number>; excluded: Record<string, string>
  scores: {AccountID: string; Total: number}[] | null
}
interface Comparison {
  candidates: Candidate[]; results: Result[]; current: string; dispatchEnabled: boolean; groupEnabled: boolean
  observedAt: string; stale: boolean
}
const props = defineProps<{
  groupId: string
  platform: string
  model: string
  members: Channel[]
  savedStrategy?: string
  strategyId?: string
  legacyStrategy?: string
  version: number
  disabled?: boolean
  otherChanges?: boolean
  saving?: boolean
  isolated?: boolean
  embedded?: boolean
}>()
const testing = defineModel<boolean>('testing', { required: true })
const example = defineModel<boolean>('example', { required: true })
const emit = defineEmits<{ select: [strategy: string] }>()
const runAction = usePilotAction()
const outcomeLabels = { release: '已释放并发', success: '已回报成功', failure: '已回报失败' }
type Outcome = keyof typeof outcomeLabels
type TrialResult = {
  id?: string; request_id: string; reason: string; outcome?: Outcome
  skipped: Record<string, number>; retry_after_ms?: number
}
const outcome = ref<Outcome>('release')
const trialResult = shallowRef<TrialResult>()
const trialError = ref('')
const reasons: Record<string, string> = {
  highest_score: '综合评分最高', sticky: '会话保持', cost_first: '同档优先低成本账号', balanced: '综合权衡质量与成本',
  cost_tie_break: '质量相近，成本更低', tie_spread: '同档账号分流', fallback_degraded: '降级账号兜底',
  fallback_unhealthy: '异常账号兜底', last_resort: '尝试恢复或兜底', forced_account: '命中指定账号',
  preferred_account: '命中优先账号', latency_fallback: '响应延迟兜底', exploration: '新账号探索',
  canary: '恢复试探', forced_account_unavailable: '指定账号不可用', no_dispatchable_channel: '所有候选均被排除',
}

const icons: Partial<Record<string, 'shield' | 'swap' | 'dollar'>> = { stable_first: 'shield', balanced: 'swap', cost_first: 'dollar' }
const members = computed(() => props.members.filter(row => row.provider === props.platform))
const invalidModel = computed(() => new TextEncoder().encode(props.model.trim()).length > 256)
const filters = ref(false)
const detailsOpen = ref(false)
function toggleDetails(event: Event) {
  detailsOpen.value = (event.currentTarget as HTMLDetailsElement).open
}
const busy = ref(false)
const error = ref('')
const result = shallowRef<Comparison>()
const client = ref('')
const exclude = ref<string[]>([])
const sampleMembers = shallowRef<Candidate[]>([])
const args = computed(() => example.value
  ? { example: true, group: 'example', platform: 'openai', model: 'gpt-5', exclude: exclude.value }
  : { group: props.groupId, platform: props.platform, model: props.model.trim(), client: client.value, exclude: exclude.value })
const ready = computed(() => example.value || !!(members.value.length && props.model.trim() && !invalidModel.value && props.platform))
const requestKey = computed(() => ready.value ? JSON.stringify(args.value) : '')
const filterCount = computed(() => exclude.value.length + Number(!!client.value && !example.value))
const cards = computed(() => strategies.map(item => {
  const line = result.value?.results.find(r => r.strategy === item.id)
  const chosen = line?.id ? result.value?.candidates.find(c => c.id === line.id) : undefined
  return { item, line, chosen }
}))
const summary = computed(() => {
  const ids = new Set(cards.value.map(card => card.line?.id))
  if (ids.size > 1) return '不同策略的选择'
  return cards.value[0].line?.id ? '三种策略预计选中同一账号' : '当前条件下均无可用账号'
})
const skippedLines = computed(() => result.value?.results.filter(line => Object.keys(line.skipped || {}).length) || [])
const trialName = computed(() => members.value.find(row => row.id === trialResult.value?.id)?.name || '#' + trialResult.value?.id)

function resetFilters() {
  exclude.value = []
  client.value = ''
}
function switchExample(next: boolean) {
  if (testing.value) return
  example.value = next
  resetFilters()
  filters.value = false
}
watch(() => props.platform, resetFilters)
function verdict(r: Result, item: Candidate) {
  const score = r.scores?.find(s => s.AccountID === item.id)
  if (score) return score.Total.toFixed(1) + ' 分'
  if (r.id === item.id) return ''
  if (!item.enabled) return '已停用或挂起'
  const why = r.excluded?.[item.id]
  return skipped[why] || why || (exclude.value.includes(item.id) ? '模拟排除' : '未参与评分')
}

let seq = 0
let timer: ReturnType<typeof setTimeout> | undefined
let disposed = false
onUnmounted(() => {
  disposed = true
  seq++
  clearTimeout(timer)
})

// Only the read-only snapshot endpoint runs automatically. A policy save
// invalidates the snapshot even when the selected model stays the same.
watch([requestKey, () => props.version], ([key], [previous]) => {
  seq++
  clearTimeout(timer)
  error.value = trialError.value = ''
  result.value = undefined
  trialResult.value = undefined
  busy.value = !!key
  if (!key) return
  const prior = previous ? JSON.parse(previous) : null
  if (prior && !example.value && prior.group === props.groupId && prior.platform === props.platform && prior.model !== props.model.trim()) {
    timer = setTimeout(() => void compare(), 220)
  } else {
    void compare()
  }
}, { immediate: true })
async function compare() {
  if (disposed || !ready.value) return
  const current = ++seq
  busy.value = true
  error.value = ''
  try {
    const data = await pilotPost<Comparison>('compare', args.value)
    if (seq !== current) return
    if (!Array.isArray(data?.results) || !Array.isArray(data.candidates) ||
        !strategies.every(s => data.results.some(r => r.strategy === s.id))) {
      throw new Error('Incomplete snapshot')
    }
    result.value = data
    if (example.value) sampleMembers.value = data.candidates
  } catch (e) {
    if (seq === current) {
      result.value = undefined
      error.value = (e as {status?: number}).status === 503
        ? '调度服务需要支持只读候选快照才能试算。其他调度功能可继续使用。' : '试算失败，请检查所选分组和模型。'
    }
  } finally { if (seq === current) busy.value = false }
}
async function trial() {
  if (props.saving || !props.isolated || !props.embedded || example.value || testing.value || busy.value || !ready.value) return
  const key = requestKey.value
  const request = { ...args.value, exclude: [...exclude.value], outcome: outcome.value }
  if (request.outcome !== 'release' && !window.confirm('本次将模拟' + (request.outcome === 'success' ? '成功' : '失败') + '并更新本地副本健康记录。确认继续？')) return
  testing.value = true
  trialResult.value = undefined
  trialError.value = ''
  try {
    const data = await runAction(() => {
      if (disposed || key !== requestKey.value) throw new Error('试运行条件已改变')
      return pilotPost<TrialResult>('trial', request)
    })
    if (disposed || key !== requestKey.value) return
    trialResult.value = data
    if (data.outcome && data.outcome !== 'release') void compare()
  } catch (e) {
    if (!disposed && key === requestKey.value && (e as { code?: string }).code !== 'STEP_UP_CANCELLED') {
      trialError.value = '试运行未获得确认，请刷新后核对本地记录。'
    }
  } finally {
    testing.value = false
  }
}
</script>

<style scoped>
.compare{gap:10px;margin-block:2px 6px}
.compare .dp-btn,.flags,summary,.trial-line{display:flex;align-items:center;gap:7px}
.accounts{display:flex;align-items:center;gap:9px 22px;flex-wrap:wrap;max-height:158px;overflow:auto}
.accounts label{cursor:pointer}
.dp-choice-result{display:grid;gap:3px;border-top:1px solid var(--adm-line);padding-top:10px}
.dp-pick{display:flex;align-items:baseline;gap:2px 10px;flex-wrap:wrap}
.dp-pick strong{font-size:16px;line-height:1.45}
.dp-metrics{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:6px;font-weight:550;margin-top:8px}
.dp-metrics small{margin-bottom:2px}
.dp-metrics>span{overflow-wrap:anywhere}
.purchase{display:block;white-space:normal;max-width:320px}
.flags{font-size:12px;color:var(--adm-muted);gap:6px 12px}
td b{margin-right:5px}
.compare .unavailable,.compare .warning{color:var(--dp-orange)}
.compare details{padding:0 16px}
.compare details[open]{padding-bottom:15px}
summary{list-style:none;min-height:48px;flex-wrap:wrap;padding:9px 0}
summary::-webkit-details-marker{display:none}
summary :deep(svg){flex:none;color:var(--adm-muted)}
summary span{font-weight:400}
details[open] summary{border-bottom:1px solid var(--adm-line)}
details[open] summary :deep(svg){transform:rotate(90deg)}
summary:hover{color:var(--adm-accent)}
.trial-line{gap:7px 14px;flex-wrap:wrap;padding-top:12px;border-top:1px solid var(--adm-line);font-size:12px}
.trial-line small{overflow-wrap:anywhere}
@media(min-width:561px) and (max-width:860px){
  .dp-options label{grid-template-columns:1fr 1fr;grid-template-rows:auto 1fr;align-items:center;gap:4px 16px}
  .dp-choice-result{grid-column:2;grid-row:1/3;border:0;padding:0}
}
@media(max-width:560px){
  .dp-choice-result{padding-top:7px}
  .dp-metrics{margin-top:3px}
  .dp-pick strong{font-size:15px}
  summary{column-gap:6px;row-gap:1px}
  summary span{flex-basis:100%;margin-left:22px}
}
</style>
