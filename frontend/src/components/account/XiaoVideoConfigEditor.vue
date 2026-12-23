<template>
  <div class="rates-editor" :class="{ 'with-ref': referenceMultiplier > 1 }">
    <template v-if="!pricingOnly">
    <div class="rates-bar">
      <h3>{{ field('modelMapping') }} <span>{{ mappings.length }}</span></h3>
      <button type="button" class="btn btn-sm btn-secondary" data-testid="xiao-add-mapping" @click="mappings.push({ from: '', to: '' })">
        <Icon name="plus" size="xs" />{{ label('manual') }}
      </button>
    </div>
    <div v-if="mappings.length" class="rates-grid">
      <div class="map-row headings">
        <span>{{ field('publicModel') }}</span><span>{{ field('upstreamModel') }}</span><span>{{ label('capacity') }}</span>
      </div>
      <div v-for="(mapping, index) in mappings" :key="index" class="map-row entry">
        <label>
          <span>{{ field('publicModel') }}</span>
          <input class="input" :value="mapping.from" :data-testid="'xiao-mapping-public-' + index" placeholder="video-pro" spellcheck="false"
            @input="renameMapping(mapping, ($event.target as HTMLInputElement).value)" />
        </label>
        <label>
          <span>{{ field('upstreamModel') }}</span>
          <input v-model="mapping.to" class="input" :data-testid="'xiao-mapping-upstream-' + index" placeholder="provider-model-id" spellcheck="false" />
        </label>
        <div class="limits">
          <span v-for="tag in capabilityLabels(mapping)" :key="tag">{{ tag }}</span>
          <small v-if="!capabilityLabels(mapping).length">{{ label('notReported') }}</small>
        </div>
        <div class="map-actions">
          <button v-if="!mappingOnly && mapping.from.trim() && !mapping.from.endsWith('*')" type="button" class="add-rate"
            :class="{ missing: !rateCount(mapping) }" :title="label('addPrice')" @click="addPricing(mapping.from.trim())">
            <Icon name="plus" size="xs" />{{ rateCount(mapping) ? label('price') : label('missingSpec') }}
          </button>
          <button type="button" class="trash" :title="t('common.delete')" @click="mappings.splice(index, 1)"><Icon name="trash" size="sm" /></button>
        </div>
      </div>
    </div>
    <p v-else class="empty-line">{{ label('noMap') }}</p>
    </template>

    <template v-if="!mappingOnly">
    <div class="rates-bar">
      <h3>{{ setupOnly ? field('resolution') : label('prices') }} <span>{{ pricing.filter(r => r.model.trim()).length }}</span></h3>
      <small v-if="!setupOnly">{{ label('estimateHint') }}</small>
      <button type="button" class="btn btn-sm btn-secondary" data-testid="xiao-add-pricing" @click="addPricing()">
        <Icon name="plus" size="xs" />{{ label('price') }}
      </button>
    </div>
    <datalist id="video-public-ids">
      <option v-for="name in publicNames" :key="name" :value="name" />
    </datalist>
    <div v-if="pricing.length" class="rates-grid">
      <div class="price-row headings">
        <span>{{ field('publicModel') }}</span><span>{{ field('resolution') }}</span><span>{{ field('billingUnit') }}</span>
        <span>{{ label('unitPrice') }}</span><span>{{ field('defaultDuration') }}</span><span>{{ field('defaultResolution') }}</span>
        <span>{{ label('estimate') }}</span><span v-if="referenceMultiplier > 1">{{ label('refEstimate') }}</span>
      </div>
      <div v-for="(rule, index) in pricing" :key="index" class="price-row entry">
        <label class="public-id">
          <span>{{ field('publicModel') }}</span>
          <input v-model="rule.model" class="input" :data-testid="'xiao-price-model-' + index" placeholder="video-pro" list="video-public-ids" spellcheck="false" />
        </label>
        <label>
          <span>{{ field('resolution') }}</span>
          <input v-model="rule.resolution" class="input" placeholder="720p" :data-testid="'xiao-price-resolution-' + index" />
        </label>
        <label>
          <span>{{ field('billingUnit') }}</span>
          <select :value="rule.billing_unit || 'per_second'" class="input" :data-testid="'xiao-price-unit-' + index"
            @change="rule.billing_unit = ($event.target as HTMLSelectElement).value === 'per_request' ? 'per_request' : undefined">
            <option value="per_second">{{ field('perSecond') }}</option>
            <option value="per_request">{{ field('perRequest') }}</option>
          </select>
        </label>
        <label>
          <span>{{ label('unitPrice') }}</span>
          <input v-model.number="rule.cost_per_unit" :readonly="setupOnly" class="input" type="number" min="0" step="any" :placeholder="label('emptyPrice')" :data-testid="'xiao-cost-unit-' + index" />
        </label>
        <label>
          <span>{{ field('defaultDuration') }}</span>
          <input v-model.number="rule.default_duration" class="input" type="number" min="1" max="3600" step="1" :data-testid="'xiao-price-duration-' + index" />
        </label>
        <label class="is-default">
          <input type="checkbox" :checked="rule.default_resolution" :data-testid="'xiao-price-default-' + index" @change="setDefault(index, $event)" />
          <span>{{ field('defaultResolution') }}</span>
        </label>
        <div class="cost">
          <small>{{ label('estimate') }}</small>{{ estimate(rule) }}
        </div>
        <div v-if="referenceMultiplier > 1" class="cost reference">
          <small>{{ label('refEstimate') }}</small>{{ allowsReferenceVideo(rule) ? estimate(rule, referenceMultiplier) : '—' }}
        </div>
        <button type="button" class="trash" :title="t('common.delete')" @click="removePricing(index)"><Icon name="trash" size="sm" /></button>
      </div>
    </div>
    <p v-else class="empty-line">{{ label('noPrice') }}</p>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { getVideoCapabilities, type VideoCapabilities } from './videoCapabilities'
