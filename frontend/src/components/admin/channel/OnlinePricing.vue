<template>
  <section class="online" data-testid="online-pricing">
    <div class="line top">
      <span>{{ channel || tr('新渠道','New channel') }} · {{ platformLabel(platform) }}</span>
      <span class="unit">USD / CNY &nbsp; 1∶1 &nbsp; · &nbsp; {{ tr('每百万 Token','Per 1M tokens') }}</span>
    </div>
    <div class="line sources">
      <button v-for="(item, key) in catalogs" :key="key" type="button" :data-testid="'source-' + key"
        :aria-pressed="source === key" @click="changeSource(key)">
        {{ item.label }} <small v-if="key === 'basellm'">New API {{ tr('预设同源','preset source') }}</small>
      </button>
      <span class="spacer"/>
      <a :href="catalogs[source].url" target="_blank" rel="noopener noreferrer">{{ tr('原始数据','Raw data') }} ↗</a>
      <button type="button" :disabled="loading" class="refresh" @click="load(true)">
        <Icon name="refresh" size="sm" :class="{ 'animate-spin': loading }"/>
        {{ tr('刷新','Refresh') }}
      </button>
    </div>
    <div v-if="loading || failed" class="empty" role="status">
      <template v-if="loading">{{ tr('正在获取公开价表…','Fetching public prices…') }}</template>
      <template v-else>
        {{ tr('暂时无法获取该价表。可以切换来源或返回手动配置。','Price source unavailable. Switch source or go back to manual pricing.') }}
        <button class="btn btn-secondary" type="button" @click="load(true)">{{ tr('重试','Retry') }}</button>
      </template>
    </div>
    <template v-else-if="catalog">
      <div class="filters">
        <select class="input" :aria-label="tr('供应商','Provider')" v-model="vendor" data-testid="rate-vendor">
          <option v-for="[id,label] in available" :key="id" :value="id">{{ label }} · {{ id }}</option>
        </select>
        <select class="input" :aria-label="tr('原始币种','Source currency')" v-model="currency" data-testid="rate-currency">
          <option v-for="unit in currencies" :key="unit" :value="unit">{{ unit === 'USD' ? tr('美元原价','US dollar') : tr('人民币原价','Chinese yuan') }} · {{ unit }}</option>
        </select>
        <input class="input" type="search" v-model="search" :placeholder="tr('搜索模型 ID','Search model ID')" :aria-label="tr('搜索模型 ID','Search model ID')"/>
        <label><input type="checkbox" v-model="boundOnly"/>{{ tr('只看已有','Existing only') }}</label>
      </div>
      <div class="line meta">
        <span>{{ shown.length }} {{ tr('个模型','models') }} · {{ tr('获取于','Fetched') }} {{ new Date(catalog.fetched).toLocaleTimeString() }}</span>
        <span>{{ tr('按原价数字填入，不换汇。划线为当前价格。在价格中心确认保存后生效。','No currency conversion. Crossed-out values are current rates. Confirm in Price Center to apply.') }}</span>
      </div>
      <div v-if="peak" class="line peak">
        <Icon name="clock" size="sm"/>
        <strong>{{ tr('北京时间','Beijing') }} · {{ tr('周一至五','Mon–Fri') }}</strong>
        <span v-for="w in peak.windows" :key="w.start">{{ w.start }}–{{ w.end }}</span>
        <b>×{{ peak.multiple }}</b>
        <span>{{ tr('其余时段按谷价，未排除法定节假日','Base rates otherwise, including weekday holidays in peak windows') }}</span>
      </div>
      <div class="list">
        <div class="grid header">
          <label><input type="checkbox" :checked="all" :indeterminate="partial" :disabled="!selectable.length"
            @change="toggleVisible" :aria-label="tr('选择可用项','Select eligible rows')"/>{{ tr('模型 ID','Model ID') }}</label>
          <span v-for="col in columns" :key="col.key">{{ col.label }}</span>
          <span>{{ tr('规则','Rule') }}</span>
          <span>{{ tr('状态','Status') }}</span>
        </div>
        <div v-for="r in shown" :key="r.offer.id" class="group" :class="{picked:chosen.includes(r.offer.id)}">
          <div class="grid row">
            <label class="model">
              <input type="checkbox" :value="r.offer.id" v-model="chosen" :disabled="!r.price || r.same"/>
              <b>{{ r.model }}</b>
            </label>
            <div v-for="col in columns" :key="col.key" class="value">
              <small>{{ col.label }}</small>
              <del v-if="r.entry && r.price && differs(r.entry[col.field], r.price[col.field])">{{ format(r.entry[col.field]) }}</del>
              <span>{{ format(r.offer.rates[col.key]) }}</span>
            </div>
            <span class="rule">
              {{ r.offer.schedule ? tr('峰谷','Peak') : r.localPeak ? tr('本站峰谷','Local peak') : r.entry?.time_pricing.periods.length ? tr('保留分时','Keep hours') : r.offer.tiers.length ? tr('阶梯','Tiered') : tr('全天','Flat') }}
            </span>
            <span class="state" :class="{warn:r.issue || (r.entry && !r.same), muted:r.same}">
              {{ r.issue ? tr('需核对','Review') : r.same ? tr('相同','Same') : r.entry ? tr('更新','Update') : tr('新增','New') }}
            </span>
          </div>
          <div v-if="r.issue" class="detail warn">{{ issueLabel(r.issue) }}</div>
          <template v-else>
            <div v-if="r.offer.schedule || r.localPeak" class="detail">
              <span v-if="!peak && r.price">{{ hours(r.price) }} · </span>
              {{ tr('峰价','Peak') }} · {{ columns.map(c => formatScaled(r.offer.rates[c.key], r.offer.schedule?.multiple ?? 2)).join(' / ') }}
            </div>
            <div v-else-if="r.entry?.time_pricing.periods.length" class="detail">{{ hours(r.entry) }}</div>
            <div v-for="tier in r.offer.tiers" :key="tier.above" class="detail">
              &gt; {{ tier.above.toLocaleString() }} Token · {{ columns.map(c => format(tier[c.key])).join(' / ') }}
            </div>
            <div v-if="r.entry && r.offer.schedule && !r.same" class="detail">
              {{ tr('原时段','Previous hours') }} · {{ hours(r.entry) }}
            </div>
          </template>
        </div>
        <div class="empty" v-if="!shown.length">{{ tr('没有匹配的模型','No matching models') }}</div>
      </div>
      <p class="footnote">{{ tr('仅同步文本 Token 价格。缺失项（—）保留原值或系统默认，已有阶梯、通配及非 Token 规则需单独处理。','Text token pricing only. Missing fields (—) retain existing rates or defaults. Edit existing tiers, wildcards and non-token rules separately.') }}</p>
      <p v-if="hasLocalPeak" class="footnote">{{ tr('该来源未提供峰谷时段。新建的 DeepSeek 价卡套用本站双高峰，已有时段保持不变。','Source has no windows. New DeepSeek cards use site peak hours. Existing hours are preserved.') }}</p>
      <p v-if="unlisted.length" class="footnote">{{ tr('当前来源未匹配，保持不变','No exact match, unchanged') }} · {{ unlisted.join('、') }}</p>
      <p v-for="g in risks" :key="g.name" class="warn">
        {{ g.name }} · <template v-if="g.shadowed.length">{{ tr('分组价优先','Group override') }} {{ g.shadowed.join('、') }}</template>
        <template v-if="g.peak">{{ tr('分组另有高峰倍率','Group peak multiplier') }} ×{{ g.peak }}</template>
      </p>
    </template>
    <div class="line actions">
      <button type="button" class="btn btn-secondary" @click="emit('back')">{{ tr('返回手动配置','Back to presets') }}</button>
      <span class="spacer"/>
      <label v-if="chosen.length">
        <input type="checkbox" v-model="ack" data-testid="verify-online"/>
        {{ tr('已核对','Reviewed') }} {{ currency }} · {{ chosen.length }} {{ tr('项','items') }}
        <span v-if="hiddenCount">({{ hiddenCount }} {{ tr('项已隐藏','hidden') }})</span>
      </label>
      <span v-else>{{ tr('勾选需要新增或更新的模型','Select models to add or update') }}</span>
      <button v-if="hiddenCount" type="button" class="btn btn-secondary" @click="search = ''; boundOnly = false">{{ tr('清除筛选','Clear filters') }}</button>
      <button type="button" class="btn btn-primary" data-testid="apply-online" :disabled="!ack || !result || !!hiddenCount"
        @click="apply">{{ tr('填入渠道草稿','Apply to draft') }}</button>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { AdminGroup } from '@/types'
