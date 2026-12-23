<template>
  <div class="mc-detail">
    <div class="mc-line">
      <h4>{{ tariff ? '视频统一售价' : '当前单价' }}</h4>
      <span v-if="isToken">每 {{ unit === 1000 ? '千' : '百万' }} Token</span>
      <span v-else-if="!tariff">{{ price.mode === 'image' ? '按张计费' : '按次计费' }}</span>
    </div>

    <p v-if="!priced" class="mc-note">当前分组暂未提供该模型的价格。</p>
    <template v-else>
      <div v-if="!tariff" class="mc-rates">
        <span>{{ rateLabel }} ×{{ decimal(price.baseRate) }}</span>
        <template v-if="windows.length">
          <span v-for="w in windows.filter(item => item.active)" :key="w.source">
            {{ w.source }}{{ w.label }} ×{{ decimal(w.multiplier) }}
          </span>
          <strong>综合 ×{{ decimal(price.rate) }}</strong>
        </template>
      </div>
      <div v-if="tariff" class="mc-sheet">
        <div class="mc-row mc-columns"><span>分辨率</span><span>单价</span><span>参考视频</span></div>
        <button v-for="t in model.video_tariffs" :key="t.resolution" type="button"
          class="mc-row" :aria-pressed="tariff.resolution === t.resolution" @click="spec = t.resolution">
          <span>{{ t.resolution }}</span>
          <b>{{ usd(t.unit_price) }}/{{ t.billing_unit === 'per_second' ? '秒' : '次' }}</b>
          <span>×{{ decimal(t.reference_video_multiplier) }}</span>
        </button>
      </div>
      <template v-else-if="isToken">
        <div v-if="tiers.length" class="mc-sheet">
          <div class="mc-row mc-columns"><span>上下文</span><span>输入</span><span>输出</span></div>
          <div v-for="tier in tiers" :key="tier.min" class="mc-row" :class="{ 'mc-active': activeTier === tier }">
            <span>{{ tier.label }}</span><b>{{ usd(tier.input, unit) }}</b><b>{{ usd(tier.output, unit) }}</b>
          </div>
        </div>
        <p v-if="tiers.length" class="mc-note">{{ marginal ? '仅超出阈值的部分按下一档单价计费。' : '输入与缓存合计决定档位，整次请求按该档计费。' }}</p>
        <dl class="mc-prices">
          <template v-for="field in priceFields" :key="field.key">
            <div v-if="(!tiers.length || field.cache) && current[field.key] != null">
              <dt>{{ field.label }}</dt><dd>{{ usd(current[field.key], unit) }}</dd>
            </div>
          </template>
        </dl>
      </template>
      <div v-else-if="tiers.length" class="mc-sheet">
        <button v-for="row in tiers" :key="row.label" type="button" class="mc-row mc-split"
          :aria-pressed="mediaTier?.label === row.label" @click="spec = row.label">
          <span>{{ row.label }}</span><b>{{ usd(row.perRequest) }}/{{ price.mode === 'image' ? '张' : '次' }}</b>
        </button>
      </div>
      <div v-else class="mc-line"><span>单价</span><strong>{{ usd(price.perRequest) }}</strong></div>

      <div v-if="windows.length" class="mc-windows">
        <template v-for="(w, i) in windows" :key="w.source + w.multiplier">
          <div v-if="w.source !== windows[i-1]?.source" class="mc-line">
            <h4>{{ w.source }}分时倍率</h4><span>{{ w.timezone }}</span>
          </div>
          <div class="mc-period" :class="{ 'mc-active': w.active }">
            <span>{{ w.label }}<em v-if="w.active">当前</em></span>
            <span>{{ w.times }}</span><b>×{{ decimal(w.multiplier) }}</b>
          </div>
        </template>
      </div>

      <section v-if="!marginal" class="mc-calc" aria-label="费用估算">
        <div class="mc-line"><h4>费用估算</h4><button type="button" @click="reset">重置用量</button></div>
        <template v-if="isToken">
          <div class="mc-fields">
            <label v-for="field in costFields" :key="field.key">
              {{ field.key === 'input' && hasCache ? '输入（不含缓存）' : field.label }}
              <input v-model.number="tokens[field.key]" type="number" min="0" step="1" inputmode="numeric" />
            </label>
          </div>
          <label v-if="efforts.length" class="mc-line">
            推理强度
            <select v-model="effort">
              <option :value="undefined">标准 ×1</option>
              <option v-for="item in efforts" :key="item.key" :value="item.key">
                {{ item.key }} ×{{ decimal(item.rate) }}
              </option>
            </select>
          </label>
        </template>
        <template v-else>
          <div class="mc-fields">
            <label>
              {{ price.mode === 'image' && !tariff ? '生成张数' : '请求次数' }}
              <input v-model.number="count" min="1" type="number" step="1" inputmode="numeric" />
            </label>
            <label v-if="tariff?.billing_unit === 'per_second'">
              每条时长（秒）
              <input v-model.number="seconds" min="1" type="number" step="1" inputmode="numeric" />
            </label>
          </div>
          <label v-if="tariff && tariff.reference_video_multiplier > 1" class="mc-reference">
            <input v-model="referenceVideo" type="checkbox" />使用参考视频 ×{{ decimal(tariff.reference_video_multiplier) }}
          </label>
        </template>
        <div class="mc-line mc-total">
          <span>预计费用<span v-if="selectedLabel"> · {{ selectedLabel }}</span></span>
          <output aria-live="polite">{{ total == null ? '暂无法估算' : usd(total) }}</output>
        </div>
      </section>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import type { ModelPlazaGroup, PlazaModel } from '@/api/modelPlaza'
