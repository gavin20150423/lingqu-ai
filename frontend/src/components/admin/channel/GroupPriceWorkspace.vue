<template>
  <section class="group-prices">
    <p v-if="auth.isSimpleMode" class="pc-muted">简易模式不支持分组定价。</p>
    <p v-else-if="loading" role="status">正在读取分组…</p>
    <p v-else-if="loadError" role="alert">
      {{ loadError }} <button class="pc-link" @click="load">重试</button>
    </p>
    <p v-else-if="!groups.length" class="pc-muted">请先在分组管理创建分组。</p>
    <template v-else>
      <div class="line">
        <label>分组
          <select :value="group?.id || ''" :disabled="saving" @change="switchGroup">
            <option disabled value="">请选择分组</option>
            <option v-for="item in groups" :key="item.id" :value="item.id">
              {{ item.name }} · {{ item.platform }}{{ item.status === 'inactive' ? ' · 已停用' : '' }}
            </option>
          </select>
        </label>
        <template v-if="group">
          <span class="pc-chip">{{ group.subscription_type === 'subscription' ? '订阅' : '标准' }}</span>
          <span class="pc-muted">#{{ group.id }}</span>
          <button class="pc-link ml-auto" :disabled="saving" @click="load">重新读取</button>
          <button class="pc-btn" :disabled="saving || dirty" title="请先保存分组变更，再管理用户专属倍率" @click="showRates = true">
            用户专属倍率
          </button>
        </template>
      </div>
      <p v-if="!draft || !group" role="alert">未找到指定分组，请重新选择。</p>
      <form v-else :key="group.id" id="group-price-form" @submit.prevent="save">
        <fieldset :disabled="saving" class="sections">
          <div class="panel">
            <div class="line">
              <h3>基础计费</h3>
              <label>分组倍率 ×
                <input v-model.number="draft.rate_multiplier" data-testid="group-multiplier" type="number" step="any" min="0" required />
              </label>
              <label><input v-model="draft.long_context_pricing_enabled" type="checkbox" />长上下文计费</label>
              <label v-if="supportsFast"><input v-model="draft.free_openai_fast" type="checkbox" />{{ t('admin.groups.openaiFast.free') }}</label>
            </div>
            <template v-if="group.subscription_type === 'subscription'">
              <div class="line">
                <label><input v-model="draft.peak_rate_enabled" type="checkbox" />高峰倍率</label>
                <template v-if="draft.peak_rate_enabled">
                  <label>开始<input v-model="draft.peak_start" type="time" required /></label>
                  <label>结束<input v-model="draft.peak_end" type="time" required /></label>
                  <label>倍率 ×<input v-model.number="draft.peak_rate_multiplier" type="number" min="0" step="any" required /></label>
                  <span v-if="offPeak" class="pc-muted">低峰 {{ offPeak }} · 按系统时区</span>
                </template>
              </div>
              <p v-if="draft.peak_rate_enabled" class="pc-muted">{{ t('admin.groups.peakRate.multiplierHint') }}</p>
            </template>
            <template v-if="isProfitControlPlatform(group.platform)">
              <div class="line">
                <label><input v-model="draft.profit_control_enabled" type="checkbox" />利润控制</label>
                <template v-if="draft.profit_control_enabled">
                  <label>最低毛利率 %<input v-model.number="draft.profit_min_margin_percent" type="number" min="0" step="any" required /></label>
                  <label>安全缓冲 %<input v-model.number="draft.profit_safety_buffer_percent" type="number" min="0" step="any" required /></label>
                </template>
              </div>
              <p v-if="draft.profit_control_enabled" class="pc-muted">{{ t('admin.groups.profitControl.enabledHint') }}</p>
            </template>
          </div>
          <div class="panel">
            <div class="line">
              <h3>模型独立定价 · {{ draft.model_pricing.length }}</h3>
              <span class="pc-muted">命中后优先于渠道售价。Token 仅覆盖基础档，长上下文阶梯沿用官方预设。</span>
              <button type="button" class="pc-btn ml-auto" @click="draft.model_pricing.push(modelRow(nextRow++))">＋ 添加定价</button>
            </div>
            <PricingEntryCard
              v-for="(row, i) in draft.model_pricing" :key="row.id"
              :entry="row.form" :platform="group.platform" hide-token-intervals enable-tier-multipliers
              @update="row.form = $event" @remove="draft.model_pricing.splice(i, 1)"
            />
          </div>
          <div v-if="supportsImagePricingPlatform(group.platform)" class="panel">
            <div class="line">
              <h3>图片定价</h3>
              <span v-if="!group.allow_image_generation" class="pc-muted">此分组未启用生图</span>
              <label v-if="supportsFast && group.allow_image_generation">
                <input type="checkbox" v-model="draft.image_count_billing" />按张计费
              </label>
              <label><input type="checkbox" v-model="draft.image_rate_independent" />独立倍率</label>
              <label v-if="draft.image_rate_independent">图片倍率 ×
                <input type="number" min="0" step="any" required v-model.number="draft.image_rate_multiplier" />
              </label>
              <span v-else class="pc-muted">跟随分组有效倍率</span>
            </div>
            <div class="line">
              <label v-for="key in imageTiers" :key="key">{{ key.slice(-2).toUpperCase() }} ($/张)
                <input type="number" min="0" step="any" :name="key" v-model.number="draft[key]" :placeholder="getImagePricePlaceholder(group.platform, key)" />
                <span class="pc-muted">≈ ${{ preview(key) }}</span>
              </label>
            </div>
            <template v-if="group.platform === 'gemini' && group.allow_batch_image_generation">
              <div class="line">
                <label>批量折扣 ×<input type="number" min="0" step="any" required v-model.number="draft.batch_image_discount_multiplier" /></label>
                <label>批量冻结 ×<input type="number" min="0" step="any" required v-model.number="draft.batch_image_hold_multiplier" /></label>
              </div>
              <p class="pc-muted">{{ t('admin.groups.imagePricing.batchSectionHint') }}</p>
            </template>
          </div>
          <div v-if="supportsVideoPricingPlatform(group.platform)" class="panel">
            <div class="line">
              <h3>视频定价 · 美元 / 秒</h3>
              <label><input type="checkbox" v-model="draft.video_rate_independent" />独立倍率</label>
              <label v-if="draft.video_rate_independent">视频倍率 ×
                <input type="number" min="0" step="any" required v-model.number="draft.video_rate_multiplier" />
              </label>
              <span v-else class="pc-muted">跟随分组有效倍率</span>
            </div>
            <div class="line">
              <span class="family">分辨率基础价</span>
              <label v-for="key in videoTiers" :key="key">{{ key.split('_')[2] }}
                <input type="number" min="0" step="any" :name="key" v-model.number="draft[key]" :placeholder="getVideoPricePlaceholder(group.platform, key)" />
                <span class="pc-muted">≈ ${{ preview(key) }}</span>
              </label>
            </div>
            <div v-for="family in videoModelPriceFamilyRows(draft.video_model_prices)" :key="family.key" class="line">
              <span class="family">{{ family.label }}</span>
              <label v-for="tier in grokVideoPriceResolutions" :key="tier.key">{{ tier.label }}
                <input type="number" min="0" step="any" v-model.number="draft.video_model_prices[family.key][tier.key]" placeholder="跟随基础价" />
              </label>
            </div>
          </div>
          <div v-if="group.platform === 'openai' || group.platform === 'grok'" class="panel">
            <h3>{{ group.platform === 'openai' ? '工具' : '工具与语音' }} · 美元</h3>
            <div class="line">
              <label v-if="group.platform === 'openai'">网页搜索 / 次
                <input type="number" min="0" step="any" v-model.number="draft.web_search_price_per_call" placeholder="0.01" />
              </label>
              <template v-else>
                <label v-for="(title, key) in grokPrices" :key="key">{{ title }}
                  <input type="number" min="0" step="any" v-model.number="draft[key]" placeholder="默认价" />
                </label>
              </template>
            </div>
          </div>
          <div class="line actions">
            <span class="pc-muted">单价留空使用默认值，填 0 表示免费。预估价仅计入当前分组或独立倍率。</span>
            <button type="button" class="pc-btn ml-auto" :disabled="!dirty" @click="reset(group)">撤销修改</button>
            <button type="submit" class="pc-btn primary" :disabled="!dirty">{{ saving ? '保存中…' : '保存分组定价' }}</button>
          </div>
        </fieldset>
      </form>
      <GroupRateMultipliersModal ref="rateModal" :show="showRates" :group="group" @close="closeRates" />
    </template>
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { onBeforeRouteUpdate, useRoute, useRouter } from 'vue-router'
import { adminAPI } from '@/api/admin'
import type { AdminGroup } from '@/types'
import { useAuthStore } from '@/stores/auth'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'
import GroupRateMultipliersModal from '@/components/admin/group/GroupRateMultipliersModal.vue'
import {
  getImagePricePlaceholder, getVideoPricePlaceholder, supportsImagePricingPlatform, supportsVideoPricingPlatform,
} from '@/views/admin/groupsImagePricing'
import { isProfitControlPlatform, validateProfitControlFormState } from '@/views/admin/groupsProfitControl'
import { videoModelPriceFamilyRows, grokVideoPriceResolutions } from '@/views/admin/groupsVideoModelPricing'
import PricingEntryCard from './PricingEntryCard.vue'
import { isValidPositiveMultiplier, toNullableNumber, validateReasoningEffortMultipliers } from './types'
import {
  grokPrices, imageTiers, videoTiers, groupPriceDraft, groupPricePatch, modelRow, type GroupPriceDraft,
} from './groupPriceDraft'

