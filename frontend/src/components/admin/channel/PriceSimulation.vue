<template>
  <details v-if="plans.length" class="simulation" data-testid="price-simulation">
    <summary>
      {{ tr('费用试算', 'Simulate billing') }} · {{ plans.length }} {{ tr('个模型', 'models') }}
      <span>{{ tr('仅计算，不请求上游或扣费', 'No upstream requests or charges') }}</span>
    </summary>
    <div v-if="!availableGroups.length" class="notice" role="status">
      {{ tr('渠道没有可用分组，暂时无法试算。', 'No group is available for this channel.') }}
    </div>
    <div v-else class="content">
      <div class="context">
        <label>{{ tr('计费分组', 'Billing group') }}
          <select v-model="groupId" class="input" data-testid="simulation-group">
            <option v-for="group in availableGroups" :key="group.id" :value="group.id">
              {{ group.name }} · ×{{ group.rate_multiplier }}
            </option>
          </select>
        </label>
        <label>{{ tr('采购账号', 'Purchase account') }}
          <select v-model="accountId" class="input" data-testid="simulation-account">
            <option :value="0">{{ tr('自动', 'Automatic') }}</option>
            <option v-for="account in availableAccounts" :key="account.id" :value="account.id">
              {{ account.name }} · #{{ account.id }} · ×{{ account.rate }}
            </option>
          </select>
        </label>
        <label>{{ tr('北京时间', 'Beijing time') }} (UTC+8)
          <input v-model="at" type="datetime-local" step="1" class="input" data-testid="simulation-at" />
        </label>
      </div>
      <div class="line shortcuts">
        <button type="button" class="btn btn-secondary btn-sm" @click="at = beijingTime(Date.now())">
          {{ tr('现在', 'Now') }}
        </button>
        <button v-for="mode in modes" :key="mode" type="button" class="btn btn-secondary btn-sm"
          :data-testid="'simulation-' + mode" @click="shortcut(mode)">
          {{ mode === 'peak' ? tr('高峰示例', 'Peak example') : tr('低谷示例', 'Off-peak example') }}
        </button>
        <span v-if="reference">{{ tr('按模型时段选取', 'Time windows from') }} {{ reference.model }}</span>
        <span v-else>{{ tr('工作日示例，实际倍率见试算结果', 'Weekday examples. See results for applicable rates.') }}</span>
      </div>
      <div class="tokens">
        <label v-for="field in fields" :key="field.key">{{ field.label }}
          <input v-model.number="usage[field.key]" type="number" step="1" min="0" max="2147483647" class="input"
            :data-testid="'simulation-' + field.key" />
        </label>
      </div>
      <div class="line controls">
        <span v-if="!valid" class="warning">{{ tr('请选择时间并填写非负整数，至少一项用量大于零。', 'Set a time and nonnegative whole token counts, with at least one positive count.') }}</span>
        <span v-else>{{ tr('每个模型按同一组 Token 用量独立计算', 'Each model uses these token counts independently') }}</span>
        <button type="button" class="btn btn-primary btn-sm" data-testid="simulation-run" :disabled="busy || !valid" @click="run">
          {{ busy ? tr('计算中…', 'Calculating…') : tr('开始试算', 'Simulate') }}
        </button>
      </div>
      <div v-if="error" class="notice warning" role="alert">{{ error }}</div>
      <div v-if="results.length" class="results" aria-live="polite">
        <div v-for="(row, i) in results" :key="i" class="result">
          <div class="name">
            <strong>{{ row.model }}</strong>
            <span class="account">
              {{ row.account_id ? row.account_name + ' #' + row.account_id : tr('分组默认', 'Group default') }}
            </span>
            <span v-if="row.group_override" class="warning">{{ tr('分组定价优先', 'Group price overrides channel') }}</span>
          </div>
          <div class="numbers">
            <span>{{ tr('实收', 'Income') }} <b>{{ number(row.income) }}</b></span>
            <span>{{ tr('采购成本', 'Cost') }} <b>{{ row.cost == null ? tr('缺少成本价', 'Cost unavailable') : number(row.cost) }}</b></span>
            <span>{{ tr('利润', 'Profit') }}
              <b :class="{ loss: row.profit != null && row.profit < 0 }">
                {{ row.cost == null || row.profit == null ? tr('无法计算', 'Unknown') : number(row.profit) }}
              </b>
            </span>
          </div>
          <div class="rates">
            <span>
              {{ tr('分组', 'Group') }} ×{{ number(row.group_rate) }} ·
              {{ tr('订阅高峰', 'Group peak') }} ×{{ number(row.group_peak) }} ·
              {{ tr('模型分时', 'Model time') }} ×{{ number(row.model_peak) }}
              <strong v-if="row.group_peak !== 1 && row.model_peak !== 1" class="warning">
                {{ tr('两项时段叠加', 'Combined windows') }} ×{{ number(row.group_peak * row.model_peak) }}
              </strong>
            </span>
            <span v-if="row.cost != null">
              {{ tr('采购分时', 'Cost time') }} ×{{ number(row.cost_peak) }} ·
              {{ tr('账号倍率', 'Account') }} ×{{ number(row.account_rate) }}
            </span>
          </div>
        </div>
      </div>
    </div>
  </details>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, reactive, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { apiClient } from '@/api/client'
