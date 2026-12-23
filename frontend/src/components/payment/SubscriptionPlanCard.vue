<template>
  <article class="tier" :class="{ current: currentPlan, featured: featured && !currentPlan }">
    <div class="subscription-plan-card__head">
      <h3 :title="plan.name">{{ plan.name }}</h3>
      <div class="subscription-plan-card__identity">
        <span class="sr-only">{{ pLabel }}</span>
        <b v-if="currentPlan"><Icon name="check" size="xs" />当前套餐</b>
        <b v-else-if="featured">折扣最高</b>
      </div>
    </div>
    <div class="tier-cost">
      <div class="subscription-plan-card__price">
        <strong>{{ planCurrencySymbol }}{{ formattedPrice }}</strong>
        <span>/ {{ validitySuffix }}</span>
      </div>
      <div v-if="discountText" class="tier-saving">
        <s>原价 {{ planCurrencySymbol }}{{ formatNumber(plan.original_price!) }}</s>
        <span>{{ discountText }}</span>
      </div>
    </div>
    <PlanQuotas :plan="plan" />
    <div class="tier-details">
      <p class="subscription-plan-card__entitlement-value" :title="plan.description || entitlementSummary">{{ entitlementSummary }}</p>
      <ul v-if="modelScopeLabels.length || featureItems.length" class="subscription-plan-card__features">
        <li v-if="modelScopeLabels.length"><Icon name="check" size="xs" />{{ modelScopeLabels.join(' / ') }}</li>
        <li v-for="feature in featureItems" :key="feature"><Icon name="check" size="xs" /><span>{{ feature }}</span></li>
      </ul>
    </div>
    <div class="subscription-plan-card__footer">
      <span class="sr-only subscription-plan-card__availability">{{ isAvailable ? '可购买' : '暂不可用' }}</span>
      <button type="button" :disabled="!isAvailable" @click="emit('select', plan)">
        {{ !isAvailable ? '暂停售卖' : currentPlan ? t('payment.renewNow') : '立即订阅' }}
      </button>
    </div>
  </article>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { SubscriptionPlan } from '@/types/payment'
import type { UserSubscription } from '@/types'
import { currencySymbol } from '@/components/payment/currency'
import { planValiditySuffix } from './validity'
import { platformLabel } from '@/utils/platformColors'
import Icon from '@/components/icons/Icon.vue'
import PlanQuotas from './PlanQuotas.vue'

const props = withDefaults(defineProps<{
  plan: SubscriptionPlan
  activeSubscriptions?: UserSubscription[]
  featured?: boolean
}>(), {
  activeSubscriptions: () => [],
  featured: false,
})

const emit = defineEmits<{ select: [plan: SubscriptionPlan] }>()
const { t } = useI18n()

const platform = computed(() => props.plan.group_platform || '')
const pLabel = computed(() => {
  const groupName = props.plan.group_name?.replace(/^【[^】]+】\s*/, '').replace(/\s*订阅\s*$/, '').trim()
  return groupName || platformLabel(platform.value)
})
// The plan currency is the currency of the stored sale price. Quota values
// below remain USD-denominated and intentionally keep their own "$" symbol.
const planCurrencySymbol = computed(() => currencySymbol(props.plan.currency))
// The checkout endpoint only returns plans eligible for sale. Treat an
// omitted legacy field as available while preserving an explicit false value.
const isAvailable = computed(() => props.plan.for_sale !== false)
const formattedPrice = computed(() => formatNumber(props.plan.price))
const validitySuffix = computed(() => planValiditySuffix(props.plan, t))
const currentPlan = computed(() => props.activeSubscriptions.some(s =>
  s.group_id === props.plan.group_id && s.plan_id === props.plan.id && s.status === 'active'
))

const hasPlanQuota = computed(() => [
  props.plan.daily_limit_usd,
  props.plan.weekly_limit_usd,
  props.plan.monthly_limit_usd,
].some(value => value != null && Number(value) > 0))
const productKey = computed(() => {
  const groupName = String(props.plan.group_name || '')
    .replace(/^【[^】]+】\s*/, '')
    .replace(/\s*订阅\s*$/, '')
    .trim()
    .toLowerCase()
  if (groupName.includes('gpt image')) return 'gpt image 2.5'
  if (groupName.includes('nano banana') || groupName === '香蕉生图' || groupName === 'banana') return '香蕉生图'
  if (groupName) return groupName

  // A few legacy API fixtures omit group_name. Keep their tier summary
  // useful by falling back to the platform that identifies the series.
  if (platform.value === 'openai') return 'gpt'
  if (platform.value === 'gemini') return 'gemini'
  if (platform.value === 'grok') return 'grok'
  if (platform.value === 'anthropic') return 'ccmax claude'
  return ''
})