const { t } = useI18n()
const auth = useAuthStore()
const app = useAppStore()
const route = useRoute()
const router = useRouter()
const groups = ref<AdminGroup[]>([])
const group = ref<AdminGroup | null>(null)
const initial = shallowRef<GroupPriceDraft>()
const draft = ref<GroupPriceDraft>()
const showRates = ref(false)
const rateModal = ref<InstanceType<typeof GroupRateMultipliersModal>>()
const saving = ref(false)
const loading = ref(false)
const loadError = ref('')
let nextRow = 0
const dirty = computed(() => JSON.stringify(initial.value) !== JSON.stringify(draft.value))
const supportsFast = computed(() => group.value?.platform === 'openai' || group.value?.platform === 'composite')
const offPeak = computed(() => {
  const { peak_start: start, peak_end: end } = draft.value!
  if (!start || !end || start >= end) return ''
  return [start !== '00:00' && '00:00–' + start, end + '–24:00'].filter(Boolean).join('、')
})

function preview(key: typeof imageTiers[number] | typeof videoTiers[number]) {
  const d = draft.value!
  const video = key.startsWith('video_')
  const base = toNullableNumber(d[key]) ?? Number(video
    ? getVideoPricePlaceholder(d.platform, key as typeof videoTiers[number])
    : getImagePricePlaceholder(d.platform, key as typeof imageTiers[number]))
  const rate = video
    ? (d.video_rate_independent ? d.video_rate_multiplier : d.rate_multiplier)
    : (d.image_rate_independent ? d.image_rate_multiplier : d.rate_multiplier)
  return Number((base * rate).toFixed(6))
}