import type { Channel } from '@/api/admin/channels'
import type { ModelPricePlan, PriceAccount } from '@/api/admin/priceCenter'
import type { AdminGroup } from '@/types'
import { formatTimezoneOffset } from './types'

interface SimulationResult {
  model: string
  income: number
  cost: number | null
  profit: number | null
  group_rate: number
  group_peak: number
  model_peak: number
  cost_peak: number
  account_id: number
  account_name: string
  account_rate: number
  group_override: boolean
}
const props = defineProps<{ plans: ModelPricePlan[]; channel: Channel; groups: AdminGroup[]; accounts: PriceAccount[] }>()
const { locale } = useI18n()
const tr = (zh: string, en: string) => locale?.value?.startsWith('en') ? en : zh
const display = computed(() => new Intl.NumberFormat(tr('zh-CN', 'en-US'), { maximumSignificantDigits: 12 }))
const number = (n: number) => Number.isFinite(n) ? display.value.format(n) : '—'
const groupId = ref(0)
const accountId = ref(0)
const availableGroups = computed(() => props.groups.filter(g => props.channel.group_ids?.includes(g.id) &&
  (g.platform === 'composite' || props.plans.every(p => p.platform === g.platform))))
const availableAccounts = computed(() => props.accounts.filter(a => a.groups?.includes(groupId.value) &&
  (!a.platform || props.plans.every(p => p.platform === a.platform))))
watch(availableGroups, groups => {
  if (!groups.some(g => g.id === groupId.value)) {
    groupId.value = (groups.find(g => g.platform === props.plans[0]?.platform) ?? groups[0])?.id ?? 0
  }
}, { immediate: true })
watch(availableAccounts, accounts => {
  if (!accounts.some(a => a.id === accountId.value)) accountId.value = 0
})

const usage = reactive({ input: 10000, output: 1000, read: 0, write: 0 })
const fields = computed(() => [
  { key: 'input', label: tr('输入未命中', 'Uncached input') },
  { key: 'output', label: tr('输出', 'Output') },
  { key: 'read', label: tr('缓存读取', 'Cache read') },
  { key: 'write', label: tr('缓存写入', 'Cache write') },
] as const)
function beijingTime(ms: number) {
  return new Date(ms + 8 * 3600000).toISOString().slice(0, 19)
}
const at = ref(beijingTime(Date.now()))
const instant = computed(() => Date.parse(at.value + '+08:00'))
const valid = computed(() => groupId.value > 0 && Number.isFinite(instant.value) &&
  Object.values(usage).every(n => Number.isSafeInteger(n) && n >= 0 && n <= 2147483647) && Object.values(usage).some(n => n > 0))
const modes = ['offpeak', 'peak'] as const
const reference = computed(() => props.plans.find(p => p.base?.time_pricing?.periods?.length))

function seconds(value: string) {
  const [h, m, s = 0] = value.split(':').map(Number)
  return h * 3600 + m * 60 + s
}

