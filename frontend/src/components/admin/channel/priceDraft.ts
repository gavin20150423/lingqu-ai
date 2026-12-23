import type { ChannelModelPricing } from '@/api/admin/channels'
import type { ModelPricePlan, PriceSource, SourceQuote } from '@/api/admin/priceCenter'
import { baseSchedule, scheduleToForm, supportsDeepSeekSchedule } from './domesticPricing'
import { formTimePricingToAPI } from './types'

export const copyPrice = <T>(value: T): T => JSON.parse(JSON.stringify(value))
export const sameModel = (left: string, right: string) => {
  const key = (s: string) => s.trim().toLowerCase().replace(/^claude-.+$/, m => m.replace(/\./g, '-'))
  return key(left) === key(right)
}
export function manualPrice(platform: string, model: string, original?: ChannelModelPricing): ModelPricePlan {
  const base: ChannelModelPricing = original ? copyPrice(original) : {
    platform, billing_mode: 'token', models: [], intervals: [], time_pricing: null,
    input_price: null, output_price: null, cache_write_price: null, cache_read_price: null,
    image_input_price: null, image_output_price: null, per_request_price: null
  }
  return {
    platform, model, upstream: '', provider: '', currency: 'USD', source_model: '',
    source: {kind: 'basellm'}, watch: false, base, sale: 1, purchase: 1,
    account_ids: [], group_ids: [], cost_only: false, sale_only: !!original
  }
}

export function fromQuote(platform: string, source: PriceSource, q: SourceQuote,
  current?: ChannelModelPricing, existing?: ModelPricePlan): ModelPricePlan {
  const plan = existing ? copyPrice(existing) : manualPrice(platform, q.model)
  const base = copyPrice(q.price)
  const supplied = !!base.time_pricing?.periods?.length
  const removed = !supplied && !!plan.source_schedule && source.kind === plan.source.kind &&
    source.url === plan.source.url && q.model === plan.source_model && q.provider === plan.provider && q.currency === plan.currency
  if (!supplied && !plan.clear_schedule && !removed) {
    base.time_pricing = copyPrice(existing?.base.time_pricing ?? current?.time_pricing ?? null)
    if (!base.time_pricing && !current && supportsDeepSeekSchedule([q.model])) {
      base.time_pricing = formTimePricingToAPI(scheduleToForm(baseSchedule('deepseek')))
    }
  }
  return {...plan, base, source, source_model: q.model, currency: q.currency, provider: q.provider,
    source_schedule: supplied, clear_schedule: removed || (!!plan.clear_schedule && !supplied), watch: true}
}

export const sourceName = (plan: ModelPricePlan) => plan.source_model ?
  ({ basellm: 'BaseLLM', models: 'models.dev', openrouter: 'OpenRouter', newapi: 'New API', ratio: 'New API 倍率' })[plan.source.kind] : '手动'
export const rateKeys = [
  ['input_price','输入'], ['output_price','输出'], ['cache_read_price','缓存命中'],
  ['cache_write_price','缓存写入'], ['cache_write_1h_price','写入 1h'], ['cache_write_12h_price','写入 12h']
] as const
export const priceText = (n?: number|null) => n == null ? '—' : (n * 1e6).toLocaleString('zh-CN',{maximumFractionDigits:6})
export const pairText = (p?: ChannelModelPricing|null) => p ? priceText(p.input_price) + ' / ' + priceText(p.output_price) : '—'
export const scopeText = (p: ModelPricePlan) => p.sale_only ? '仅售价' :
  p.account_ids?.length ? '账号 ' + p.account_ids.map(i => '#' + i).join('、') :
    p.group_ids?.length ? '分组 ' + p.group_ids.map(i => '#' + i).join('、') : '全部关联分组'