function canLeave() {
  if (saving.value) return false
  if (showRates.value && rateModal.value?.canLeave?.() === false) return false
  return !dirty.value || window.confirm('分组定价尚未保存，确定放弃修改？')
}
defineExpose({ canLeave })

function closeRates() {
  showRates.value = false
  if (route.query.rates) void router.replace({ query: { ...route.query, rates: undefined } })
}

function reset(item?: AdminGroup) {
  group.value = item ?? null
  initial.value = item && groupPriceDraft(item)
  draft.value = item && groupPriceDraft(item)
  nextRow = item?.model_pricing?.length ?? 0
  showRates.value = false
}

function fromQuery() {
  const id = route.query.group
  reset(id ? groups.value.find(g => g.id === Number(id)) : groups.value[0])
  showRates.value = Boolean(id && group.value && route.query.rates === '1')
}

async function load() {
  if (auth.isSimpleMode || loading.value || !canLeave()) return
  loading.value = true
  loadError.value = ''
  try {
    groups.value = await adminAPI.groups.getAllIncludingInactive()
    fromQuery()
  } catch (e) {
    loadError.value = extractApiErrorMessage(e, '读取分组失败')
  } finally {
    loading.value = false
  }
}

function switchGroup(event: Event) {
  const select = event.target as HTMLSelectElement
  if (!canLeave()) {
    select.value = String(group.value?.id ?? '')
    return
  }
  reset(groups.value.find(g => g.id === Number(select.value)))
  void router.replace({ query: { ...route.query, tab: 'groups', group: select.value, rates: undefined } })
}
onBeforeRouteUpdate((to, from) =>
  to.query.tab !== 'groups' || to.query.group === from.query.group || Number(to.query.group) === group.value?.id || canLeave()
)
watch(() => route.query.group, id => {
  if (!loading.value && route.query.tab === 'groups' && Number(id) !== group.value?.id) fromQuery()
})
onMounted(load)

