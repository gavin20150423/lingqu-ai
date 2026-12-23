import type { ChannelModelPricing } from './channels'

export interface PriceSource {
  kind: 'basellm' | 'models' | 'openrouter' | 'newapi' | 'ratio'
  url?: string
}
export interface SourceQuote {
  provider: string
  currency: string
  model: string
  price: ChannelModelPricing
  issue?: string
}
export interface PriceAccount { id: number; name: string; rate: number; groups: number[]; platform?: string }
export interface ModelPricePlan {
  platform: string
  model: string
  upstream: string
  source: PriceSource
  provider: string
  source_model: string
  currency: string
  base: ChannelModelPricing
  sale: number
  purchase: number
  cost_only: boolean
  sale_only: boolean
  account_ids: number[]
  group_ids: number[]
  watch: boolean
  clear_schedule?: boolean
  source_schedule?: boolean
}
export interface PriceRecord {
  plan: ModelPricePlan
  checked_at: string | null
  pending: SourceQuote | null
  check_error: string
  cost: ChannelModelPricing | null
}
export interface PriceDelta {
  model: string
  platform: string
  before: ChannelModelPricing | null
  after: ChannelModelPricing | null
  old_cost: ChannelModelPricing | null
  cost: ChannelModelPricing | null
}
export interface PriceHistory {
  id: number
  actor_id: number
  created_at: string
  changes: PriceDelta[]
  rollback_of: number | null
  can_rollback: boolean
}
export interface PriceState {
  pricing: ChannelModelPricing[] | null
  version: string
  plans: PriceRecord[]
  accounts: PriceAccount[]
  history: PriceHistory[]
}
export interface PricePreview { id: string; changes: PriceDelta[]; expires_at: string }
