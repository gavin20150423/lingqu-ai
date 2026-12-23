<template>
  <div class="dispatch-panel">
    <p v-if="error" role="alert" class="dp-alert">{{ error }}</p>
    <form class="dp-policy dp-policy-form" @submit.prevent="save">
      <div v-if="loading && !draft" class="dp-note">正在读取分组策略…</div>
      <template v-if="draft && !example">
        <p v-if="policyWarning" class="dp-alert" role="alert">{{ policyWarning }}</p>
        <div class="dp-policy-head">
          <label class="dp-policy-switch">
            <input type="checkbox" role="switch" v-model="draft.enabled" :disabled="locked" />
            <strong>本组智能调度</strong>
          </label>
          <span v-if="!editable" class="dp-note">当前策略只读</span>
          <span v-else-if="dirty" class="dp-note" role="status">{{ edits.length }} 项待保存</span>
          <span v-else-if="message" class="dp-saved" role="status">{{ message }}</span>
          <span v-else class="dp-note">模型仅用于试算，保存后对整个分组生效。</span>
          <div v-if="editable" class="dp-bar dp-push">
            <button v-if="dirty" type="button" class="dp-link" :disabled="locked" @click="reset">撤销修改</button>
            <button type="submit" class="dp-btn dp-primary" :disabled="!dirty || locked || !!policyWarning">{{ saving ? '保存中…' : '保存策略' }}</button>
          </div>
        </div>
        <p v-if="!draft.enabled" class="dp-alert">本组调度已关闭。开启并保存后才能按所选策略调度。</p>
        <p v-else-if="draft.forced_account_id" class="dp-note">已指定「{{ accountName(draft.forced_account_id) }}」，{{ draft.forced_fallback === 'reject' || draft.forced_fallback === 'strict' ? '账号不可用时由网关尝试其他可用账号' : '仅在账号不可用时使用所选策略' }}。</p>
        <p v-else-if="draft.preferred_account_id" class="dp-note">优先使用「{{ accountName(draft.preferred_account_id) }}」，其他账号按所选策略挑选。</p>
        <p v-if="draft.dispatch_strategy && !knownStrategy" class="dp-note">原策略为 {{ draft.dispatch_strategy }}，不切换将保留原值。</p>
      </template>
      <PilotCompare :group-id="group.id" :platform="platform" :model="model" :members="members"
        :isolated="isolated" :embedded="embedded" :saved-strategy="before?.dispatch_strategy"
        :strategy-id="draft?.dispatch_strategy" :legacy-strategy="legacyStrategy" :disabled="locked"
        :other-changes="otherChanges" :saving="saving || refreshing || loading" :version="version"
        v-model:example="example" v-model:testing="testing" @select="selectStrategy" />
      <fieldset v-if="draft" v-show="!example" :disabled="locked" class="dp-policy dp-more">
        <details>
          <summary>
            <Icon name="users" size="sm" aria-hidden="true" />账号偏好
            <span>{{ accountSummary }}</span><Icon name="chevronDown" size="sm" aria-hidden="true" />
          </summary>
          <div class="dp-fields">
            <label>指定账号
              <select v-model="draft.forced_account_id">
                <option value="">自动选择</option>
                <option v-if="missing(draft.forced_account_id)" :value="draft.forced_account_id">已配置 · #{{ draft.forced_account_id }}</option>
                <option v-for="row in members" :key="row.id" :value="row.id">{{ row.name }} · #{{ row.id }}</option>
              </select>
            </label>
            <label>指定账号不可用时
              <select v-model="draft.forced_fallback" :disabled="!draft.forced_account_id">
                <option value="smart">恢复智能选择</option>
                <option value="reject">交还网关选择</option>
                <option v-if="draft.forced_fallback === 'strict'" value="strict">交还网关选择（旧配置）</option>
              </select>
            </label>
            <label>优先账号
              <select v-model="draft.preferred_account_id" :disabled="!!draft.forced_account_id">
                <option value="">无偏好</option>
                <option v-if="missing(draft.preferred_account_id)" :value="draft.preferred_account_id">已配置 · #{{ draft.preferred_account_id }}</option>
                <option v-for="row in members" :key="row.id" :value="row.id">{{ row.name }} · #{{ row.id }}</option>
              </select>
            </label>
          </div>
        </details>
        <details>
          <summary>
            <Icon name="clock" size="sm" aria-hidden="true" />会话与探测
            <span>{{ timingSummary }}</span><Icon name="chevronDown" size="sm" aria-hidden="true" />
          </summary>
          <div class="dp-bar">
            <label class="dp-toggle"><input type="checkbox" v-model="draft.include_non_stream_usage" /> 统计非流式请求</label>
          </div>
          <div class="dp-fields">
            <label>会话保持时间 (ms)<input type="number" v-model.number="draft.sticky_ttl_ms" min="0" placeholder="继承默认" /></label>
            <label>首字耗时上限 (ms)<input type="number" v-model.number="draft.max_acceptable_ttft_ms" min="0" placeholder="继承默认" /></label>
            <label>探测间隔 (秒)<input type="number" v-model.number="draft.probe_interval_seconds" min="0" placeholder="继承默认" /></label>
          </div>
        </details>
        <details>
          <summary>
            <Icon name="refresh" size="sm" aria-hidden="true" />超时与重试
            <span>{{ draft.dispatch_max_attempts ? '最多尝试 ' + draft.dispatch_max_attempts + ' 次' : '默认尝试次数' }} · {{ draft.dispatch_adaptive_timeout ? '自适应超时' : '固定超时' }}</span>
            <Icon name="chevronDown" size="sm" aria-hidden="true" />
          </summary>
          <div class="dp-bar">
            <label class="dp-toggle"><input type="checkbox" v-model="draft.dispatch_adaptive_timeout" /> 自适应超时</label>
            <span class="dp-note">重试预算覆盖整次请求，0 表示继承默认</span>
          </div>
          <div class="dp-fields">
            <label>尝试次数上限<input type="number" v-model.number="draft.dispatch_max_attempts" min="0" max="10" placeholder="默认 3 次" /></label>
            <label>重试总预算 (ms)<input type="number" v-model.number="draft.dispatch_retry_budget_ms" min="0" max="300000" placeholder="继承默认策略" /></label>
            <label>图片重试预算 (ms)<input type="number" v-model.number="draft.dispatch_image_retry_budget_ms" min="0" max="300000" placeholder="继承默认策略" /></label>
            <template v-if="draft.dispatch_adaptive_timeout">
              <label>自适应下限 (ms)<input type="number" v-model.number="draft.dispatch_adaptive_timeout_min_ms" min="0" max="300000" placeholder="默认 1500" /></label>
              <label>自适应上限 (ms)<input type="number" v-model.number="draft.dispatch_adaptive_timeout_max_ms" min="0" max="300000" placeholder="默认 30000" /></label>
              <label>自适应系数<input type="number" step="any" v-model.number="draft.dispatch_adaptive_timeout_factor" min="0" max="10" placeholder="默认 2" /></label>
            </template>
          </div>
        </details>
        <details>
          <summary>
            <Icon name="cube" size="sm" aria-hidden="true" />模型重试规则
            <span>{{ draft.dispatch_model_policies?.length || 0 }} / {{ maxModelRules }} 条</span>
            <Icon name="chevronDown" size="sm" aria-hidden="true" />
          </summary>
          <p class="dp-note">从上到下采用第一条匹配的规则。可用 * 匹配任意长度，用 ? 匹配单个字符。</p>
          <div v-for="(rule, index) in draft.dispatch_model_policies" :key="index" class="dp-fields dp-model">
            <label>模型或通配符<input v-model.trim="rule.pattern" required placeholder="如 gpt-*" /></label>
            <label>尝试次数上限<input v-model.number="rule.max_attempts" type="number" min="0" max="10" placeholder="继承分组" /></label>
            <label>重试预算 (ms)<input v-model.number="rule.retry_budget_ms" type="number" min="0" max="300000" placeholder="继承分组" /></label>
            <button type="button" class="dp-link" @click="draft.dispatch_model_policies?.splice(index, 1)">移除</button>
          </div>
          <button type="button" class="dp-btn" :disabled="(draft.dispatch_model_policies?.length || 0) >= maxModelRules"
            @click="draft.dispatch_model_policies?.push({pattern:''})">＋ 添加模型规则</button>
        </details>
        <details class="dp-tuning">
          <summary>
            <Icon name="cog" size="sm" aria-hidden="true" />高级评分与恢复试探
            <span>{{ Object.keys(draft.dispatch_tuning || {}).length ? Object.keys(draft.dispatch_tuning || {}).length + ' 项自定义' : '系统默认' }}</span>
            <Icon name="chevronDown" size="sm" aria-hidden="true" />
          </summary>
          <p class="dp-note">自定义值须大于 0，留空继承系统默认。试探间隔 N 表示每 N 个请求最多分配一次机会。</p>
          <div class="dp-fields">
            <label v-for="[key, label, max, whole] in tuning" :key="key">{{ label }}
              <input type="number" :min="whole ? 1 : 0" :max="max" :step="whole ? 1 : 'any'"
                :value="draft.dispatch_tuning?.[key]" placeholder="系统默认" @input="setTuning(key, $event)" />
            </label>
          </div>
        </details>
      </fieldset>
    </form>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import Icon from '@/components/icons/Icon.vue'