function validationError(d: GroupPriceDraft) {
  if (!(d.rate_multiplier > 0)) return '分组倍率必须大于 0'
  if (d.peak_rate_enabled && !offPeak.value) return '请填写高峰起止时间，结束时间须晚于开始时间'
  const profitError = validateProfitControlFormState(d)
  if (profitError) return t('admin.groups.profitControl.' + profitError)
  const base = initial.value!
  if ((base.batch_image_hold_multiplier !== d.batch_image_hold_multiplier ||
    base.batch_image_discount_multiplier !== d.batch_image_discount_multiplier) &&
    d.batch_image_hold_multiplier < d.batch_image_discount_multiplier) return '批量冻结比例不得小于折扣倍率'
  for (const { form } of d.model_pricing) {
    if (!form.models.length || form.models.some(model => !model.trim())) return '每条独立定价至少需填写一个有效模型'
    const error = validateReasoningEffortMultipliers(form.reasoning_effort_multipliers, t)
    if (error) return form.models.join(', ') + ' · ' + error
    if (![form.fast_multiplier, form.flex_multiplier, form.ultrafast_multiplier].every(isValidPositiveMultiplier)) {
      return form.models.join(', ') + ' · 服务档位倍率必须大于 0'
    }
  }
}

async function save() {
  const current = group.value
  const data = draft.value
  if (!current || !data || !initial.value || !dirty.value || saving.value || auth.isSimpleMode) return
  const error = validationError(data)
  if (error) return app.showError(error)
  const patch = groupPricePatch(initial.value, data)
  if (!Object.keys(patch).length) return reset(current)
  if (!window.confirm('确认更新「' + current.name + '」的分组定价？保存后将用于后续请求。')) return
  saving.value = true
  try {
    const latest = await adminAPI.groups.getById(current.id)
    if (latest.updated_at !== current.updated_at || JSON.stringify(groupPriceDraft(latest)) !== JSON.stringify(initial.value)) {
      return app.showError('分组已被修改，请重新读取后再编辑')
    }
    const versionedPatch = { ...patch, expected_updated_at: current.updated_at }
    const updated = await adminAPI.groups.update(current.id, versionedPatch)
    groups.value = groups.value.map(item => item.id === updated.id ? updated : item)
    reset(updated)
    app.showSuccess('已保存分组定价')
  } catch (e) {
    app.showError(extractApiErrorMessage(e, '保存分组定价失败'))
  } finally {
    saving.value = false
  }
}
</script>

<style scoped>
.group-prices, .sections, .panel { display:grid; grid-template-columns:minmax(0,1fr); gap:14px; min-width:0; font-size:13px }
.group-prices { color:var(--adm-text) }
.pc-muted { font-size:12px; color:var(--adm-muted) }
.pc-chip { border-radius:5px; padding:3px 7px; font-size:12px; color:var(--adm-accent); background:var(--adm-selected) }
.pc-link { color:var(--adm-accent); font-weight:550 }
.pc-link:hover { text-decoration:underline }
.pc-btn { height:34px; padding:0 11px; border:1px solid var(--adm-line); border-radius:7px; color:var(--adm-text); background:var(--adm-surface) }
.pc-btn:hover:not(:disabled) { background:var(--adm-hover) }
.pc-btn.primary { background:var(--adm-accent); color:var(--adm-surface); border-color:transparent; font-weight:600 }
.pc-btn.primary:hover:not(:disabled) { background:var(--adm-accent); filter:brightness(.92) }
button:disabled { opacity:.5; cursor:not-allowed }
input[type=checkbox] { accent-color:var(--adm-accent) }
.line, .line label { display:flex; flex-wrap:wrap; align-items:center; gap:10px 18px }
.line label { gap:7px }
.line select, .line input:not([type=checkbox]) { height:34px; padding:0 10px; border-radius:7px; border:1px solid var(--adm-line); background:var(--adm-surface); color:var(--adm-text); font-size:13px }
.line select { max-width:min(70vw, 380px) }
.line input[type=number] { width:104px }
.panel, .actions { padding:16px; border:1px solid var(--adm-line); border-radius:10px; background:var(--adm-surface) }
.panel h3 { font-weight:650; font-size:14px }
.family { width:180px; overflow-wrap:anywhere }
.actions { position:sticky; bottom:8px; z-index:4; box-shadow:0 4px 16px #0000000a }
</style>
