<template>
  <div class="price-changes" data-testid="price-changes">
    <p v-if="!cards.length">{{ tr('没有价格变更', 'No price changes') }}</p>
    <article v-for="(card, i) in cards" :key="i">
      <div class="heading">
        <strong>{{ card.model }}</strong>
        <span>{{ card.platform }}</span>
        <span class="unit">{{ tr('每百万 Token', 'Per million tokens') }}</span>
      </div>
      <div v-if="card.upstream" class="upstream">{{ tr('采购模型', 'Purchase model') }} · {{ card.upstream }}</div>
      <div v-if="card.warnings.length" class="warning" role="status">{{ card.warnings.join(' · ') }}</div>
      <div class="scroll">
        <table :aria-label="card.model">
          <thead>
            <tr>
              <th scope="col">{{ tr('项目', 'Item') }}</th>
              <th v-for="label in columns" :key="label" scope="col">
                {{ label }} <small>{{ tr('原价 → 新价', 'Old → new') }}</small>
              </th>
            </tr>
          </thead>
          <tbody v-for="band in card.bands" :key="band.title">
            <tr v-if="band.title"><th class="band" colspan="3" scope="rowgroup">{{ band.title }}</th></tr>
            <tr v-for="row in band.rows" :key="row.label" :class="{ loss: row.loss }">
              <th scope="row">{{ row.label }}</th>
              <td v-for="(cell, j) in row.cells" :key="j">
                <div class="comparison">
                  <span>{{ cell.old }}</span><span aria-hidden="true">→</span>
                  <b :class="{ changed: cell.changed }">{{ cell.next }}</b>
                  <small v-if="cell.delta">{{ cell.delta }}</small>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <div v-for="slot in card.schedules" :key="slot.label" class="schedule">
        <b>{{ slot.label }} · {{ tr('分时', 'Schedule') }}</b>
        <span v-if="slot.old !== slot.next" class="prior">{{ slot.old }} → </span>
        <span>{{ slot.next }}</span>
      </div>
      <p v-if="card.schedules.length">{{ tr('时段外按原倍率 ×1 计费', 'All other times use ×1') }}</p>
    </article>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { PriceDelta } from '@/api/admin/priceCenter'
import type { ChannelModelPricing } from '@/api/admin/channels'

const props = defineProps<{ changes: PriceDelta[] }>()
const { locale } = useI18n()
const tr = (zh: string, en: string) => locale?.value?.startsWith('en') ? en : zh
const columns = computed(() => [tr('售价', 'Sale'), tr('采购价', 'Purchase')])
const fields = computed(() => [
  ['input_price', tr('输入', 'Input')],
  ['output_price', tr('输出', 'Output')],
  ['cache_read_price', tr('缓存读取', 'Cache read')],
  ['cache_write_price', tr('缓存写入', 'Cache write')],
  ['cache_write_1h_price', tr('写入 1h', 'Write 1h')],
  ['cache_write_12h_price', tr('写入 12h', 'Write 12h')]
] as const)
type Rate = number | null | undefined
type Price = ChannelModelPricing | null
const money = computed(() => new Intl.NumberFormat(tr('zh-CN', 'en-US'), { maximumFractionDigits: 6 }))
const display = (n: Rate) => n == null ? '—' : money.value.format(n * 1e6)

function compare(old: Rate, next: Rate) {
  const changed = (old ?? null) !== (next ?? null)
  let delta = ''
  if (changed && next == null) delta = tr('移除', 'Removed')
  else if (changed && old == null) delta = tr('新增', 'Added')
  else if (changed && old === 0) delta = tr('原价为 0', 'From zero')
  else if (changed && old && next != null) {
    const percent = (next / old - 1) * 100
    const value = Math.abs(percent) < 0.01 ? '<0.01' : String(+Math.abs(percent).toFixed(2))
    delta = (percent > 0 ? '+' : '−') + value + '%'
  }
  return { old: display(old), next: display(next), changed, delta }
}

function schedule(price: Price) {
  if (!price) return '—'
  const s = price.time_pricing
  if (!s?.periods?.length) return tr('全天 ×1', 'All day ×1')
  const clock = (v: string) => v.length === 8 && v.endsWith(':00') ? v.slice(0, 5) : v
  const days = s.weekdays_only ? tr('周一至周五', 'Mon–Fri') : tr('每天', 'Daily')
  return [s.timezone, days, ...s.periods.map(p =>
    clock(p.start_time) + '–' + clock(p.end_time) + ' ×' + p.multiplier
  )].join(' ')
}