// 快捷键只挑选试算时点。各模型、分组、账号实际命中的倍率均由服务端返回。
function shortcut(mode: typeof modes[number]) {
  const schedule = reference.value?.base.time_pricing
  const zone = schedule?.timezone || 'Asia/Shanghai'
  let day = Date.parse((at.value || beijingTime(Date.now())).slice(0, 10) + 'T00:00:00Z')
  if (schedule?.weekdays_only || !schedule) {
    while ([0, 6].includes(new Date(day).getUTCDay())) day += 86400000
  }
  const windows = (schedule?.periods ?? []).map(p => ({
    start: seconds(p.start_time), end: seconds(p.end_time) || 86400, rate: p.multiplier,
  })).sort((a, b) => a.start - b.start)
  const slots = []
  let cursor = 0
  for (const w of windows) {
    if (cursor < w.start) slots.push({ start: cursor, end: w.start, rate: 1 })
    slots.push(w)
    cursor = w.end
  }
  if (cursor < 86400) slots.push({ start: cursor, end: 86400, rate: 1 })
  slots.sort((a, b) => mode === 'peak' ? b.rate - a.rate : a.rate - b.rate)
  const slot = slots[0]
  const second = windows.length ? Math.floor((slot.start + slot.end) / 2) : (mode === 'peak' ? 10 : 20) * 3600
  if (!Number.isFinite(day + second)) return
  // 本地日历时间先套用配置时区偏移，再根据候选瞬间复核夏令时。
  const local = new Date(day + second * 1000).toISOString().slice(0, 19)
  const resolve = (ms: number) => Date.parse(local + formatTimezoneOffset(zone, new Date(ms)).slice(3))
  const candidate = resolve(resolve(day))
  if (Number.isFinite(candidate)) at.value = beijingTime(candidate)
}

const busy = ref(false)
const results = shallowRef<SimulationResult[]>([])
const error = ref('')
let request: AbortController | undefined
function reset() {
  request?.abort()
  request = undefined
  results.value = []
  error.value = ''
  busy.value = false
}
watch([groupId, accountId, at, usage, () => props.channel, () => props.plans, () => props.groups, () => props.accounts], reset, { deep: true })
onBeforeUnmount(reset)
async function run() {
  if (!valid.value || busy.value || !props.plans.length) return
  reset()
  const op = new AbortController()
  request = op
  busy.value = true
  try {
    const { data } = await apiClient.post<SimulationResult[]>('/admin/price-center/simulate', {
      channel_id: props.channel.id, plans: props.plans, group_id: groupId.value,
      account_id: accountId.value, at: new Date(instant.value).toISOString(), ...usage,
    }, { signal: op.signal })
    if (op !== request) return
    if (data?.length) results.value = data
    else error.value = tr('没有可试算的模型。', 'No models to simulate.')
  } catch {
    if (op === request) error.value = tr('试算失败，请核对方案、分组和账号后重试。', 'Simulation failed. Check plans, group and account, then retry.')
  } finally {
    if (op === request) busy.value = false
  }
}
</script>

<style scoped>
.simulation { container-type:inline-size; border:1px solid var(--adm-line); border-radius:8px; color:var(--adm-text); background:var(--adm-surface); font-size:13px; font-variant-numeric:tabular-nums }
summary { padding:10px 12px; font-weight:600; cursor:pointer }
summary::marker { color:var(--adm-accent) }
summary span { font-size:12px; margin-left:10px; color:var(--adm-muted); font-weight:400 }
.content { padding:0 12px 12px }
.context,.tokens { display:grid; gap:10px }
.context { grid-template-columns:1fr 1fr minmax(227px,1.15fr) }
.tokens { grid-template-columns:repeat(4,minmax(0,1fr)) }
label,.notice,.line,.rates,.numbers,.account { font-size:12px; color:var(--adm-muted) }
label { min-width:0 }
.input { width:100%; min-width:0; margin-top:4px; padding-inline:8px }
.line,.name,.rates { display:flex; align-items:center; flex-wrap:wrap; gap:6px 10px; overflow-wrap:anywhere }
.shortcuts { margin-block:10px }
.controls { margin-top:12px; justify-content:space-between }
.notice { padding:8px 12px }
.results { max-height:36vh; overflow:auto; margin-top:10px }
.result { display:grid; grid-template-columns:minmax(0,1fr) 2fr; align-items:center; gap:4px 12px; border-top:1px solid var(--adm-line); padding:10px 0 }
.result:last-child { padding-bottom:0 }
.numbers { display:grid; grid-template-columns:repeat(3,minmax(0,1fr)); gap:6px; overflow-wrap:anywhere }
.numbers b,.name strong { font-weight:600; font-size:13px }
.numbers b { color:var(--adm-text) }
.rates { grid-column:1/-1; justify-content:space-between }
.rates strong { margin-left:5px }
.warning { color:light-dark(#9c5113,#ffbd77); font-size:12px }
.numbers .loss { color:light-dark(#b42739,#ff94a4) }
@container (max-width:730px) {
  .context,.tokens { grid-template-columns:repeat(2,minmax(0,1fr)) }
  .context label:last-child { grid-column:1/-1 }
  .result { grid-template-columns:1fr; gap:6px }
  .numbers b { display:block }
}
@container (max-width:400px) {
  .context { grid-template-columns:1fr }
  summary span { display:block; margin-left:14px }
  .shortcuts { gap:4px }
}
</style>
