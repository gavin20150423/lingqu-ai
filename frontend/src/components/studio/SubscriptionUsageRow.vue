<template>
  <button
    type="button" class="plan-usage" :aria-pressed="selected"
    :title="'查看' + name + '的用量明细'" @click="$emit('select', item.id)"
  >
    <span class="identity">
      <span class="index">{{ index }}</span>
      <span class="meta">
        <strong>{{ name }}</strong>
        <span class="expiry"><Icon name="calendar" size="xs" />{{ item.expires_at ? '至 ' + formatDateTimeToMinute(item.expires_at) : '长期有效' }}</span>
      </span>
    </span>
    <span v-for="quota in windows" :key="quota.key" class="window">
      <span class="line">
        <span>{{ quota.title }}</span>
        <b>{{ usd(quota.used, true, 2) }} <em>/</em> {{ quota.limit > 0 ? usd(quota.limit, true) : '不限' }}</b>
      </span>
      <span class="track" aria-hidden="true">
        <span :style="{ width: Math.min(quota.percentage, 100) + '%' }" :class="{ high: quota.percentage >= 90 }" />
      </span>
      <span class="line fine">
        <span>{{ resetLabel(quota.key) }}</span>
        <span>{{ quota.limit > 0 ? usd(Math.max(0, quota.limit - quota.used), false, 2) : '—' }}</span>
      </span>
    </span>
    <span class="total">
      <span title="当前月度额度周期内的用量">用量</span>
      <strong>{{ usd(item.monthly_usage_usd || 0, true, 2) }}</strong>
      <span>{{ remaining }}</span>
    </span>
  </button>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import Icon from '@/components/icons/Icon.vue'
import type { UserSubscription } from '@/types'
import type { SubscriptionProgressInfo } from '@/api/subscriptions'
import { subscriptionWindows, isOneTimeDailyQuota } from '@/utils/subscriptionQuota'
import { formatDateTimeToMinute } from '@/utils/format'

const props = defineProps<{
  item: UserSubscription
  name: string
  index: number
  selected: boolean
  progress?: SubscriptionProgressInfo['progress']
}>()
defineEmits<{ select: [id: number] }>()

const windows = computed(() => subscriptionWindows(props.item))
const remaining = computed(() => {
  const item = props.item
  if (item.status !== 'active') return { expired: '已到期', revoked: '已撤销', suspended: '已暂停' }[item.status]
  if (!item.expires_at) return '长期有效'
  const days = props.progress?.expires_in_days ?? Math.ceil((Date.parse(item.expires_at) - Date.now()) / 86400000)
  return days > 0 ? '剩余 ' + days + ' 天' : '已到期'
})

function usd(amount: number, precise = false, decimals = 0) {
  return '$' + amount.toLocaleString('en-US', {
    minimumFractionDigits: decimals,
    maximumFractionDigits: precise && amount > 0 && amount < 1 ? 4 : 2
  })
}

function resetLabel(key: 'daily' | 'weekly' | 'monthly') {
  const value = props.progress?.[key]?.resets_at
  if (!value || props.item.status !== 'active' || (key === 'daily' && isOneTimeDailyQuota(props.item))) return '剩余'
  const reset = new Date(value)
  if (!Number.isFinite(reset.getTime()) || (props.item.expires_at && reset.getTime() >= Date.parse(props.item.expires_at))) return '剩余'
  if (reset.getTime() <= Date.now()) return '待重置'
  const pad = (n: number) => String(n).padStart(2, '0')
  return '下次重置 ' + (reset.getMonth() + 1) + '/' + reset.getDate() + ' ' + pad(reset.getHours()) + ':' + pad(reset.getMinutes())
}
</script>

<style scoped>
.plan-usage {
  display:grid; width:100%; grid-template-columns:minmax(214px,1.3fr) repeat(3,minmax(0,1fr)) minmax(108px,.52fr);
  align-items:center; gap:clamp(14px,1.4cqi,24px); padding:20px; font-size:13px; line-height:1.45;
  color:var(--fg); text-align:left; background:var(--panel); font-variant-numeric:tabular-nums; transition:background .16s;
}
.plan-usage + .plan-usage { border-top:1px solid var(--edge) }
.plan-usage[aria-pressed=true] { background:linear-gradient(100deg,var(--ui-selection,#141c2a),var(--ui-selection,#182235) 66%,var(--ui-selection,#162234)) }
.plan-usage:hover { background-color:var(--ui-hover,#1a2232) }
.plan-usage:focus-visible { outline:2px solid var(--accent); outline-offset:-3px }
.identity,.line,.expiry { display:flex; align-items:center }
.identity { gap:12px; min-width:0 }
.index { flex:none; display:grid; place-items:center; width:32px; height:32px; background:var(--tile); border-radius:10px; font-weight:650; color:var(--accent) }
[aria-pressed=true] .index { color:var(--ui-link,#94c8ff); background:var(--ui-selection,#233d60) }
.meta { min-width:0 }
.meta strong { font-size:15px; overflow-wrap:anywhere; font-weight:600 }
.expiry { margin-top:5px; gap:5px; color:var(--soft); font-size:12px; flex-wrap:wrap }
.window { min-width:0; display:grid; gap:8px; font-size:12px }
.line { gap:4px 8px; justify-content:space-between; flex-wrap:wrap }
.line b { font-size:13px; font-weight:600; overflow-wrap:anywhere }
.line em { font-style:normal; color:var(--ui-quiet,#8692aa); margin:0 1px }
.fine { font-size:11.5px; color:var(--soft) }
.track,.track span { display:block; height:7px; background:var(--ui-muted-control,#333f54); border-radius:6px }
.track span { background:linear-gradient(90deg,#69e0de,#81afff) }
.track span.high { background:#ff897f }
.total { display:grid; gap:1px; padding-left:clamp(12px,1.3cqi,22px); border-left:1px solid var(--ui-line-light,#39445a); font-size:12px; color:var(--soft) }
.total strong { font-size:21px; line-height:1.4; color:var(--fg); font-weight:600; letter-spacing:-.02em; overflow-wrap:anywhere }
@container (max-width:1039px) {
  .plan-usage { grid-template-columns:repeat(3,minmax(0,1fr)); gap:18px }
  .identity { grid-column:1/3 }
  .total { grid-area:1/3; justify-items:end; border:0; padding:0; grid-template-columns:1fr auto; column-gap:7px; align-items:baseline }
  .total span:last-child { grid-column:1/-1 }
}
@container (max-width:680px) {
  .plan-usage { grid-template-columns:minmax(0,1fr) auto; gap:17px 8px; padding:16px }
  .identity { grid-column:1; gap:8px }
  .index { width:24px; height:26px; border-radius:8px; font-size:12px }
  .meta strong { font-size:14px }
  .expiry { font-size:11px; gap:3px }
  .expiry :deep(svg) { display:none }
  .total { grid-area:1/2; display:flex; flex-direction:column; align-items:flex-end; font-size:11px; max-width:110px }
  .total strong { font-size:18px }
  .window { grid-column:1/-1; gap:6px }
}
</style>