import { REASONING_EFFORT_LEVELS, type ReasoningEffortLevel } from '@/constants/channel'
import { money as usd } from './catalog'
import { estimateCost, offerPrice, offerTiers, offerWindows } from './prices'

const props = defineProps<{ model: PlazaModel; group: ModelPlazaGroup; now: Date; zone: string; unit: number }>()
const price = computed(() => offerPrice(props.model, props.group, props.now, props.zone))
const tiers = computed(() => offerTiers(props.model, props.group, props.now, props.zone))
const windows = computed(() => tariff.value ? [] : offerWindows(props.model, props.group, props.now, props.zone))
const rateLabel = computed(() => {
  if (price.value.mode === 'image' && props.group.image_rate_independent) return '生图倍率'
  if (price.value.mode === 'video' && props.group.video_rate_independent) return '视频倍率'
  return props.group.user_rate_multiplier != null ? '专属倍率' : '分组倍率'
})

const digits = new Intl.NumberFormat('zh-CN', { maximumFractionDigits: 9 })
function decimal(value: number) {
  return digits.format(value)
}

const spec = ref('')
const count = ref(1)
const seconds = ref(5)
const referenceVideo = ref(false)
const effort = ref<ReasoningEffortLevel>()
const defaults = { input: 1000, output: 500, read: 0, write: 0, write1h: 0, write12h: 0 }
const tokens = reactive({ ...defaults })
function reset() {
  Object.assign(tokens, defaults)
  count.value = 1
  seconds.value = 5
  referenceVideo.value = false
  effort.value = undefined
}
watch(() => [props.model.name, props.group.id], () => {
  spec.value = ''
  effort.value = undefined
  referenceVideo.value = false
})

const tariff = computed(() => {
  const rows = props.model.video_tariffs
  if (!rows?.length) return
  return rows.find(t => t.resolution === spec.value) ??
    rows.reduce((a, b) => a.billing_unit === b.billing_unit && b.unit_price < a.unit_price ? b : a)
})
const isToken = computed(() => !tariff.value && price.value.mode === 'token')
const marginal = computed(() => isToken.value && !!tiers.value.length && props.model.long_context_basis === 'marginal')
const mediaTier = computed(() => tiers.value.find(t => t.label === spec.value) ??
  tiers.value.find(t => t.perRequest === price.value.perRequest))
const priceFields = [
  { key: 'input', label: '输入', cache: false }, { key: 'output', label: '输出', cache: false },
  { key: 'read', label: '缓存读取', cache: true }, { key: 'write', label: '缓存写入', cache: true },
  { key: 'write1h', label: '写入 1 小时', cache: true }, { key: 'write12h', label: '写入 12 小时', cache: true }
] as const
const costFields = computed(() => priceFields.filter(({ key }) =>
  price.value[key] != null || tiers.value.some(t => t[key] != null)))
