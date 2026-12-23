import type { Channel, ChannelModelPricing, UpdateChannelRequest, AccountStatsPricingRule } from '@/api/admin/channels'
import type { AdminGroup } from '@/types'
import { apiIntervalsToForm, apiTimePricingToForm, formIntervalsToAPI, formReasoningEffortMultipliersToAPI, formTimePricingToAPI, mTokToPerToken, perTokenToMTok, type PricingFormEntry } from './types'

export type PriceEntry = PricingFormEntry & { sourceIndex?: number; rulePlatform?: string }
export interface FormPricingRule {
  sourceIndex?: number
  name: string
  group_ids: number[]
  account_ids: number[]
  pricing: PriceEntry[]
}

export function rulePlatform(rule: AccountStatsPricingRule, groups: AdminGroup[]) {
  return rule.pricing?.find(p => p.platform)?.platform ||
    rule.group_ids?.map(id => groups.find(g => g.id === id)?.platform).find(p => p && p !== 'composite') ||
    'anthropic'
}

export function toPriceEntry(p: ChannelModelPricing, sourceIndex: number): PriceEntry {
  return {
    sourceIndex,
    rulePlatform: p.platform,
    models: [...(p.models || [])],
    billing_mode: p.billing_mode || 'token',
    input_price: perTokenToMTok(p.input_price),
    output_price: perTokenToMTok(p.output_price),
    cache_write_price: perTokenToMTok(p.cache_write_price),
    cache_write_1h_price: perTokenToMTok(p.cache_write_1h_price),
    cache_write_12h_price: perTokenToMTok(p.cache_write_12h_price),
    cache_read_price: perTokenToMTok(p.cache_read_price),
    fast_multiplier: p.fast_multiplier,
    flex_multiplier: p.flex_multiplier,
    ultrafast_multiplier: p.ultrafast_multiplier,
    reasoning_effort_multipliers: p.reasoning_effort_multipliers ? { ...p.reasoning_effort_multipliers } : null,
    image_input_price: perTokenToMTok(p.image_input_price),
    image_output_price: perTokenToMTok(p.image_output_price),
    per_request_price: p.per_request_price,
    intervals: apiIntervalsToForm(p.intervals || []),
    time_pricing: apiTimePricingToForm(p.time_pricing)
  }
}

function serialize(entry: PriceEntry, platform: string): ChannelModelPricing {
  return {
    platform: entry.rulePlatform || platform,
    models: entry.models,
    billing_mode: entry.billing_mode,
    input_price: mTokToPerToken(entry.input_price),
    output_price: mTokToPerToken(entry.output_price),
    cache_write_price: mTokToPerToken(entry.cache_write_price),
    cache_write_1h_price: mTokToPerToken(entry.cache_write_1h_price),
    cache_write_12h_price: mTokToPerToken(entry.cache_write_12h_price),
    cache_read_price: mTokToPerToken(entry.cache_read_price),
    fast_multiplier: entry.fast_multiplier != null && entry.fast_multiplier !== '' ? Number(entry.fast_multiplier) : null,
    flex_multiplier: entry.flex_multiplier != null && entry.flex_multiplier !== '' ? Number(entry.flex_multiplier) : null,
    ultrafast_multiplier: entry.ultrafast_multiplier != null && entry.ultrafast_multiplier !== '' ? Number(entry.ultrafast_multiplier) : null,
    reasoning_effort_multipliers: formReasoningEffortMultipliersToAPI(entry.reasoning_effort_multipliers),
    image_input_price: mTokToPerToken(entry.image_input_price),
    image_output_price: mTokToPerToken(entry.image_output_price),
    per_request_price: entry.per_request_price != null && entry.per_request_price !== '' ? Number(entry.per_request_price) : null,
    intervals: formIntervalsToAPI(entry.intervals || []),
    time_pricing: formTimePricingToAPI(entry.time_pricing)
  }
}

export function createPriceSection(channel: Channel, platform: string, groups: AdminGroup[]) {
  const ids = (channel.group_ids || []).filter(id =>
    groups.some(g => g.id === id && (g.platform === platform || g.platform === 'composite')))
  return {
    platform,
    group_ids: ids,
    model_pricing: (channel.model_pricing || []).map(toPriceEntry).filter(p => (p.rulePlatform || 'anthropic') === platform),
    account_stats_pricing_rules: (channel.account_stats_pricing_rules || []).flatMap((rule, sourceIndex): FormPricingRule[] =>
      rulePlatform(rule, groups) !== platform ? [] : [{
        sourceIndex,
        name: rule.name || '',
        group_ids: [...(rule.group_ids || [])],
        account_ids: [...(rule.account_ids || [])],
        pricing: (rule.pricing || []).map(toPriceEntry)
      }])
  }
}
export type PlatformSection = ReturnType<typeof createPriceSection>

const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b)

// A price list is replaced as a whole by the legacy API. Start with the raw
// record so converting an untouched value to a per-million display unit and
// back never loses precision, drops an unknown field or normalizes a null.
function mergeFields<T extends object>(raw: T, before: T, after: T): T {
  const result = { ...raw }
  for (const key of Object.keys(after) as (keyof T)[]) {
    if (!same(before[key], after[key])) result[key] = after[key]
  }
  return result
}

function priceValue(entry: PriceEntry, list: ChannelModelPricing[], platform: string) {
  const updated = serialize(entry, platform)
  if (entry.sourceIndex == null) return updated
  const raw = list[entry.sourceIndex]
  const original = serialize(toPriceEntry(raw, entry.sourceIndex), platform)
  if (!same(original.intervals, updated.intervals)) {
    updated.intervals = updated.intervals.map((interval, i) => {
      const prev = original.intervals[i]
      return prev && raw.intervals[i] ? mergeFields(raw.intervals[i], prev, interval) : interval
    })
  }
  return mergeFields(raw, original, updated)
}