function buildCard(change: PriceDelta) {
  const { before, after, old_cost: oldCost, cost } = change
  const prices = [before, after, oldCost, cost]
  const warnings: string[] = []
  if (after?.input_price == null || after?.output_price == null) warnings.push(tr('售价未配全', 'Incomplete sale price'))
  if (cost?.input_price == null || cost?.output_price == null) warnings.push(tr('采购价未配全', 'Incomplete purchase price'))

  // Align old and new breakpoints before comparing effective (min, max] prices.
  const limits = [...new Set(prices.flatMap(p => (p?.intervals ?? []).flatMap(iv =>
    iv.max_tokens == null ? [iv.min_tokens] : [iv.min_tokens, iv.max_tokens]
  )))].sort((a, b) => a - b)
  function band(title: string, lower?: number) {
    const tiers = prices.map(p => lower == null ? undefined : p?.intervals?.find(iv =>
      iv.min_tokens <= lower && (iv.max_tokens == null || lower < iv.max_tokens)))
    if (lower != null && !tiers.some(Boolean)) return []
    const rows = fields.value.flatMap(([key, label], index) => {
      const values = prices.map((p, i) => tiers[i]?.[key] ?? p?.[key])
      if (index > 1 && values.every(v => v == null)) return []
      const [prev, sale, previousCost, purchase] = values
      const loss = sale != null && purchase != null && sale < purchase
      return [{ label, loss, cells: [compare(prev, sale), compare(previousCost, purchase)] }]
    })
    return [{ title, rows }]
  }
  const bands = [
    ...band(''),
    ...limits.flatMap((low, index) => {
      const high = limits[index + 1]
      const range = high == null ? '> ' + low : '(' + low + ', ' + high + ']'
      return band(tr('上下文', 'Context') + ' ' + range + ' tokens', low)
    })
  ]
  if (bands.some(b => b.rows.some(r => r.loss))) {
    warnings.push(tr('部分单价为负毛利，未计分组、账号或分时倍率', 'Some unit prices are below cost before group, account or time multipliers'))
  }
  const schedules = columns.value.flatMap((label, i) => {
    const prev = prices[i * 2], next = prices[i * 2 + 1]
    if (!prev?.time_pricing?.periods?.length && !next?.time_pricing?.periods?.length) return []
    return [{ label, old: schedule(prev), next: schedule(next) }]
  })
  const previous = oldCost?.models?.[0], next = cost?.models?.[0]
  const model = next ?? previous
  const upstream = previous && next && previous !== next ? previous + ' → ' + next : model
  return { ...change, upstream: upstream !== change.model ? upstream : '', bands, warnings, schedules }
}
const cards = computed(() => props.changes.map(buildCard))
</script>

<style scoped>
.price-changes { display: grid; min-width: 0; gap: 10px; color: var(--adm-text); font-size: 13px; font-variant-numeric: tabular-nums }
article { min-width: 0; background: var(--adm-surface); border: 1px solid var(--adm-line); border-radius: 10px; overflow: hidden }
.heading { display: flex; align-items: center; gap: 4px 10px; flex-wrap: wrap; padding: 10px 12px; background: var(--adm-raised) }
strong, .upstream, .schedule { overflow-wrap: anywhere }
.heading span, p, .upstream, .prior, .comparison > span, small { color: var(--adm-muted); font-size: 12px }
.unit, small { margin-left: auto }
.scroll { overflow-x: auto }
table { width: 100%; border-collapse: collapse; text-align: left; white-space: nowrap }
th, td { padding: 6px 12px; border-top: 1px solid var(--adm-line) }
th, b { font-weight: 550 }
th small { margin-left: 6px; font-weight: normal }
th:first-child { width: 18% }
td { width: 41% }
.band, .changed { color: var(--adm-accent) }
.band { background: var(--adm-selected); font-size: 12px }
.comparison { display: flex; align-items: baseline; gap: 7px }
.comparison small { padding-left: 4px }
.schedule, .upstream, p, .warning { padding: 6px 12px; font-size: 12px }
.schedule { border-top: 1px solid var(--adm-line) }
.schedule b { display: inline-block; margin-right: 9px }
:global(.dark .price-changes) { --price-warning: #ffb790 }
.warning, .loss th, .loss b { color: var(--price-warning, #b1441d) }
</style>