const hasCache = computed(() => costFields.value.some(f => f.cache))
const priced = computed(() => isToken.value ? !!costFields.value.length : !!tariff.value || price.value.perRequest != null)
const efforts = computed(() => REASONING_EFFORT_LEVELS.flatMap(key => {
  const rate = props.model.pricing?.reasoning_effort_multipliers?.[key]
  return rate && rate > 0 && Number.isFinite(rate) ? [{ key, rate }] : []
}))
const usage = computed(() => Object.fromEntries(costFields.value.map(({ key }) => [key, tokens[key]])))
const activeTier = computed(() => {
  if (marginal.value) return
  const context = Object.entries(usage.value).reduce((sum, [key, n]) => key === 'output' ? sum : sum + Number(n), 0)
  return tiers.value.find(t => context > t.min && (t.max == null || context <= t.max))
})
const current = computed(() => activeTier.value ?? price.value)
const selectedLabel = computed(() => tariff.value?.resolution ?? (isToken.value ? activeTier.value?.label : mediaTier.value?.label))
const total = computed(() => {
  if (!isToken.value && !(count.value >= 1)) return null
  const params = isToken.value ? { ...usage.value, effort: effort.value } : {
    count: count.value, tier: selectedLabel.value, seconds: seconds.value, referenceVideo: referenceVideo.value
  }
  return estimateCost(props.model, props.group, props.now, params, props.zone)
})
</script>

<style scoped>
.mc-detail {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 10px;
  font-size: 12px;
  font-variant-numeric: tabular-nums;
  color: var(--soft);
  line-height: 1.5;
  overflow-wrap: anywhere;
}
.mc-line, .mc-prices div, .mc-reference, .mc-rates {
  display: flex;
  align-items: center;
  gap: 8px;
}
.mc-line, .mc-prices div { justify-content: space-between; }
.mc-detail h4, .mc-detail strong, .mc-detail b, .mc-detail dd { color: var(--fg); font-weight: 550; }
.mc-detail h4 { font-size: 13px; margin: 0; }
.mc-detail button { color: var(--accent); cursor: pointer; font: inherit; }
.mc-rates { flex-wrap: wrap; row-gap: 4px; }
.mc-rates strong { color: var(--cyan); margin-left: auto; }
.mc-sheet { border: 1px solid var(--edge); border-radius: 10px; overflow: hidden; }
.mc-sheet .mc-row {
  display: grid;
  grid-template-columns: 1fr 1fr 1fr;
  gap: 6px;
  width: 100%;
  text-align: right;
  align-items: center;
  color: var(--soft);
  padding: 8px 10px;
}
.mc-sheet .mc-row.mc-split { grid-template-columns: 1fr 1fr; }
.mc-row > :first-child { text-align: left; }
.mc-row + .mc-row { border-top: 1px solid var(--edge); }
.mc-sheet .mc-columns, .mc-sheet button:hover { background: var(--tile); }
.mc-detail .mc-active, .mc-detail .mc-active b, .mc-detail [aria-pressed="true"] { color: var(--cyan); }
.mc-detail .mc-row.mc-active, .mc-detail [aria-pressed="true"] { background: color-mix(in srgb, var(--cyan) 7%, transparent); }
.mc-detail button:focus-visible { outline: 2px solid var(--accent); outline-offset: -2px; }
.mc-prices, .mc-fields { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 8px 18px; }
.mc-prices:not(:has(> div)) { display: none; }
.mc-prices dt { flex-shrink: 0; }
.mc-prices dd { text-align: right; }
.mc-note { color: var(--dim); }
.mc-windows { display: grid; gap: 8px; }
.mc-windows .mc-line { margin-top: 6px; color: var(--dim); }
.mc-period { display: grid; grid-template-columns: 72px 1fr auto; gap: 8px; }
.mc-period em { margin-left: 6px; font-style: normal; }
.mc-calc { display: grid; gap: 12px; background: var(--tile); padding: 12px; border-radius: 12px; margin-top: 4px; }
.mc-fields label { display: grid; gap: 4px; min-width: 0; }
.mc-detail input[type="number"], .mc-detail select {
  min-width: 0;
  max-width: 100%;
  height: 32px;
  border: 1px solid var(--edge);
  border-radius: 7px;
  background: var(--panel);
  color: var(--fg);
  font: inherit;
  font-size: 13px;
  padding-inline: 8px;
  color-scheme:inherit;
}
.mc-detail input:focus, .mc-detail select:focus { outline: 1px solid var(--accent); }
.mc-reference { cursor: pointer; accent-color: var(--accent); }
.mc-total { border-top: 1px solid var(--edge); padding-top: 10px; }
.mc-total output { color: var(--cyan); font-size: 14px; font-weight: 600; text-align: right; }
@media (max-width: 430px) {
  .mc-prices { grid-template-columns: 1fr; }
  .mc-fields { column-gap: 8px; }
}
</style>
