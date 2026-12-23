import {
  applyDrafts, baseSchedule, mergeModelPrices, pricingMatch, scheduleToForm, supportsDeepSeekSchedule, validUnit,
  type QuickSchedule
} from './domesticPricing'
import { formTimePricingToAPI, validateIntervals, type IntervalFormEntry, type PricingFormEntry } from './types'

export const catalogs = {
  basellm: { label: 'BaseLLM', url: 'https://basellm.github.io/llm-metadata/api/all.json' },
  models: { label: 'models.dev', url: 'https://models.dev/api.json' }
} as const
export type Source = keyof typeof catalogs
export const vendors = [
  ['deepseek','DeepSeek'], ['zai','Z.AI'], ['zhipuai','智谱 AI'], ['moonshotai','Kimi'], ['moonshotai-cn','Kimi 中国'],
  ['minimax','MiniMax'], ['minimax-cn','MiniMax 中国'], ['alibaba','Qwen'], ['alibaba-cn','通义千问'],
  ['volcengine','火山方舟'], ['xiaomi','Xiaomi MiMo'], ['stepfun','阶跃星辰'], ['tencent-tokenhub','腾讯混元'],
  ['openai','OpenAI'], ['anthropic','Anthropic'], ['google','Google'], ['xai','xAI']
] as const
export type Currency = 'USD' | 'CNY'
type Data = Record<string, unknown>
function object(v: unknown): v is Data { return v !== null && typeof v === 'object' && !Array.isArray(v) }
function rate(n: unknown): n is number { return typeof n === 'number' && validUnit(n) }
export type Rates = { input: number; output: number; read?: number; write?: number }
type Tier = Rates & { above: number }
export type Offer = {
  id: string; currency: Currency; rates: Rates; tiers: Tier[]; schedule?: QuickSchedule; provider?: string
  issue?: 'amount' | 'schedule' | 'tiers' | 'reasoning'
}
export interface Catalog { providers: Map<string, Offer[]>; fetched: number }

function readRates(cost: Data): Rates | undefined {
  const { input, output, cache_read: read, cache_write: write } = cost
  if (!rate(input) || !rate(output) || input <= 0 || output <= 0 ||
      (read !== undefined && !rate(read)) || (write !== undefined && !rate(write))) return
  return { input, output, read, write }
}

// Only consume structured time windows with a common multiplier. Never execute
// remote billing expressions. Weekday windows must not shift to another date.
function peakSchedule(raw: unknown, base: Rates) {
  if (!object(raw) || raw.fallback !== 'off_peak' || !Array.isArray(raw.windows) || raw.windows.length !== 1) return
  const peak = raw.windows[0]
  if (!object(peak) || !Array.isArray(peak.hours) || !peak.hours.length || peak.hours.length > 12 ||
      JSON.stringify(peak.weekdays) !== '[1,2,3,4,5]' || peak.name !== 'peak') return
  const offset = raw.timezone === 'UTC' ? 8 : raw.timezone === 'Asia/Shanghai' ? 0 : undefined
  const rates = readRates(peak)
  if (offset === undefined || !rates || (peak.reasoning != null && peak.reasoning !== rates.output)) return
  const multiple = Number((rates.input / base.input).toFixed(2))
  for (const k of ['input', 'output', 'read', 'write'] as const) {
    const low = base[k], high = rates[k]
    if (low == null && high == null) continue
    if (low == null || high == null || Math.abs(low * multiple - high) > 1e-10) return
  }
  const windows: QuickSchedule['windows'] = []
  for (const h of peak.hours) {
    if (typeof h !== 'string' || !/^([01]\d|2[0-3]):[0-5]\d-([01]\d|2[0-3]):[0-5]\d$/.test(h)) return
    const [a,b] = h.split('-')
    const shift = (v: string) => String(+v.slice(0,2) + offset).padStart(2,'0') + v.slice(2)
    if (a >= b || shift(b) >= '24:00') return
    windows.push({ start: shift(a), end: shift(b) })
  }
  const result = { enabled:true, weekdays:true, multiple, windows }
  return scheduleToForm(result) ? result : undefined
}

function parseOffer(id: string, cost: Data, currency: Currency): Offer {
  const rates = readRates(cost)
  if (!rates) return { id, currency, rates: { input: NaN, output: NaN }, tiers: [], issue: 'amount' }
  const offer: Offer = { id, currency, rates, tiers: [] }
  if (cost.reasoning != null && cost.reasoning !== rates.output) offer.issue = 'reasoning'
  if (cost.schedule != null) {
    offer.schedule = peakSchedule(cost.schedule, rates)
    if (!offer.schedule) offer.issue = 'schedule'
  }
  if (cost.tiers != null || cost.context_over_200k != null) {
    // The legacy context_over_200k field is also published for 512K breaks.
    // Only use explicit, increasing token thresholds from the tiers array.
    if (cost.schedule || !Array.isArray(cost.tiers) || !cost.tiers.length || cost.tiers.length > 20) return { ...offer, issue:'tiers' }
    let previous = 0
    for (const t of cost.tiers) {
      const r = object(t) && readRates(t)
      if (!r || !object(t.tier) || t.tier.type !== 'context' || typeof t.tier.size !== 'number' || !Number.isSafeInteger(t.tier.size) ||
          t.tier.size <= previous || t.tier.size > 2147483647 ||
          (t.reasoning != null && t.reasoning !== r.output) || (t.currency != null && t.currency !== currency)) {
        return { ...offer, issue:'tiers' }
      }
      previous = t.tier.size
      offer.tiers.push({ ...r, above: previous })
    }
  }
  return offer
}