// Keep the original position of each existing rule, including interleaved
// platforms. In particular the first matching purchase rule wins.
function replaceScope<T, E extends { sourceIndex?: number }>(
  original: T[], applies: (item: T) => boolean, edits: E[], convert: (entry: E) => T
) {
  const slots = new Map<number, T[]>()
  const added: T[] = []
  for (const entry of edits) {
    const index = entry.sourceIndex
    if (index == null) added.push(convert(entry))
    else slots.set(index, [...(slots.get(index) || []), convert(entry)])
  }
  return original.flatMap((item, i) => applies(item) ? (slots.get(i) || []) : [item]).concat(added)
}

export function pricePatch(channel: Channel, groups: AdminGroup[], section: PlatformSection, apply: boolean) {
  const patch: UpdateChannelRequest = {}
  const platform = section.platform
  const prices = channel.model_pricing || []
  const rules = channel.account_stats_pricing_rules || []
  const nextSales = replaceScope(prices, p => (p.platform || 'anthropic') === platform, section.model_pricing,
    entry => priceValue(entry, prices, platform))
  const nextRules = replaceScope(rules, rule => rulePlatform(rule, groups) === platform, section.account_stats_pricing_rules, rule => {
    const source = rule.sourceIndex == null ? undefined : rules[rule.sourceIndex]
    const pricing = rule.pricing.map(entry => priceValue(entry, source?.pricing || [], platform))
    const updated = { name: rule.name, group_ids: rule.group_ids, account_ids: rule.account_ids, pricing }
    if (!source) return updated
    return mergeFields(source, { name: source.name || '', group_ids: source.group_ids || [], account_ids: source.account_ids || [], pricing: source.pricing || [] }, updated)
  })
  if (!same(nextSales, prices)) {
    patch.model_pricing = nextSales
    if (!nextSales.length) patch.clear_model_pricing = true
  }
  if (!same(nextRules, rules)) {
    patch.account_stats_pricing_rules = nextRules
    if (!nextRules.length) patch.clear_account_stats_pricing_rules = true
  }
  if (apply !== !!channel.apply_pricing_to_account_stats) patch.apply_pricing_to_account_stats = apply
  if (Object.keys(patch).length && channel.version) patch.version = channel.version
  return patch
}

const fieldLabels = {
  billing_mode: '计费方式', input_price: '输入', output_price: '输出', cache_read_price: '缓存命中',
  cache_write_price: '缓存写入', cache_write_1h_price: '写入 1h', cache_write_12h_price: '写入 12h',
  fast_multiplier: 'Fast 倍率', flex_multiplier: 'Flex 倍率', ultrafast_multiplier: 'Ultra Fast 倍率',
  per_request_price: '按次单价', image_input_price: '图像输入', image_output_price: '图像输出',
} as const

export function describeChanges(before: PlatformSection, after: PlatformSection) {
  const items: { title: string; changes: string[] }[] = []
  const fmt = (v: unknown) => v == null || v === '' ? '未设置' : String(v)
  function prices(scope: string, old: PriceEntry[], next: PriceEntry[]) {
    for (const entry of next) {
      const prev = old.find(p => p.sourceIndex === entry.sourceIndex)
      const changes: string[] = []
      if (prev && !same(prev.models, entry.models)) changes.push('原模型 ' + prev.models.join('、'))
      for (const key of Object.keys(fieldLabels) as (keyof typeof fieldLabels)[]) {
        if (fmt(prev?.[key]) !== fmt(entry[key])) changes.push(fieldLabels[key] + ' ' + fmt(prev?.[key]) + ' → ' + fmt(entry[key]))
      }
      if (!same(prev?.time_pricing?.periods || [], entry.time_pricing.periods) ||
          (prev && !same(prev.time_pricing, entry.time_pricing))) {
        const hours = entry.time_pricing.periods.map(p => p.start_time + '–' + p.end_time + ' ×' + p.multiplier)
        changes.push(hours.length ? entry.time_pricing.timezone + (entry.time_pricing.weekdays_only ? ' 工作日 ' : ' 每天 ') + hours.join('、') : '取消分时定价')
      }
      if (!same(prev?.intervals || [], entry.intervals)) changes.push('阶梯调整为 ' + entry.intervals.length + ' 档')
      if (!same(prev?.reasoning_effort_multipliers ?? null, entry.reasoning_effort_multipliers ?? null)) {
        changes.push('思考倍率 ' + (Object.entries(entry.reasoning_effort_multipliers || {}).map(([key, v]) => key + ' ×' + v).join('、') || '恢复默认'))
      }
      if (changes.length) items.push({ title: scope + ' · ' + entry.models.join('、'), changes })
    }
  }
  prices('售价', before.model_pricing, after.model_pricing)
  for (const rule of after.account_stats_pricing_rules) {
    const prev = before.account_stats_pricing_rules.find(r => r.sourceIndex === rule.sourceIndex)
    const title = '采购 · ' + (rule.name || '未命名规则')
    if (prev?.name !== rule.name || !same(prev?.account_ids, rule.account_ids) || !same(prev?.group_ids, rule.group_ids)) {
      items.push({ title, changes: ['分组 ' + (rule.group_ids.join('、') || '无'), '账号 ' + (rule.account_ids.join('、') || '无')] })
    }
    prices(title, prev?.pricing || [], rule.pricing)
  }
  return items
}
