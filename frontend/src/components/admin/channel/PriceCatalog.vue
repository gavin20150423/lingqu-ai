<template>
  <section class="price-catalog" :aria-label="tr('在线价库', 'Online catalog')">
    <div class="line sources" role="group" :aria-label="tr('报价来源', 'Price source')">
      <button v-for="item in sources" :key="item.kind" type="button"
        :aria-pressed="kind === item.kind" :data-testid="'catalog-' + item.kind" @click="changeSource(item.kind)">
        {{ item.label }}
      </button>
      <span class="unit">{{ tr('每百万 Token · 原币种数值 1∶1', 'Per 1M tokens · Original amounts 1∶1') }}</span>
    </div>
    <div v-if="customPath" class="line origin">
      <input v-model.trim="address" class="input" type="url" autocomplete="off" spellcheck="false"
        :aria-label="tr('公开站点地址', 'Public site URL')" :placeholder="'https://example.com' + customPath"
        @input="clearSource" @keydown.enter.prevent="load(1)" />
      <button type="button" class="btn btn-secondary" :disabled="loading || !address" @click="load(1)">
        {{ tr('读取价表', 'Load prices') }}
      </button>
      <span>{{ tr('只读公开 HTTPS 接口，勿填凭据', 'Public HTTPS only. Do not enter credentials.') }}</span>
    </div>
    <div v-if="!customPath || catalog" class="line filters">
      <select v-model="provider" class="input" :aria-label="tr('供应商', 'Provider')" data-testid="catalog-provider"
        :disabled="!catalog?.providers.length" @change="changeFilter()">
        <option v-for="name in catalog?.providers ?? [provider]" :key="name" :value="name">{{ name }}</option>
      </select>
      <input v-model="search" type="search" class="input" :placeholder="tr('搜索模型 ID', 'Search model ID')"
        :aria-label="tr('搜索模型 ID', 'Search model ID')" @input="changeFilter(true)" @keydown.enter.prevent="changeFilter()" />
      <button type="button" class="btn btn-secondary" data-testid="catalog-refresh" :disabled="loading" @click="load(1, true)">
        <Icon name="refresh" size="sm" />{{ tr('刷新', 'Refresh') }}
      </button>
      <span v-if="fetched">{{ tr('更新于', 'Fetched') }} {{ fetched }}</span>
    </div>

    <div v-if="error" role="alert" class="empty warning">
      {{ error }}
      <button v-if="source" type="button" class="btn btn-secondary btn-sm" @click="load(page, true)">{{ tr('重试', 'Retry') }}</button>
    </div>
    <div v-else-if="loading" role="status" class="empty">{{ tr('正在读取公开报价…', 'Loading public prices…') }}</div>
    <template v-else-if="catalog">
      <div class="line summary">
        <label>
          <input type="checkbox" data-testid="catalog-all" :checked="all" :indeterminate="partial"
            :disabled="!eligible.size" @change="togglePage" />
          {{ tr('本页可选', 'Eligible on page') }} {{ eligible.size }}
        </label>
        <label v-if="hasOptions">
          {{ tr('批选优先', 'Prefer for bulk selection') }}
          <select v-model="preferredCurrency" class="currency"><option>USD</option><option>CNY</option></select>
        </label>
        <span>{{ tr('每个模型限选一种币种 · 划线为现价', 'One currency per model · Current prices struck through') }}</span>
      </div>
      <div v-if="!rows.length" class="empty">{{ tr('没有匹配的模型', 'No matching models') }}</div>
      <div v-else class="table-wrap">
        <table>
          <thead>
            <tr>
              <th>{{ tr('模型 ID', 'Model ID') }}</th>
              <th>{{ tr('币种', 'Currency') }}</th>
              <th v-for="col in columns" :key="col.field">{{ col.label }}</th>
              <th>{{ tr('对比', 'Comparison') }}</th>
            </tr>
          </thead>
          <tbody v-for="(row, index) in rows" :key="index" :class="{ picked: isSelected(row.quote) }">
            <tr>
              <td class="model">
                <label>
                  <input type="checkbox" :disabled="!!row.issue" :checked="isSelected(row.quote)"
                    :aria-label="row.quote.model + ' ' + row.quote.currency" @change="toggle(row.quote)" />
                  <strong>{{ row.quote.model }}</strong>
                </label>
              </td>
              <td class="unit-code">{{ row.quote.currency }}</td>
              <td v-for="col in columns" :key="col.field" class="amount" :data-label="col.label">
                <del v-if="row.current?.[col.field] != null && row.current?.[col.field] !== row.quote.price[col.field]">
                  {{ amount(row.current?.[col.field]) }}
                </del>
                <span>{{ amount(row.quote.price[col.field]) }}</span>
              </td>
              <td class="state" :class="{ warning: row.issue }">
                {{ row.issue ? tr('不可导入', 'Blocked') : !row.current ? tr('新增', 'New')
                  : row.changed ? tr('价格变化', 'Changed') : tr('基础价一致', 'Same base') }}
              </td>
            </tr>
            <tr v-if="row.issue || row.offeredRule || row.currentRule" class="rules">
              <td :colspan="columns.length + 3">
                <span v-if="row.issue" class="warning">{{ row.issue }}</span>
                <span v-if="row.offeredRule" class="offer">{{ tr('来源', 'Source') }} · {{ row.offeredRule }}</span>
                <span v-if="row.currentRule">{{ tr('已有', 'Current') }} · {{ row.currentRule }}</span>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <div class="line actions">
        <span>{{ tr('共', 'Total') }} {{ catalog.total }} {{ tr('条报价', 'quotes') }}</span>
        <div v-if="pages > 1" class="line pager">
          <button type="button" class="btn btn-secondary btn-sm" :disabled="page <= 1" @click="load(page - 1)">{{ tr('上一页', 'Previous') }}</button>
          <span>{{ page }} / {{ pages }}</span>
          <button type="button" class="btn btn-secondary btn-sm" :disabled="page >= pages" data-testid="catalog-next" @click="load(page + 1)">{{ tr('下一页', 'Next') }}</button>
        </div>
        <div class="line selection">
          <span v-if="selected.size > maxPlans" role="alert" class="warning">{{ tr('每次最多 100 个模型', 'Up to 100 models per preview') }}</span>
          <span v-if="selected.size > chosenOnPage.size">{{ tr('其他页已选', 'On other pages') }} {{ selected.size - chosenOnPage.size }}</span>
          <button v-if="selected.size" class="clear" type="button" @click="selected.clear()">{{ tr('清空', 'Clear') }}</button>
          <button type="button" class="btn btn-primary" :disabled="!selected.size || selected.size > maxPlans" data-testid="catalog-select" @click="submit">
            {{ tr('预览所选', 'Preview selected') }} ({{ selected.size }})
          </button>
        </div>
      </div>
    </template>
  </section>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, shallowReactive, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { apiClient } from '@/api/client'
