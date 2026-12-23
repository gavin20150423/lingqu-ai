<template>
  <BaseDialog :show="true" :title="online ? tr('在线取价', 'Online price catalog') : tr('国产模型快捷定价', 'Domestic model pricing')" :width="online ? 'extra-wide' : 'wide'" :z-index="20100" @close="emit('close')">
    <OnlinePricing v-if="online" :entries="entries" :groups="groups" :channel="channel" :platform="platform" :preset="preset"
      @back="online = false" @apply="emit('apply', $event)" />
    <div v-else class="quick" data-testid="domestic-pricing">
      <div class="context">
        <span>{{ channel || tr('新渠道', 'New channel') }}</span><span>·</span>
        <span>{{ platformLabel(platform) }}</span>
        <span class="unit">{{ tr('美元 / 人民币 1∶1 · 每百万 Token', 'USD / CNY 1:1 · per 1M tokens') }}</span>
        <button type="button" class="btn btn-secondary btn-sm" data-testid="open-online-pricing" @click="online = true">
          <Icon name="refresh" size="xs" />{{ tr('在线取价','Online prices') }}
        </button>
      </div>
      <div class="providers">
        <button v-for="p in providers" :key="p.id" type="button" :aria-pressed="preset === p.id" @click="preset = p.id">
          <PlatformIcon v-if="p.id !== 'custom'" :platform="p.id" size="sm" />
          <Icon v-else name="plus" size="sm" />{{ p.label }}
        </button>
      </div>

      <div class="rate-table">
        <div class="rate-row heading">
          <span>{{ tr('计费模型 ID', 'Billing model ID') }}</span>
          <span>{{ tr('输入未命中', 'Input miss') }}</span><span>{{ tr('输出', 'Output') }}</span><span>{{ tr('缓存命中', 'Cache hit') }}</span>
          <span>{{ tr('操作', 'Action') }}</span>
        </div>
        <div v-for="({ row, match }, i) in matched" :key="preset + i" class="line">
          <div class="rate-row" :class="{ off: !row.selected }">
            <label class="id-field">
              <input type="checkbox" v-model="row.selected" :aria-label="tr('选择', 'Select') + ' ' + row.model" />
              <input class="input" v-model="row.model" :aria-label="tr('模型 ID', 'Model ID')" :placeholder="tr('输入模型 ID', 'Model ID')" spellcheck="false" />
            </label>
            <label v-for="field in fields" :key="field.key"><span>{{ field.label }}</span>
              <input class="input" v-model="row[field.key]" inputmode="decimal" :aria-label="row.model + ' ' + field.label" :disabled="!row.selected" placeholder="—" />
            </label>
            <span class="action" :class="{ warn: row.selected && (match.issue || changed[i]) }">{{ !row.selected ? '—' : match.issue ? tr('请检查', 'Review') : !match.entry ? tr('新增', 'New') : changed[i] ? tr('更新', 'Update') : tr('相同', 'Same') }}</span>
          </div>
          <p v-if="row.selected && match.issue" class="note warn">{{ errors[match.issue] }}</p>
          <p v-else-if="row.selected && match.entry && changed[i]" class="note">
            {{ tr('原价', 'Current') }} {{ oldPrice(match.entry) }}
            <button type="button" @click="useExisting(row, match.entry)">{{ tr('沿用原单价', 'Use current rates') }}</button>
          </p>
        </div>
      </div>
      <div class="more">
        <button type="button" @click="draft.rows.push(blankRate())">+ {{ tr('添加模型', 'Add model') }}</button>
        <button type="button" @click="reset">{{ tr('重置此页', 'Reset tab') }}</button>
      </div>
      <section class="schedule">
        <div class="schedule-title">
          <label><input type="checkbox" v-model="draft.schedule.enabled" data-testid="use-peak" />
            <strong>{{ tr('峰谷计费', 'Peak pricing') }}</strong></label>
          <template v-if="draft.schedule.enabled">
            <select class="input" v-model="draft.schedule.weekdays" :aria-label="tr('生效日期','Days')">
              <option :value="true">{{ tr('周一至周五', 'Mon–Fri') }}</option>
              <option :value="false">{{ tr('每天', 'Daily') }}</option>
            </select>
            <label>{{ tr('高峰倍率', 'Peak factor') }}<input class="input factor" inputmode="decimal" v-model="draft.schedule.multiple" data-testid="peak-factor" /></label>
            <small>{{ tr('北京时间', 'Asia/Shanghai') }}</small>
          </template>
          <small v-else>{{ tr('全天使用上方单价', 'All hours use the rates above') }}</small>
        </div>
        <template v-if="draft.schedule.enabled">
          <div class="windows">
            <div v-for="(w, i) in draft.schedule.windows" :key="i" class="period">
              <input class="input" type="time" v-model="w.start" :aria-label="tr('开始','Start') + (i+1)" />
              <span>–</span>
              <input class="input" type="time" v-model="w.end" :aria-label="tr('结束','End') + (i+1)" />
              <button v-if="draft.schedule.windows.length > 1" type="button" :aria-label="tr('删除时段', 'Remove window') + (i+1)" @click="draft.schedule.windows.splice(i,1)">×</button>
            </div>
            <button type="button" @click="draft.schedule.windows.push({ start: '', end: '' })">+ {{ tr('添加时段','Add window') }}</button>
          </div>
          <p v-if="!schedule" class="warn" role="alert">{{ tr('请检查时段是否完整、重叠或跨工作日。高峰倍率须大于 1，最多两位小数。','Check missing, overlapping or overnight weekday windows. Peak factor must exceed 1 with up to two decimals.') }}</p>
          <template v-else>
            <div class="timeline" aria-hidden="true"><i v-for="p in schedule.periods" :key="p.start_time" :style="bar(p.start_time, p.end_time)" /></div>
            <div class="marks"><span v-for="h in ['00','06','12','18','24']" :key="h">{{ h }}</span></div>
            <p>{{ draft.schedule.weekdays ? tr('周末全天及其余时段按谷价，法定节假日未单独排除。', 'Weekends and all other hours use base rates. Public holidays are not excluded separately.') : tr('其余时段按谷价。', 'Other hours use base rates.') }}</p>
          </template>
        </template>
      </section>

      <div class="summary" v-if="schedule && selected.length">
        <div class="summary-head">
          <strong>{{ tr('价格预览', 'Rate preview') }}</strong>
          <span>{{ tr('输入未命中 / 输出 / 缓存命中，未含分组等倍率', 'Input miss / output / hit, before group and other multipliers') }}</span>
        </div>
        <div v-for="{row, match} in selected" :key="match.model" class="quote">
          <span>{{ match.model }}</span>
          <span>{{ schedule.periods.length ? tr('谷价','Base') : tr('全天','Flat') }}&emsp;{{ prices(row, 1) }}</span>
          <span v-if="schedule.periods.length" class="peak">{{ tr('峰价','Peak') }}&emsp;{{ prices(row, +draft.schedule.multiple) }}</span>
        </div>
      </div>
      <p class="note">
        <template v-if="preset === 'deepseek'">{{ tr('采用本站美元价表数字，不换汇。模型别名请按渠道实际 ID 勾选。','Uses the site’s USD figures without conversion. Select only IDs served by your channel.') }}
          <a href="https://api-docs.deepseek.com/quick_start/pricing/" target="_blank" rel="noopener noreferrer">{{ tr('核对官网','Check source') }} ↗</a>
        </template>
        <template v-else-if="preset !== 'custom'">{{ tr('预填值来自本站国模参考价，使用前请核对渠道报价。','These are historic site rates. Verify them with your provider.') }}</template>
        {{ tr('仅修改所选模型的三项单价和分时设置，保留其他计费项。','Only the selected rates and schedules change. Other pricing fields are preserved.') }}
      </p>
      <p v-for="item in risks" :key="item.name" class="warn">
        {{ item.name }} ·
        <template v-if="item.shadowed.length">{{ tr('分组定价优先，以下模型将跳过渠道价', 'Group pricing overrides these models') }} {{ item.shadowed.join('、') }}。</template>
        <template v-if="item.peak">{{ tr('分组另有高峰倍率','Additional group peak multiplier') }} ×{{ item.peak }}{{ schedule?.periods.length ? tr('，重叠时段倍率相乘。',' · Multipliers stack in overlapping windows.') : '' }}</template>
      </p>
      <label v-if="needsReview" class="review">
        <input type="checkbox" v-model="ack" data-testid="ack-price" />
        {{ tr('已核对以上变更和已有规则', 'I reviewed the changes and existing rules') }}
      </label>
    </div>
    <template v-if="!online" #footer>
      <span class="footer-hint">{{ tr('只写入当前页选中的模型，在价格中心确认保存后生效', 'Selected rows on this tab only. Confirm in Price Center to apply.') }}</span>
      <button type="button" class="btn btn-secondary" @click="emit('close')">{{ tr('取消','Cancel') }}</button>
      <button type="button" class="btn btn-primary" data-testid="apply-domestic" :disabled="!next || (needsReview && !ack)" @click="apply">
        {{ tr('填入草稿','Apply draft') }} · {{ selected.length }}
      </button>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { AdminGroup } from '@/types'