const ENTITLEMENT_SUMMARIES: Record<string, Record<string, string>> = {
  'ccmax claude': {
    basic: 'Claude Code 轻量接入，适合随用随开',
    plus: '日常开发更顺手，适合稳定高频使用',
    standard: '个人主力方案，覆盖完整开发流程',
    pro: '复杂工程协作，适合长时间连续工作',
    ultra: '团队级使用空间，支撑并行项目推进',
  },
  'kiro claude': {
    basic: '轻量 IDE 辅助，快速获得代码建议',
    plus: '持续编码协作，让开发节奏更连贯',
    standard: '跨文件协作，覆盖个人开发主流程',
    pro: '大型仓库支持，适合复杂重构任务',
    ultra: '团队研发协作，支撑密集 Agent 工作流',
  },
  gpt: {
    basic: 'GPT / Codex 入门，覆盖常见工作任务',
    plus: '日常编码推理，适合持续技术对话',
    standard: '个人主力配置，覆盖项目完整迭代',
    pro: '深度推理协作，适合复杂工程任务',
    ultra: '团队自动化工作流，支撑高峰期调用',
  },
  gemini: {
    basic: '文本与视觉入门，轻松开启多模态体验',
    plus: '文档图片协作，适合日常内容处理',
    standard: '稳定多模态生产，覆盖个人创作流程',
    pro: '长上下文与批处理，适合高频研究工作',
    ultra: '团队级内容生产，支撑并行多模态任务',
  },
  国模: {
    basic: '主流国模一站接入，灵活应对中文任务',
    plus: '中文工作流协同，模型切换更高效',
    standard: '个人主力国模，兼顾创作与开发',
    pro: '深度推理与 Agent，适合复杂批量任务',
    ultra: '团队级多模型空间，支撑规模化调用',
  },
  grok: {
    basic: '轻量对话探索，快速获取观点灵感',
    plus: '连续对话协作，适合资料与内容工作',
    standard: '个人主力分析，覆盖多轮任务协作',
    pro: '高频推理生产，适合长对话与 Agent',
    ultra: '团队研究空间，支撑批量内容工作',
  },
  'gpt image 2.5': {
    basic: 'GPT Image 双模型，轻量试作；每张 $0.08 额度',
    plus: 'GPT Image 双模型，日常创作；每张 $0.08 额度',
    standard: 'GPT Image 双模型，批量生产；每张 $0.08 额度',
    pro: 'GPT Image 双模型，专业生产；每张 $0.06 额度',
    ultra: 'GPT Image 双模型，商业批量；每张 $0.05 额度',
  },
  香蕉生图: {
    basic: 'Nano Banana，轻量试作；每张 $0.15 额度',
    plus: 'Nano Banana，日常配图；每张 $0.15 额度',
    standard: 'Nano Banana，批量生产；每张 $0.13 额度',
    pro: 'Nano Banana，专业视觉；每张 $0.12 额度',
    ultra: 'Nano Banana，商业批量；每张 $0.10 额度',
  },
}

const planFeatures = computed(() => (props.plan.features || [])
  .flatMap(feature => String(feature).split(/\\n|\n/))
  .map(feature => feature.trim())
  .filter(Boolean))

const entitlementSummary = computed(() => {
  const tier = String(props.plan.name || '').trim().toLowerCase()
  const mapped = ENTITLEMENT_SUMMARIES[productKey.value]?.[tier]
  // Image tiers include per-image costs. Other tiers need just one short use case
  // in the comparison, with the full plan description available at checkout.
  if (mapped && ['gpt image 2.5', '香蕉生图'].includes(productKey.value)) return mapped
  const scenario = planFeatures.value.find(feature => /^适合场景[:：]\s*\S/.test(feature))
  if (scenario) return scenario.replace(/^适合场景[:：]\s*/, '')
  if (props.plan.description?.trim()) return props.plan.description.trim()
  const serviceHighlight = planFeatures.value.find(feature => /^服务亮点[:：]/.test(feature))
  if (serviceHighlight) return serviceHighlight.replace(/^服务亮点[:：]\s*/, '')
  if (mapped) return mapped

  return hasPlanQuota.value ? '独立额度 · 按套餐权益使用' : '灵活调用 · 按实际使用'
})