import type { ChannelModelPricing } from '@/api/admin/channels'
import type { PriceSource, SourceQuote } from '@/api/admin/priceCenter'
import Icon from '@/components/icons/Icon.vue'

interface CatalogPage {
  providers: string[]
  provider: string
  items: SourceQuote[]
  total: number
  fetched_at: string
}
const props = defineProps<{ entries: ChannelModelPricing[]; platform: string }>()
const emit = defineEmits<{ select: [source: PriceSource, quotes: SourceQuote[]] }>()
const { locale } = useI18n()
const tr = (zh: string, en: string) => locale?.value?.startsWith('en') ? en : zh
const sources = [
  { kind: 'basellm', label: 'BaseLLM' },
  { kind: 'models', label: 'models.dev' },
  { kind: 'openrouter', label: 'OpenRouter' },
  { kind: 'newapi', label: 'New API · pricing' },
  { kind: 'ratio', label: 'New API · ratio_config' },
] as const
const kind = ref<PriceSource['kind']>('basellm')
const address = ref('')
const customPath = computed(() => kind.value === 'newapi' ? '/api/pricing' : kind.value === 'ratio' ? '/api/ratio_config' : '')
const source = computed<PriceSource | null>(() => {
  if (!customPath.value) return { kind: kind.value }
  // The backend attaches the fixed endpoint. Never forward URL userinfo, tokens or arbitrary paths.
  const raw = address.value
  if (raw.length > 320 || !/^https:\/\/[a-z0-9.-]+(:443)?(\/[a-z_/]+|\/)?$/i.test(raw)) return null
  try {
    const url = new URL(raw)
    if (url.pathname !== '/' && url.pathname !== customPath.value) return null
    if (!/^([a-z0-9-]+\.)+[a-z][a-z0-9-]+$/.test(url.hostname) ||
      /\.(localhost|local|internal|home\.arpa|onion)$/.test(url.hostname)) return null
    return { kind: kind.value, url: url.origin }
  } catch {
    return null
  }
})
const catalog = shallowRef<CatalogPage>()
const provider = ref('deepseek')
const search = ref('')
const page = ref(1)
const pages = computed(() => Math.ceil((catalog.value?.total ?? 0) / 30))
const loading = ref(false)
const error = ref('')
const fetched = computed(() => {
  const at = Date.parse(catalog.value?.fetched_at ?? '')
  return Number.isFinite(at) ? new Date(at).toLocaleString(tr('zh-CN', 'en-US')) : ''
})
const columns = computed(() => [
  { field: 'input_price', label: tr('输入', 'Input') },
  { field: 'output_price', label: tr('输出', 'Output') },
  { field: 'cache_read_price', label: tr('缓存命中', 'Cache read') },
  { field: 'cache_write_price', label: tr('缓存写入', 'Cache write') },
  { field: 'cache_write_1h_price', label: tr('写入 1h', 'Write 1h') },
] as const)
const numberFormat = computed(() => new Intl.NumberFormat(tr('zh-CN', 'en-US'), { maximumFractionDigits: 6 }))
function amount(price?: number | null) {
  return price == null || !Number.isFinite(price) ? '—' : numberFormat.value.format(price * 1e6)
}
function ruleText(entry?: ChannelModelPricing) {
  const rules: string[] = []
  const time = entry?.time_pricing
  if (time?.periods?.length) {
    const clock = (v: string) => v.length === 8 && v.endsWith(':00') ? v.slice(0, 5) : v
    const periods = time.periods.map(p => clock(p.start_time) + '–' + clock(p.end_time) + ' ×' + p.multiplier)
    rules.push([tr('峰谷', 'Peak hours'), time.timezone, time.weekdays_only ? tr('周一至五', 'Mon–Fri') : tr('每天', 'Daily'), ...periods].join(' '))
  }
  if (entry?.intervals?.length) {
    const tiers = entry.intervals.map(t => t.max_tokens == null
      ? '> ' + numberFormat.value.format(t.min_tokens)
      : '(' + numberFormat.value.format(t.min_tokens) + ', ' + numberFormat.value.format(t.max_tokens) + ']')
    rules.push(tr('阶梯', 'Tiers') + ' ' + tiers.join(' '))
  }
  return rules.join(' · ')
}
function issueText(code: string) {
  switch (code) {
    case 'wildcard': return tr('匹配已有通配规则', 'Existing wildcard rule')
    case 'mode': return tr('已有非 Token 计费规则', 'Existing non-token billing rule')
    case 'tiers': return tr('阶梯规则无法导入', 'Unsupported pricing tiers')
    case 'schedule': return tr('分时规则无法导入', 'Unsupported time windows')
    case 'reasoning': return tr('推理单独计价', 'Reasoning priced separately')
    case 'duplicate': return tr('来源报价重复', 'Duplicate source quote')
    case 'amount': return tr('缺少有效单价', 'Missing or invalid price')
    default: return tr('来源计费方式不支持', 'Unsupported source pricing')
  }
}
// Match the channel cache's normalization for Claude version aliases.
function key(model: string) {
  const id = model.trim().toLowerCase()
  return id.startsWith('claude-') ? id.replace(/\./g, '-') : id
}
const entries = computed(() => props.entries.filter(e => !e.platform || e.platform === props.platform))
const rows = computed(() => (catalog.value?.items ?? []).map(quote => {
  const model = key(quote.model)
  const current = entries.value.find(entry => entry.models.some(m => key(m) === model))
  const wildcard = entries.value.some(entry => entry.models.some(m => key(m).endsWith('*') && model.startsWith(key(m).slice(0, -1))))
  const conflict = wildcard ? 'wildcard' : current?.billing_mode && current.billing_mode !== 'token' ? 'mode' : ''
  const reason = quote.issue || conflict
  const changed = current && columns.value.some(c => quote.price[c.field] != null && current[c.field] !== quote.price[c.field])
  return { quote, current, changed, issue: reason ? issueText(reason) : '',
    currentRule: ruleText(current), offeredRule: ruleText(quote.price) }
}))