import BaseDialog from '@/components/common/BaseDialog.vue'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import Icon from '@/components/icons/Icon.vue'
import OnlinePricing from './OnlinePricing.vue'
import { platformLabel } from '@/utils/platformColors'
import { formTimePricingToAPI, type PricingFormEntry } from './types'
import {
  applyDrafts, blankRate, baseSchedule, groupConflicts, presetDrafts, priceText,
  pricingMatch, scheduleToForm, type PriceDraft, type PricingPreset
} from './domesticPricing'

const props = defineProps<{ channel: string; entries: PricingFormEntry[]; platform: string; groups: AdminGroup[]; startOnline?: boolean }>()
const online = ref(!!props.startOnline)
const emit = defineEmits<{ close: []; apply: [entries: PricingFormEntry[]] }>()
const { locale } = useI18n()
function tr(zh: string, en: string) { return locale?.value?.startsWith('en') ? en : zh }
const providers = [
  { id: 'deepseek', label: 'DeepSeek' }, { id: 'zhipu', label: 'GLM' }, { id: 'kimi', label: 'Kimi' },
  { id: 'minimax', label: 'MiniMax' }, { id: 'custom', label: tr('自定义','Custom') }
] as const
const fields = [
  { key: 'input', label: tr('输入未命中','Input miss') }, { key: 'output', label: tr('输出','Output') },
  { key: 'read', label: tr('缓存命中','Cache hit') }
] as const
const errors = {
  model: tr('请填写准确的模型 ID，不支持通配符。','Enter an exact model ID without wildcards.'),
  price: tr('单价需为非负数，最多 6 位小数。免费项请明确填 0。','Use nonnegative rates with up to 6 decimals. Enter 0 explicitly for free items.'),
  duplicate: tr('与已选模型重名，请取消其中一个。','Duplicate model. Deselect one row.'),
  wildcard: tr('已有通配规则覆盖该模型，请先调整原规则。','An existing wildcard covers this model. Edit it first.'),
  advanced: tr('已有阶梯或非 Token 定价，请在原规则中编辑。','Edit the existing tiered or non-token rule directly.')
}
function initial(id: PricingPreset) { return { rows: presetDrafts(id, props.entries), schedule: baseSchedule(id) } }
const preset = ref<PricingPreset>(providers.find(p => p.id === props.platform)?.id ?? 'deepseek')
const drafts = reactive(Object.fromEntries(providers.map(p => [p.id, initial(p.id)])) as Record<PricingPreset, ReturnType<typeof initial>>)
const draft = computed(() => drafts[preset.value])
const ack = ref(false)
function reset() { drafts[preset.value] = initial(preset.value) }
const matched = computed(() => draft.value.rows.map(row => ({ row, match: pricingMatch(row, props.entries, draft.value.rows) })))
const selected = computed(() => matched.value.filter(m => m.row.selected && !m.match.issue))
const schedule = computed(() => scheduleToForm(draft.value.schedule))
const next = computed(() => applyDrafts(props.entries, draft.value.rows, draft.value.schedule))
const risks = computed(() => groupConflicts(props.groups, selected.value.map(m => m.match.model)))
const changed = computed(() => matched.value.map(({ row, match: { entry } }) => {
  if (!entry || !row.selected) return false
  return entry.models.length > 1 || entry.input_price == null || entry.output_price == null || entry.cache_read_price == null ||
    +entry.input_price !== +row.input || +entry.output_price !== +row.output || +entry.cache_read_price !== +row.read ||
    JSON.stringify(formTimePricingToAPI(entry.time_pricing)) !== JSON.stringify(formTimePricingToAPI(schedule.value))
}))
const needsReview = computed(() => changed.value.some(Boolean) || risks.value.length > 0)
watch([draft, risks, preset], () => { ack.value = false }, { deep: true })
function apply() {
  if (next.value && (!needsReview.value || ack.value)) emit('apply', next.value)
}
function prices(row: PriceDraft, factor: number) {
  return [row.input, row.output, row.read].map(v => priceText(+v * factor)).join(' / ')
}
function oldPrice(entry: PricingFormEntry) {
  const rates = [entry.input_price, entry.output_price, entry.cache_read_price].map(n => n ?? tr('默认','Default')).join(' / ')
  const rule = entry.time_pricing
  if (!rule.periods.length) return rates + tr(' · 全天',' · Flat')
  return rates + ' · ' + rule.timezone + (rule.weekdays_only ? tr(' 周一至五 ', ' Mon–Fri ') : ' ') +
    rule.periods.map(p => p.start_time.slice(0,5) + '–' + p.end_time.slice(0,5) + ' ×' + Number(p.multiplier)).join('、')
}
function useExisting(row: PriceDraft, entry: PricingFormEntry) {
  row.input = entry.input_price ?? ''
  row.output = entry.output_price ?? ''
  row.read = entry.cache_read_price ?? ''
}
function bar(start: string, end: string) {
  const at = (s: string) => (+s.slice(0, 2) * 60 + +s.slice(3, 5)) / 14.4
  return { left: at(start) + '%', width: ((at(end) || 100) - at(start)) + '%' }
}
</script>