const MODEL_SCOPE_LABELS: Record<string, string> = {
  claude: 'Claude',
  gemini_text: 'Gemini',
  gemini_image: 'Imagen',
}

const modelScopeLabels = computed(() => {
  if (platform.value !== 'antigravity') return []
  return (props.plan.supported_model_scopes || [])
    .map(scope => MODEL_SCOPE_LABELS[scope] || scope)
    .filter(Boolean)
})

const featureItems = computed(() => {
  const features = planFeatures.value.filter(item => !/^(套餐权益|权益内容|额度权益|服务亮点|适合场景)[:：]/.test(item))
  if (!hasPlanQuota.value && Number(props.plan.rate_multiplier ?? 1) !== 1) {
    features.push('调用倍率 ×' + props.plan.rate_multiplier)
  }
  return [...new Set(features)]
})

const discountText = computed(() => {
  if (!props.plan.original_price || props.plan.original_price <= props.plan.price) return ''
  return `省 ${Math.round((1 - props.plan.price / props.plan.original_price) * 100)}%`
})

function formatNumber(value: number): string {
  return Number(value).toFixed(2)
}
</script>

<style scoped>
.tier {
  display:flex; flex-direction:column; gap:12px; min-width:0; padding:clamp(13px,1.45cqi,16px);
  border:1px solid var(--ui-line-light,#262d3b); border-radius:9px; background:var(--ui-surface,#11151e);
  color:var(--soft); font-size:13px; overflow-wrap:anywhere; transition:border-color .18s;
}
/* Align the price, allowance and action across each comparison row. */
@supports (grid-template-rows:subgrid) {
  .tier { display:grid; grid-template-rows:subgrid; grid-row:span 5; grid-template-columns:minmax(0,1fr) }
}
.tier:hover { border-color:var(--ui-stroke,#3d4a62) }
.tier.current { border-color:var(--ui-good-line,#386e67) }
.tier.featured { border-color:var(--ui-stroke,#4667a6) }
.subscription-plan-card__head,.tier b,.tier li,.tier button,.tier-saving,.subscription-plan-card__price {
  display:flex; align-items:center; gap:6px
}
.subscription-plan-card__head { align-items:flex-start; justify-content:space-between }
.subscription-plan-card__identity { flex:none }
.tier b { color:var(--ui-link,#90b3ff); line-height:22px; font-size:12px; font-weight:500; gap:3px }
.tier.current b { color:var(--ui-good,#68d9bf) }
.tier h3,.tier p { display:-webkit-box; -webkit-line-clamp:2; -webkit-box-orient:vertical; overflow:hidden; margin:0 }
.tier h3 { color:var(--fg); font-size:16px; font-weight:600; line-height:22px }
.subscription-plan-card__price,.tier-saving { flex-wrap:wrap; font-variant-numeric:tabular-nums; font-size:12px }
.subscription-plan-card__price { align-items:baseline }
.tier strong { color:var(--fg); line-height:28px; font-size:23px; font-weight:600; letter-spacing:-.025em }
.tier-saving { margin-top:3px; line-height:17px }
.tier-saving span { color:var(--ui-good,#70d8be) }
.tier .subscription-plan-card__metrics { border-block:1px solid var(--ui-line-light,#262d3b); padding-block:11px; align-content:start }
.tier-details { display:flex; flex-direction:column; gap:7px; line-height:20px; color:var(--ui-secondary,#c0c9db) }
.tier-details p { text-wrap:balance }
.tier ul { margin:auto 0 0; display:grid; gap:4px; font-size:12px; color:var(--soft) }
.tier li { align-items:flex-start }
.tier li :deep(svg) { flex:none; margin-top:4px; color:var(--ui-link,#8ca8da) }
.subscription-plan-card__footer { margin-top:auto; padding-top:2px }
.tier button {
  width:100%; min-height:35px; padding:5px 9px; justify-content:center; border:1px solid var(--ui-stroke,#344059);
  border-radius:6px; background:var(--ui-subtle,#1b2435); color:var(--ui-secondary,#cfdeff); font-size:13px; font-weight:550;
  transition:background .18s,border-color .18s
}
.tier button:hover:enabled { background:var(--ui-hover,#24324b); border-color:var(--ui-stroke,#4b6594) }
.tier.featured button,.tier.current button { background:var(--ui-primary,#739eff); color:var(--ui-on-primary,#0d1930); border-color:transparent }
.tier.featured button:hover:enabled,.tier.current button:hover:enabled { background:var(--ui-primary-active,#8aafff) }
.tier button:disabled { opacity:.55; cursor:not-allowed }
</style>