const preferredCurrency = ref('USD')
const maxPlans = 100
const selected = shallowReactive(new Map<string, SourceQuote>())
const eligible = computed(() => {
  const choices = new Map<string, SourceQuote>()
  for (const { quote, issue } of rows.value) {
    if (issue) continue
    const id = key(quote.model)
    if (!choices.has(id) || quote.currency === preferredCurrency.value) choices.set(id, quote)
  }
  return choices
})
const hasOptions = computed(() => rows.value.filter(row => !row.issue).length > eligible.value.size)
const chosenOnPage = computed(() => new Set(rows.value.filter(row => !row.issue && isSelected(row.quote)).map(row => key(row.quote.model))))
const all = computed(() => eligible.value.size > 0 && chosenOnPage.value.size === eligible.value.size)
const partial = computed(() => chosenOnPage.value.size > 0 && !all.value)
function isSelected(q: SourceQuote) {
  const picked = selected.get(key(q.model))
  return picked?.model === q.model && picked?.currency === q.currency
}
function toggle(q: SourceQuote) {
  if (isSelected(q)) selected.delete(key(q.model))
  else selected.set(key(q.model), q)
}
function togglePage() {
  const remove = all.value
  const kept = chosenOnPage.value
  for (const [id, quote] of eligible.value) {
    if (remove) selected.delete(id)
    else if (!kept.has(id)) selected.set(id, quote)
  }
}
function submit() {
  if (source.value && !error.value && !loading.value && selected.size && selected.size <= maxPlans) {
    emit('select', source.value, [...selected.values()])
  }
}
watch([() => props.platform, () => props.entries], () => selected.clear(), { deep: true })