import Icon from '@/components/icons/Icon.vue'
import { platformLabel } from '@/utils/platformColors'
import { baseSchedule, groupConflicts, priceText, type PricingPreset } from './domesticPricing'
import { catalogs, compareOffer, fetchCatalog, mergeOffers, vendors, type Catalog, type Currency, type Source } from './onlinePricing'
import type { PricingFormEntry } from './types'

const props = defineProps<{ entries: PricingFormEntry[]; groups: AdminGroup[]; preset: PricingPreset; channel:string; platform:string }>()
const emit = defineEmits<{ back: []; apply: [entries: PricingFormEntry[]] }>()
const { locale } = useI18n()
function tr(zh:string, en:string) { return locale?.value?.startsWith('en') ? en : zh }
const columns = [
  { key:'input', field:'input_price', label:tr('输入未命中','Input') },
  { key:'output', field:'output_price', label:tr('输出','Output') },
  { key:'read', field:'cache_read_price', label:tr('缓存命中','Cache hit') },
  { key:'write', field:'cache_write_price', label:tr('缓存写入','Cache write') }
] as const
const source = ref<Source>('basellm')
const vendor = ref<string>(({ zhipu:'zai', kimi:'moonshotai', minimax:'minimax', deepseek:'deepseek', custom:'deepseek' })[props.preset])
const currency = ref<Currency>('USD')
const search = ref('')
const boundOnly = ref(false)
const chosen = ref<string[]>([])
const ack = ref(false)
const catalog = shallowRef<Catalog>()
const failed = ref(false)
const loading = ref(false)
const available = computed(() => vendors.filter(([id]) => catalog.value?.providers.has(id)))
const offers = computed(() => catalog.value?.providers.get(vendor.value) ?? [])
const currencies = computed(() => [...new Set(offers.value.map(r=>r.currency))])
const rows = computed(() => offers.value.filter(o => o.currency === currency.value)
  .map(offer => ({ offer, ...compareOffer(offer, props.entries) }))
  .sort((a,b) => Number(!!b.entry) - Number(!!a.entry)))