import { pilotGet, pilotPut } from './api'
import PilotCompare from './PilotCompare.vue'
import { usePilotAction } from './usePilotAction'
import { type Channel, type Group, type Policy, changes, configPatch, ms, policyKeys, strategies } from './DispatchData'

const props = defineProps<{
  group: Group
  members: Channel[]
  writable: boolean
  refreshing?: boolean
  isolated?: boolean
  embedded?: boolean
  platform: string
  model: string
  legacyStrategy?: string
}>()
const example = defineModel<boolean>('example', { required: true })
const testing = defineModel<boolean>('testing', { required: true })
const version = ref(0)
const emit = defineEmits<{ saved: [] }>()
const runAction = usePilotAction()
const maxModelRules = 20
const tuning: [string, string, number, boolean?][] = [
  ['stable_first_cost_tie_quality_gap', '稳定优先评分差', 2000],
  ['balanced_cost_quality_gap', '均衡策略评分差', 2000],
  ['cost_first_degraded_quality_gap', '成本优先降级评分差', 2000],
  ['degraded_fallback_quality_gap', '降级兜底评分差', 2000],
  ['cost_first_band_relative_tolerance', '同价容差比例 (0–1)', 1],
  ['cost_first_band_quality_gap', '同价区间评分差', 2000],
  ['tie_spread_quality_gap', '轮转评分差', 2000],
  ['oauth_preference_quality_gap', 'OAuth 偏好评分差', 2000],
  ['sticky_max_absolute_premium', '会话最大绝对价差', 10],
  ['sticky_max_relative_premium', '会话最大相对价差 (0–1)', 1],
  ['unobserved_exploration_modulo', '新账号试探间隔', 4096, true],
  ['unobserved_exploration_starved_modulo', '新账号加速间隔', 4096, true],
  ['unobserved_exploration_starved_wait_ms', '加速等待 (ms)', 86400000, true],
  ['quarantined_canary_modulo', '隔离恢复试探间隔', 4096, true],
  ['quarantined_canary_starved_modulo', '恢复试探加速间隔', 4096, true]
]
const path = 'groups/' + encodeURIComponent(props.group.id) + '/config'
const loading = ref(false)
const saving = ref(false)
const error = ref('')
const message = ref('')
const before = ref<Policy>()
const draft = ref<Policy>()
const edits = computed(() => before.value && draft.value ? changes(before.value, draft.value, policyKeys) : [])
const dirty = computed(() => !!edits.value.length)
const editable = computed(() => !!(props.writable && before.value?._revision))
const locked = computed(() => !editable.value || saving.value || loading.value || props.refreshing || testing.value || example.value)
function selectStrategy(id: string) {
  if (draft.value && !locked.value) draft.value.dispatch_strategy = id
}
const otherChanges = computed(() => edits.value.some(key => key !== 'dispatch_strategy'))
const knownStrategy = computed(() => strategies.some(item => item.id === draft.value?.dispatch_strategy))
function accountName(id: string) {
  return props.members.find(row => row.id === id)?.name || '#' + id
}
const accountSummary = computed(() => {
  const value = draft.value
  if (value?.forced_account_id) return '指定 ' + accountName(value.forced_account_id)
  if (value?.preferred_account_id) return '优先 ' + accountName(value.preferred_account_id)
  return '自动选择'
})
const timingSummary = computed(() => {
  const value = draft.value
  const parts = []
  if (value?.sticky_ttl_ms) parts.push('会话 ' + ms(value.sticky_ttl_ms))
  if (value?.max_acceptable_ttft_ms) parts.push('首字 ' + ms(value.max_acceptable_ttft_ms))
  if (value?.probe_interval_seconds) parts.push('探测 ' + value.probe_interval_seconds + ' 秒')
  return parts.join(' · ') || '系统默认'
})