let request: AbortController | undefined
let timer: ReturnType<typeof setTimeout> | undefined
function cancel() {
  clearTimeout(timer)
  request?.abort()
  request = undefined
  loading.value = false
}
function clearSource() {
  cancel()
  catalog.value = undefined
  provider.value = customPath.value ? '' : 'deepseek'
  search.value = ''
  error.value = ''
  page.value = 1
  selected.clear()
}
function changeSource(next: PriceSource['kind']) {
  if (kind.value === next) return
  kind.value = next
  address.value = ''
  clearSource()
  if (!customPath.value) void load(1)
}
function changeFilter(debounce = false) {
  cancel()
  selected.clear()
  error.value = ''
  loading.value = true
  if (debounce) timer = setTimeout(() => void load(1), 300)
  else void load(1)
}
function catalogError(reason?: string) {
  switch (reason) {
    case 'PRICE_SOURCE_BUSY': return tr('短时间内切换的站点过多，请稍后重试。', 'Too many different sites. Try again shortly.')
    case 'PRICE_SOURCE_TIMEOUT': return tr('读取价库超时，请稍后重试。', 'The source timed out. Retry shortly.')
    case 'PRICE_SOURCE_FORMAT': return tr('价表为空、格式不匹配或超限，请核对来源类型。', 'Empty, invalid or oversized catalog. Check the source type.')
    case 'PRICE_SOURCE_INVALID':
    case 'PRICE_SOURCE_UNAVAILABLE': return tr('请确认该 HTTPS 接口支持匿名访问且无需跳转。', 'Check that the HTTPS endpoint allows anonymous access without redirects.')
    default: return tr('无法读取价库，请检查来源或稍后重试。', 'Cannot load prices. Check the source or retry later.')
  }
}
async function load(nextPage: number, refresh = false) {
  cancel()
  if (!source.value) {
    error.value = tr('请输入公开 HTTPS 域名或对应接口地址，不能包含凭据、参数或片段。', 'Use a public HTTPS domain or endpoint without credentials, query or fragment.')
    return
  }
  if (refresh) selected.clear()
  const op = new AbortController()
  request = op
  loading.value = true
  page.value = nextPage
  error.value = ''
  try {
    const { data } = await apiClient.post<CatalogPage>('/admin/price-center/catalog', {
      source: source.value, provider: provider.value, search: search.value.trim(), page: nextPage, refresh,
    }, { signal: op.signal })
    if (request !== op) return
    if (catalog.value && (catalog.value.provider !== data.provider || catalog.value.fetched_at !== data.fetched_at)) selected.clear()
    provider.value = data.provider
    catalog.value = data
  } catch (cause) {
    if (request === op) error.value = catalogError((cause as { reason?: string })?.reason)
  } finally {
    if (request === op) loading.value = false
  }
}
onBeforeUnmount(cancel)
void load(1)
</script>