const shown = computed(() => rows.value.filter(r => (!boundOnly.value || r.entry) &&
  r.model.toLowerCase().includes(search.value.trim().toLowerCase())))
const selected = computed(() => rows.value.filter(r => chosen.value.includes(r.offer.id)))
const selectable = computed(() => shown.value.filter(r => r.price && !r.same).map(r => r.offer.id))
const all = computed(() => !!selectable.value.length && selectable.value.every(id => chosen.value.includes(id)))
const partial = computed(() => !all.value && selectable.value.some(id => chosen.value.includes(id)))
const hiddenCount = computed(() => chosen.value.filter(id => !shown.value.some(r => r.offer.id === id)).length)
const hasLocalPeak = computed(() => shown.value.some(r => r.localPeak))
const peak = computed(() => {
  const windows = shown.value.map(r => r.offer.schedule ?? (r.localPeak ? baseSchedule('deepseek') : undefined))
  return windows.every(w => JSON.stringify(w) === JSON.stringify(windows[0])) ? windows[0] : undefined
})
const risks = computed(() => groupConflicts(props.groups, selected.value.map(r=>r.model)))
const unlisted = computed(() => vendor.value !== 'deepseek' ? [] : props.entries.flatMap(e=>e.models)
  .filter(id => /^deepseek-/i.test(id) && !rows.value.some(r=>r.model.toLowerCase() === id.toLowerCase())))