import {
  createXiaoVideoPricingRule,
  isEmptyVideoRule,
  type XiaoVideoModelMapping,
  type XiaoVideoPricingRule
} from './xiaoVideoPricing'

const props = withDefaults(defineProps<{
  capabilities?: Record<string, VideoCapabilities>
  referenceMultiplier?: number
  setupOnly?: boolean
  mappingOnly?: boolean
  pricingOnly?: boolean
}>(), { capabilities: () => ({}), referenceMultiplier: 1 })
const pricing = defineModel<XiaoVideoPricingRule[]>('pricing', { required: true })
const mappings = defineModel<XiaoVideoModelMapping[]>('mappings', { required: true })
const { t } = useI18n()
const label = (key: string) => t('admin.xiaoVideo.' + key)
const field = (key: string) => t('admin.accounts.xiaoapi.' + key)
const publicNames = computed(() => [...new Set(mappings.value.map(m => m.from.trim()).filter(id => id && !id.endsWith('*')))])
const rateCounts = computed(() => {
  const counts = new Map<string, number>()
  for (const rule of pricing.value) {
    const id = rule.model.trim()
    counts.set(id, (counts.get(id) ?? 0) + 1)
  }
  return counts
})

function rateCount(mapping: XiaoVideoModelMapping) {
  return rateCounts.value.get(mapping.from.trim()) ?? 0
}

function allowsReferenceVideo(rule: XiaoVideoPricingRule) {
  const id = rule.model.trim()
  const mapped = mappings.value.find(m => m.from.trim() === id)
  const cap = getVideoCapabilities(props.capabilities, id, mapped?.to ?? id)
  return cap?.supports_guidances !== false && cap?.max_references?.video !== 0
}

function capabilityLabels(mapping: XiaoVideoModelMapping) {
  const cap = getVideoCapabilities(props.capabilities, mapping.from, mapping.to)
  if (!cap) return []
  const tags: string[] = []
  if (cap.durations?.length) tags.push(cap.durations.join(' / ') + ' s')
  if (cap.aspect_ratios?.length) tags.push(cap.aspect_ratios.join(' · '))
  if (cap.requires_start_frame) tags.push(label('startRequired'))
  else if (cap.supports_start_frame) tags.push(label('startFrame'))
  if (cap.supports_end_frame) tags.push(label('endFrame'))
  if (cap.supports_guidances === false) return tags
  for (const key of ['image', 'video', 'audio']) {
    const max = cap.max_references?.[key]
    if (max != null && max > 0) tags.push(label(key + 's') + ' ×' + max)
  }
  return tags
}

const pendingRename = new WeakMap<XiaoVideoModelMapping, string>()
function renameMapping(mapping: XiaoVideoModelMapping, value: string) {
  const previous = pendingRename.get(mapping) ?? mapping.from.trim()
  const next = value.trim()
  mapping.from = value
  if (props.mappingOnly) return
  if (!previous || previous === next || previous.endsWith('*')) return
  // Keep the last unique name across an empty field or a temporary collision while typing.
  if (mappings.value.some(other => other !== mapping && other.from.trim() === previous)) return
  if (!next || next.endsWith('*') || rateCounts.value.has(next) || mappings.value.some(other => other !== mapping && other.from.trim() === next)) {
    pendingRename.set(mapping, previous)
    return
  }
  pendingRename.delete(mapping)
  for (const rule of pricing.value) {
    if (rule.model.trim() === previous) rule.model = next
  }
}

function addPricing(model = '') {
  const placeholder = model && pricing.value.find(isEmptyVideoRule)
  const next = placeholder || createXiaoVideoPricingRule()
  next.default_resolution = model ? !rateCounts.value.has(model) : pricing.value.length === 0
  next.model = model
  if (!placeholder) pricing.value.push(next)
}

function removePricing(index: number) {
  const [removed] = pricing.value.splice(index, 1)
  const next = pricing.value.find(r => r.model.trim() === removed.model.trim())
  if (removed.default_resolution && next) next.default_resolution = true
}