<style scoped>
.quick { font-size:13px; font-variant-numeric:tabular-nums; color:var(--adm-text); line-height:1.5 }
.context,.providers,.more,.windows,.schedule-title,.period,.review,.schedule-title label,.providers button,.id-field,.summary-head,.marks { display:flex; align-items:center; gap:8px }
.context,.more,.providers,.windows,.schedule-title,.summary-head { flex-wrap:wrap }
.context { color:var(--adm-muted); margin-bottom:12px; font-size:12px }
.unit,.schedule-title small { margin-inline-start:auto }
.providers { gap:4px; margin-bottom:14px; border-bottom:1px solid var(--adm-line) }
.providers button { border-bottom:2px solid transparent; padding:8px 12px; color:var(--adm-muted); font-weight:550 }
.providers button[aria-pressed=true] { border-color:currentColor; color:var(--adm-accent) }
.quick button:hover { color:var(--adm-accent); background:var(--adm-hover) }
.quick input[type=checkbox] { accent-color:var(--adm-action); width:14px; height:14px; flex-shrink:0; margin:0; cursor:pointer }
.quick .input { padding:6px 8px; font-size:12px; height:32px; width:100%; min-width:0; font-variant-numeric:tabular-nums }
.rate-row { display:grid; align-items:center; grid-template-columns:minmax(0,2.5fr) repeat(3,minmax(0,1fr)) 52px; gap:10px; padding:5px 10px }
.rate-table,.schedule { border:1px solid var(--adm-line); border-radius:9px; overflow:hidden }
.line { border-top:1px solid var(--adm-line) }
.heading { color:var(--adm-muted); font-size:12px; background:var(--adm-raised); padding-block:8px }
.rate-row label>span { display:none }
.off { color:var(--adm-muted) }
.off input.input { background:transparent!important; border-color:transparent!important; color:inherit!important }
.action { font-size:12px; color:var(--adm-muted) }
.more,.summary-head,.marks { justify-content:space-between }
.more { padding:8px 2px 12px }
.more button,.windows button,.note button,.note a { font-size:12px; font-weight:500; color:var(--adm-accent) }
.note,.schedule p,.summary-head span,.schedule-title small,.marks,.footer-hint { color:var(--adm-muted); font-size:12px }
.line .note { margin:0 10px 8px 32px; overflow-wrap:anywhere }
.note button { margin-left:6px }
.schedule { padding:12px 14px; background:var(--adm-raised) }
.schedule-title { gap:14px }
.schedule .input { width:auto; min-width:0 }
.schedule .factor { width:64px }
.windows { margin-top:10px; gap:16px }
.period { gap:5px }
.period button { width:20px; font-size:16px; color:var(--adm-muted) }
.timeline { position:relative; height:6px; border-radius:4px; overflow:hidden; background:var(--adm-line); margin-top:14px }
.timeline i { position:absolute; background:var(--adm-action); height:100% }
.marks { margin:4px 0; font-size:11px }
.summary { margin-top:14px }
.summary-head { margin-bottom:6px }
.quote { display:grid; grid-template-columns:1.3fr 1fr 1fr; padding:6px 0; border-top:1px solid var(--adm-line); font-size:12px; gap:10px; overflow-wrap:anywhere }
.peak { color:var(--adm-accent) }
.note,.review,.warn { margin-top:9px }
.action.warn { margin-top:0 }
.warn { color:light-dark(#a44f0b,#ffc281); font-size:12px }
.footer-hint { margin-right:auto }
@media(max-width:700px){
 .providers button { padding:6px 4px; font-size:12px; gap:4px }
 .providers :deep(svg) { display:none }
 .heading,.footer-hint { display:none }
 .line .rate-row { grid-template-columns:repeat(3,minmax(0,1fr)); gap:6px; padding:8px }
 .id-field { grid-column:1/3 }
 .action { grid-area:1/3; text-align:end }
 .rate-row label>span { display:block; font-size:11px; color:var(--adm-muted) }
 .quote { grid-template-columns:1fr; gap:2px }
 .windows,.schedule-title { gap:8px }
 .schedule .input { max-width:105px }
 .schedule-title small,.unit { margin-inline-start:0 }
 .schedule { padding:10px }
}
</style>