const result = computed(() => selected.value.length === chosen.value.length
  ? mergeOffers(selected.value.map(r => r.offer), props.entries) : undefined)
function toggleVisible() {
  chosen.value = all.value ? chosen.value.filter(id=>!selectable.value.includes(id)) :
    [...new Set([...chosen.value,...selectable.value])]
}
function apply() {
  if (ack.value && !hiddenCount.value && result.value) emit('apply', result.value)
}
function reset() {
  chosen.value = []
  ack.value = false
  search.value = ''
  boundOnly.value = false
}
watch([vendor, catalog], () => {
  currency.value = currencies.value.includes('USD') ? 'USD' : currencies.value[0] ?? 'USD'
  reset()
})
watch(currency, reset)
watch([chosen, risks, hiddenCount, () => props.entries], () => { ack.value = false }, {deep:true})

let request: AbortController | undefined
function changeSource(key: Source) {
  if (key === source.value) return
  source.value = key
  void load(false)
}
async function load(force: boolean) {
  request?.abort()
  const op = new AbortController()
  request = op
  const timer = window.setTimeout(() => op.abort(), 25000)
  catalog.value = undefined
  reset()
  failed.value = false
  loading.value = true
  try {
    const next = await fetchCatalog(source.value, op.signal, force)
    if (request !== op) return
    catalog.value = next
    if (!next.providers.has(vendor.value)) vendor.value = available.value[0]![0]
  } catch {
    if (request === op) failed.value = true
  } finally {
    window.clearTimeout(timer)
    if (request === op) loading.value = false
  }
}
onBeforeUnmount(() => { request?.abort(); request = undefined })
void load(false)
function issueLabel(issue:string) {
  switch(issue) {
    case 'wildcard': return tr('已有通配定价，请在原规则中编辑。','Edit the existing wildcard rule.')
    case 'advanced': return tr('已有阶梯或非 Token 价格，请在原规则中编辑。','Edit the existing tiered or non-token rule.')
    case 'tiers': return tr('包含无法直接导入的阶梯规则。','Unsupported pricing tiers.')
    case 'schedule': return tr('该分时规则无法用单一倍率表示。','Unsupported time windows or multipliers.')
    case 'reasoning': return tr('思考单独计价，请人工核对。','Reasoning has a separate price.')
    default: return tr('价格缺失、为零或格式不受支持。','Missing, zero or unsupported rates.')
  }
}
function hours(e:PricingFormEntry) {
  const t = e.time_pricing
  return t.periods.length ? t.timezone + (t.weekdays_only ? tr(' 周一至五 ',' Mon–Fri ') : tr(' 每天 ',' Daily ')) +
    t.periods.map(p=>p.start_time.slice(0,5)+'–'+p.end_time.slice(0,5)+' ×'+Number(p.multiplier)).join('、') : tr('全天','Flat')
}
function format(v:number|string|null|undefined) { return v == null || !Number.isFinite(+v) ? '—' : priceText(+v) }
function formatScaled(v:number|undefined, f:number|string) { return v == null ? '—' : format(v * +f) }
function differs(a:number|string|null|undefined, b:number|string|null|undefined) {
  return a != null && b != null && +a !== +b
}
</script>