function setDefault(index: number, event: Event) {
  const selected = pricing.value[index]
  selected.default_resolution = (event.target as HTMLInputElement).checked
  if (!selected.default_resolution) return
  for (const rule of pricing.value) {
    if (rule !== selected && rule.model.trim() === selected.model.trim()) rule.default_resolution = false
  }
}

function estimate(rule: XiaoVideoPricingRule, factor = 1) {
  const cost = rule.cost_per_unit
  if (typeof cost !== 'number' || cost < 0 || !(rule.default_duration > 0)) return '—'
  const amount = cost * (rule.billing_unit === 'per_request' ? 1 : rule.default_duration) * factor
  if (!Number.isFinite(amount)) return '—'
  if (amount > 0 && amount < 0.000001) return '<$0.000001'
  return '$' + amount.toLocaleString('en-US', { minimumFractionDigits: 2, maximumFractionDigits: 6 })
}
</script>

<style scoped>
.rates-editor { container-type: inline-size; padding: 0 18px 18px; font-size: 13px }
.rates-bar, .rates-bar h3, .map-actions, .limits, .add-rate, .is-default { display: flex; align-items: center; gap: 8px }
.rates-bar { padding: 16px 0 10px; flex-wrap: wrap }
.rates-bar small { flex: 1 1 240px; line-height: 1.5 }
.rates-bar h3 { font-weight: 600 }
.rates-bar h3 span, .limits span { padding: 2px 6px; background: var(--adm-raised); border-radius: 4px; color: var(--adm-muted); font-size: 11px }
.rates-bar button { margin-left: auto }
.rates-grid { border: 1px solid var(--adm-line); border-radius: 8px; overflow: hidden }
.price-row, .map-row { display: grid; align-items: center; gap: 10px; padding: 8px 12px; overflow-wrap: anywhere }
.map-row { grid-template-columns: minmax(0, 1fr) minmax(0, 1.2fr) minmax(0, 2.05fr) auto }
.map-actions { min-width: 108px; justify-content: flex-end }
.headings.map-row::after { content: ''; width: 108px }
.price-row { grid-template-columns: minmax(0, 2.4fr) 1fr 1.1fr 1.25fr .9fr .55fr 1.1fr 28px }
.with-ref .price-row { grid-template-columns: minmax(0, 2.4fr) 1fr 1.1fr 1.25fr .9fr .55fr 1.1fr 1.1fr 28px }
.headings { background: var(--adm-raised); color: var(--adm-muted); font-size: 12px }
.entry { border-top: 1px solid var(--adm-line) }
.entry:focus-within { background: color-mix(in srgb, var(--adm-selected) 40%, transparent) }
.entry label { min-width: 0 }
.entry .input { width: 100%; min-width: 0; padding-inline: 9px }
.entry .input[type=number] { appearance: textfield; -moz-appearance: textfield }
.entry input::-webkit-inner-spin-button { appearance: none }
.entry label > span, .cost small { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%) }
.empty-line, small { color: var(--adm-muted); font-size: 12px }
.empty-line { padding: 10px 12px; border-radius: 6px; background: var(--adm-raised) }
.limits { flex-wrap: wrap; gap: 4px }
.limits span { font-size: 12px; line-height: 18px; color: var(--adm-text) }
.add-rate { color: var(--adm-accent); font-size: 12px; gap: 4px }
.missing { color: #ce8426 }
.trash { width: 28px; height: 28px; border-radius: 5px; display: grid; place-items: center; color: var(--adm-muted) }
.trash:hover:enabled { background: var(--adm-hover); color: #ec5865 }
.is-default input { margin-left: 4px; width: 15px; height: 15px; border-radius: 4px }
.cost { font-weight: 600; font-variant-numeric: tabular-nums }
.reference { color: var(--adm-accent) }
@container (max-width: 900px) {
  .headings, .headings.map-row::after { display: none }
  .entry { align-items: end; grid-template-columns: repeat(4,minmax(0,1fr)); gap: 10px; padding: 13px }
  .with-ref .price-row { grid-template-columns: repeat(4,minmax(0,1fr)) }
  .entry:nth-child(2) { border: none }
  .entry label > span, .cost small { position: static; height: auto; width: auto; clip-path: none; display: block; color: var(--adm-muted); font-size: 12px; padding-bottom: 4px; font-weight: 400 }
  .map-row label, .public-id { grid-column: span 2 }
  .limits { grid-column: span 3; align-self: center }
  .map-actions { min-width: 0; flex-wrap: wrap }
  .is-default, .entry > .trash { align-self: center }
  .is-default > span { padding: 0 !important }
  .entry > .trash { justify-self: end }
}
@container (max-width: 550px) {
  .entry, .with-ref .price-row { grid-template-columns: repeat(2,minmax(0,1fr)); padding: 10px }
  .limits { grid-column: 1 / -1 }
  .map-actions, .entry > .trash { grid-column: 2 }
  .rates-bar small { order: 3; flex-basis: 100% }
}
@media (max-width: 600px) { .rates-editor { padding: 0 12px 12px } }
</style>