export function readCatalog(raw: unknown, fetched = Date.now()): Catalog {
  if (!object(raw)) throw new Error('Invalid catalog')
  const providers = new Map<string, Offer[]>()
  for (const [provider] of vendors) {
    const node = raw[provider]
    if (!object(node) || !object(node.models)) continue
    const rows: Offer[] = []
    for (const [id, model] of Object.entries(node.models)) {
      if (!id || id.length > 180 || /[\s*，,\p{Cc}\p{Cf}]/u.test(id) || !object(model) || !object(model.cost)) continue
      if (object(model.modalities) && Array.isArray(model.modalities.output) && !model.modalities.output.includes('text')) continue
      const cost = model.cost
      if (cost.input == null && cost.output == null) continue
      // Provider region/currency is not the unit of a model's price.
      // USD and CNY digits map 1:1 to site units. Never convert currencies.
      const currency = cost.currency ?? 'USD'
      if (currency === 'USD' || currency === 'CNY') rows.push(parseOffer(id, cost, currency))
      const options = cost.currency_options
      if (object(options)) for (const unit of ['USD','CNY'] as const) {
        const extra = options[unit]
        if (unit !== currency && object(extra) && (extra.currency == null || extra.currency === unit)) rows.push(parseOffer(id, extra, unit))
      }
    }
    if (rows.length) providers.set(provider, rows.map(row => ({ ...row, provider })))
  }
  if (!providers.size) throw new Error('Empty catalog')
  return { providers, fetched }
}

const cache = new Map<Source, Catalog>()
export async function fetchCatalog(source: Source, signal: AbortSignal, force = false) {
  const saved = cache.get(source)
  if (!force && saved && Date.now() - saved.fetched < 600_000) return saved
  const response = await fetch(catalogs[source].url, {
    signal, credentials:'omit', referrerPolicy:'no-referrer', redirect:'error',
    cache:force ? 'reload' : 'default'
  })
  if (!response.ok || !response.body || Number(response.headers.get('content-length')) > 16_777_216) throw new Error('Invalid response')
  const reader = response.body.getReader()
  let bytes = 0
  const decoder = new TextDecoder()
  let text = ''
  while (true) {
    const { done, value } = await reader.read()
    if (done) break
    bytes += value.byteLength
    if (bytes > 16_777_216) {
      await reader.cancel()
      throw new Error('Response too large')
    }
    text += decoder.decode(value, {stream:true})
  }
  signal.throwIfAborted()
  const catalog = readCatalog(JSON.parse(text + decoder.decode()))
  cache.set(source, catalog)
  return catalog
}

function tierEntries(tiers: Tier[]): IntervalFormEntry[] {
  return tiers.map((t, i) => ({
    min_tokens: t.above, max_tokens: tiers[i+1]?.above ?? null, tier_label: '',
    input_price: t.input, output_price: t.output, cache_read_price: t.read ?? null, cache_write_price: t.write ?? null,
    input_multiplier: null, output_multiplier: null, cache_read_multiplier: null, cache_write_multiplier: null,
    per_request_price:null, sort_order:i
  }))
}

export function compareOffer(offer: Offer, entries: PricingFormEntry[]) {
  const { rates, id, schedule, tiers } = offer
  const row = { model:id, selected:true, input:rates.input, output:rates.output, read:rates.read ?? 0 }
  const { entry, issue, model } = pricingMatch(row, entries, [row])
  if (offer.issue || issue) return { entry, issue: offer.issue || issue, model }
  const price = applyDrafts(entry ? [entry] : [], [row], schedule ?? baseSchedule('custom'))?.find(e => e.models.includes(model))
  if (!price) return { entry, issue:'invalid', model }
  price.cache_read_price = rates.read ?? entry?.cache_read_price ?? null
  price.cache_write_price = rates.write ?? entry?.cache_write_price ?? null
  price.intervals = tierEntries(tiers)
  if (validateIntervals(price.intervals, 'token', k => k)) return { entry, issue:'tiers', model }
  if (!schedule && entry?.time_pricing.periods.length) price.time_pricing = entry.time_pricing
  // A missing schedule cannot erase an existing one. For known DeepSeek IDs,
  // fill the local dual-peak template on a new card, with an explicit label.
  const localPeak = !schedule && !entry && offer.provider === 'deepseek' && supportsDeepSeekSchedule([id])
  if (localPeak) price.time_pricing = scheduleToForm(baseSchedule('deepseek'))!
  const same = !!entry && !tiers.length && (['input_price','output_price','cache_read_price','cache_write_price'] as const)
    .every(k => entry[k] == null ? price[k] == null : price[k] != null && +entry[k]! === +price[k]!) &&
    JSON.stringify(formTimePricingToAPI(price.time_pricing)) === JSON.stringify(formTimePricingToAPI(entry.time_pricing))
  return { entry, model, price, same, localPeak }
}

export function mergeOffers(offers: Offer[], entries: PricingFormEntry[]) {
  if (!offers.length) return
  const prices = new Map<string, PricingFormEntry>()
  for (const offer of offers) {
    if (offer.currency !== offers[0].currency || offer.provider !== offers[0].provider) return
    const { model, price, same } = compareOffer(offer, entries)
    const key = model.toLowerCase()
    if (!price || same || prices.has(key)) return
    prices.set(key, price)
  }
  return mergeModelPrices(entries, prices)
}