<style scoped>
.online { color:var(--adm-text); font-size:13px; line-height:1.55; font-variant-numeric:tabular-nums }
.line,.line button,.line label,.online label,.model { display:flex; align-items:center; gap:8px }
.line { flex-wrap:wrap; gap:12px }
.top { justify-content:space-between; color:var(--adm-muted); font-size:12px }
.unit { font-variant-numeric:tabular-nums }
.sources { border-bottom:1px solid var(--adm-line); margin-top:12px; gap:14px }
.sources [aria-pressed] { padding:9px 5px; border-bottom:2px solid transparent; font-weight:600; color:var(--adm-muted) }
.sources [aria-pressed=true] { color:var(--adm-accent); border-color:currentColor }
.sources small,.rule { font-size:11px; padding:2px 6px; border-radius:5px; color:var(--adm-accent); background:var(--adm-selected) }
.sources a,.refresh { color:var(--adm-muted); font-size:12px }
.sources a:hover,.refresh:hover { color:var(--adm-accent) }
.spacer { flex:1 }
.filters { display:grid; grid-template-columns:minmax(180px,1.25fr) minmax(145px,.75fr) 1.5fr auto; gap:12px; margin:16px 0 10px; align-items:center }
.filters .input { width:100%; min-width:0; padding:7px 10px; font-size:13px; height:36px }
.online input[type=checkbox] { margin:0; width:14px; height:14px; accent-color:var(--adm-action); flex-shrink:0; cursor:pointer }
.filters label,.meta,.footnote,.detail,.actions { color:var(--adm-muted); font-size:12px }
.meta { justify-content:space-between; gap:5px }
.peak { margin-top:10px; padding:9px 12px; background:var(--adm-selected); border-radius:7px; color:var(--adm-accent); font-size:12px; gap:10px }
.peak span:last-child { color:var(--adm-muted); margin-left:auto }
.list { margin:11px 0; max-height:45vh; overflow:auto; border:1px solid var(--adm-line); border-radius:10px }
.grid { display:grid; grid-template-columns:minmax(0,2.4fr) repeat(4,minmax(0,1fr)) 78px 48px; padding:10px 14px; gap:10px; align-items:center }
.header { position:sticky; top:0; z-index:1; font-size:12px; color:var(--adm-muted); background:var(--adm-raised) }
.group { border-top:1px solid var(--adm-line) }
.group:hover { background:var(--adm-hover) }
.group.picked { background:var(--adm-selected) }
.row { padding-top:11px; padding-bottom:11px }
.row:has(+.detail) { padding-bottom:4px }
.model { min-width:0; cursor:pointer; overflow-wrap:anywhere }
.model b { font-weight:550 }
.value { display:flex; align-items:baseline; flex-wrap:wrap; gap:2px 6px; overflow-wrap:anywhere }
.value small { display:none }
del { color:var(--adm-muted); font-size:11px }
.rule { justify-self:start; white-space:nowrap }
.state { font-size:12px; color:var(--adm-accent) }
.detail { padding:0 14px 7px 36px; overflow-wrap:anywhere }
.detail + .detail { padding-top:0 }
.warn { color:light-dark(#9c5113,#ffbd77); font-size:12px }
.muted { color:var(--adm-muted) }
.footnote { margin-top:5px; overflow-wrap:anywhere }
.empty { padding:45px 10px; text-align:center; color:var(--adm-muted); display:flex; align-items:center; justify-content:center; flex-wrap:wrap; gap:10px }
.actions { padding-top:14px; border-top:1px solid var(--adm-line); margin-top:14px }
@media (max-width:820px) {
  .filters { grid-template-columns:1fr 1fr; gap:8px }
  .filters label { justify-self:end }
  .sources { gap:5px 10px }
  .sources small { display:none }
  .peak { gap:4px 8px }
  .peak span:last-child { margin-left:0 }
  .header { display:none }
  .row { grid-template-columns:repeat(4,minmax(0,1fr)); gap:6px; padding:10px }
  .model { grid-column:1/3 }
  .rule { grid-area:1/3; justify-self:end }
  .state { grid-area:1/4; justify-self:end }
  .value { flex-direction:column; gap:0; font-size:12px }
  .value small { display:block; color:var(--adm-muted); font-size:10px }
  .detail { padding:0 10px 8px; font-size:11px }
  .actions { justify-content:space-between; gap:10px }
  .actions .spacer { display:none }
  .actions label { order:-1; width:100% }
  .actions button { font-size:12px }
}
</style>