<style scoped>
.price-catalog { container-type:inline-size; color:var(--adm-text); font-size:13px; font-variant-numeric:tabular-nums }
.line,.price-catalog label { display:flex; align-items:center; gap:8px }
.line { flex-wrap:wrap }
.price-catalog label { cursor:pointer; min-width:0 }
.price-catalog input[type=checkbox] { width:14px; height:14px; flex:none; accent-color:var(--adm-action); margin:0 }
.sources { border-bottom:1px solid var(--adm-line); gap:6px 15px }
.sources button { color:var(--adm-muted); font-weight:550; padding:8px 2px; border-bottom:2px solid transparent }
.sources [aria-pressed=true],.sources button:hover { color:var(--adm-accent); border-bottom-color:currentColor }
.unit,.selection { margin-left:auto }
.unit,.origin,.filters,.summary,.actions,.empty,.rules td,del { color:var(--adm-muted); font-size:12px }
.filters,.origin,.summary,.actions { margin-top:12px; gap:8px 12px }
.filters .input,.origin .input { min-width:0; padding-inline:10px }
.filters select { flex:0 1 180px }
.filters input,.origin input { flex:1 1 210px }
.summary span { margin-left:auto }
.currency { color:var(--adm-accent); background:var(--adm-surface); border:1px solid var(--adm-line); border-radius:5px; padding:2px 4px }
.empty { display:flex; justify-content:center; align-items:center; gap:10px; padding:42px 8px }
.table-wrap { margin-top:10px; max-height:54vh; overflow:auto; border:1px solid var(--adm-line); border-radius:8px }
table { width:100%; text-align:left; border-collapse:separate; border-spacing:0 }
th,td { padding:10px 12px; overflow-wrap:anywhere }
th { position:sticky; top:0; background:var(--adm-raised); color:var(--adm-muted); font-weight:500; font-size:12px; z-index:1 }
tbody + tbody tr:first-child td { border-top:1px solid var(--adm-line) }
tbody:hover { background:var(--adm-hover) }
tbody.picked { background:var(--adm-selected) }
.model { width:30% }
.model strong { font-weight:550 }
.unit-code,.state { white-space:nowrap; font-size:12px }
.unit-code { color:var(--adm-muted) }
.state,.offer,.clear { color:var(--adm-accent) }
.warning { color:light-dark(#9c5113,#ffbd77) }
del { margin-right:6px }
.rules td { padding:0 12px 9px 34px }
.rules span { display:inline-block; margin-right:14px }
@container (max-width:860px) {
  .unit,.summary span { margin:0 }
  .filters select,.filters input { flex:1 1 125px }
  .sources { gap:3px 10px; padding-bottom:6px }
  .sources button { padding-block:5px }
  thead { display:none }
  table,tbody,.rules,.rules td { display:block }
  tbody { padding:10px }
  tbody + tbody { border-top:1px solid var(--adm-line) }
  tbody + tbody tr:first-child td { border-top:none }
  tr:first-child { display:grid; grid-template-columns:repeat(5,minmax(0,1fr)); gap:8px 5px; align-items:center }
  td { padding:0 }
  .model { width:auto; grid-column:1/4 }
  .state { grid-area:1/5; white-space:normal; text-align:right }
  .unit-code { justify-self:end }
  .amount { font-size:12px; align-self:start }
  .amount::before { content:attr(data-label); display:block; font-size:11px; color:var(--adm-muted) }
  .rules td { padding:6px 0 0 }
}
@container (max-width:460px) {
  .filters select { flex-basis:100% }
  .actions .selection { width:100%; justify-content:flex-end }
  .amount del { display:block }
}
</style>