// SubPilot normalizes the entire policy on any PUT, including unchanged fields.
const policyWarning = computed(() => {
  const rules = draft.value?.dispatch_model_policies || []
  if (rules.length > maxModelRules) {
    return `当前有 ${rules.length} 条模型规则，调度器最多保存 ${maxModelRules} 条。为避免丢失规则，请核对并精简后再保存。`
  }
  for (const [key, label, max, whole] of tuning) {
    const value = draft.value?.dispatch_tuning?.[key]
    if (value == null) continue
    if (!(value > 0 && value <= max) || (whole && !Number.isInteger(value))) {
      return `高级评分与恢复试探的「${label}」应大于 0 且不超过 ${max}${whole ? '，仅支持整数' : ''}。留空可继承系统默认。`
    }
  }
  return ''
})
function canLeave() {
  return !saving.value && (!dirty.value || window.confirm('分组策略尚未保存，确定放弃修改？'))
}
defineExpose({ canLeave })
function missing(id?: string) {
  return !!id && !props.members.some(row => row.id === id)
}
function reset() {
  draft.value = before.value && JSON.parse(JSON.stringify(before.value))
  error.value = ''
  message.value = ''
}
function setTuning(key: string, event: Event) {
  if (!draft.value) return
  const input = event.target as HTMLInputElement
  const next = { ...draft.value.dispatch_tuning }
  if (input.value === '') delete next[key]
  else next[key] = input.valueAsNumber
  draft.value.dispatch_tuning = next
}
async function load() {
  loading.value = true
  try {
    const data = await pilotGet<Policy>(path)
    before.value = {
      ...data, forced_account_id: data.forced_account_id || '', preferred_account_id: data.preferred_account_id || '',
      dispatch_model_policies: data.dispatch_model_policies || [], dispatch_tuning: data.dispatch_tuning || {}
    }
    reset()
    return true
  } catch {
    error.value = '分组策略读取失败，请刷新后重试。'
    return false
  } finally { loading.value = false }
}
async function save() {
  if (locked.value || !draft.value || !before.value || policyWarning.value) return
  const data: Policy = JSON.parse(JSON.stringify(draft.value))
  for (const key of ['sticky_ttl_ms', 'max_acceptable_ttft_ms', 'probe_interval_seconds', 'dispatch_max_attempts',
    'dispatch_retry_budget_ms','dispatch_image_retry_budget_ms', 'dispatch_adaptive_timeout_min_ms',
    'dispatch_adaptive_timeout_max_ms','dispatch_adaptive_timeout_factor'] as const) {
    if (String(data[key]) === '') data[key] = 0
  }
  for (const rule of data.dispatch_model_policies || []) {
    if (String(rule.max_attempts) === '') rule.max_attempts = 0
    if (String(rule.retry_budget_ms) === '') rule.retry_budget_ms = 0
    if (!rule.pattern.trim()) { error.value = '请填写模型匹配规则。'; return }
    const legacy = before.value.dispatch_model_policies?.some(old => old.pattern === rule.pattern)
    if (!legacy && ['[', ']', '\\'].some(token => rule.pattern.includes(token))) {
      error.value = '新规则请使用模型名称、* 或 ?。'
      return
    }
  }
  const patch = configPatch(before.value, data, policyKeys)
  if (!patch) return
  const changingTimeout = Object.keys(patch).some(key => key.startsWith('dispatch_adaptive_timeout'))
  if (changingTimeout && data.dispatch_adaptive_timeout && (data.dispatch_adaptive_timeout_min_ms || 1500) > (data.dispatch_adaptive_timeout_max_ms || 30000)) {
    error.value = '自适应下限不能大于上限。'
    return
  }
  if (otherChanges.value && !window.confirm('保存「' + props.group.name + '」的调度策略？仅修改当前分组。')) return
  saving.value = true
  error.value = ''
  message.value = ''
  try {
    await runAction(() => pilotPut(path, patch))
    version.value++
    before.value = data
    reset()
    emit('saved')
    if (await load()) message.value = '已保存分组策略'
    else before.value = undefined
  } catch (e) {
    const failure = e as { code?: string, status?: number }
    if (failure?.code === 'STEP_UP_CANCELLED') return
    error.value = failure?.status === 422
      ? '旧配置含不兼容参数或超出范围，请核对后再保存。'
      : '未能保存策略。请核对权限和版本，刷新前保留当前草稿。'
  } finally { saving.value = false }
}
void load()
</script>
