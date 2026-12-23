<template>
  <section class="quota" aria-label="素材配额">
    <div class="ml-row">
      <span class="tier-icon"><Icon name="database" size="md" /></span>
      <div>
        <strong>{{ mediaTiers[usage.tier] }}</strong>
        <p class="ml-note">私人空间</p>
      </div>
    </div>
    <div v-for="meter in meters" :key="meter.label" class="meter" :class="{ traffic: meter.traffic, full: meter.value >= meter.limit }">
      <div class="ml-row ml-wrap">
        <span>{{ meter.label }}</span>
        <span class="ml-note ml-push"><strong>{{ formatMediaBytes(meter.value) }}</strong> / {{ formatMediaBytes(meter.limit) }}</span>
      </div>
      <div class="track"><span :style="{ width: meter.limit ? Math.min(100, 100 * meter.value / meter.limit) + '%' : '100%' }" /></div>
    </div>
    <button type="button" class="ml-btn ml-flat" @click="open">
      {{ usage.overage_enabled ? '付费上限 $' + usage.monthly_cap : '用量与费用' }}
      <Icon name="chevronRight" size="xs" />
    </button>
  </section>
  <MediaDialog v-if="show" title="用量与费用" :locked="saving" @close="show = false">
    <div v-if="usage.lifetime_spend != null" class="ml-stack">
      <p class="ml-row"><strong>{{ mediaTiers[usage.tier] }}</strong><span class="ml-note ml-push">等级长期有效</span></p>
      <p class="ml-row">累计模型消费<span class="ml-push">{{ money(usage.lifetime_spend) }}</span></p>
      <p v-if="usage.tier_mode === 'auto' && usage.next_tier && usage.next_min_spend != null" class="upgrade">
        再消费 {{ money(Math.max(0, usage.next_min_spend - usage.lifetime_spend)) }} 可升级为 {{ mediaTiers[usage.next_tier] }}
      </p>
      <p class="ml-note">{{ usage.tier_mode === 'manual' ? '当前等级已单独设置。' : '按已结算的模型消费自动升级，充值金额不计入。' }}</p>
    </div>
    <div class="ml-stack">
      <p class="ml-row"><strong>{{ usage.period }} 流量</strong></p>
      <p class="ml-row">已计入流量<span class="ml-push">{{ formatMediaBytes(usage.traffic_bytes) }} / {{ formatMediaBytes(usage.traffic_limit_bytes) }}</span></p>
      <p class="ml-row">已减免流量<span class="ml-push">{{ formatMediaBytes(usage.free_bytes) }}</span></p>
      <p class="ml-row">本月超额费用<span class="ml-push">{{ money(usage.overage_cost) }}</span></p>
    </div>
    <div class="ml-message ml-stack">
      <p>历史任务的播放和下载不计素材库流量。成片存入素材库后，首次播放和首次下载各免一份文件流量。缩略图和本地缓存命中均免费。</p>
      <p>查看原图、播放、下载或引用时，如需扣量，会先提示本次用量。确认后，直连文件获取临时访问权限时扣量，其他文件开始读取时扣量。中途停止仍按整份文件计算。5 分钟内重试同一文件的同一操作不重复扣量。</p>
      <p>刷新页面会清空内存缓存。每月 1 日零点（北京时间）重置额度，1 GB = 10 亿字节。</p>
    </div>
    <template v-if="usage.allow_overage || usage.overage_enabled">
      <div class="ml-stack">
        <div class="ml-row">
          <strong>超额付费</strong>
          <span class="ml-note">{{ usage.overage_enabled ? '已开启' : '未开启' }}</span>
          <span class="ml-push">{{ money(usage.price_per_gb) }} / GB</span>
        </div>
        <template v-if="usage.overage_enabled">
          <p>当月封顶 {{ money(usage.monthly_cap) }}。到达上限后停止超额读取。</p>
        </template>
        <template v-else>
          <label class="ml-stack">每月最多扣款（$）
            <input v-model="cap" class="ml-field" type="number" min="0.01" max="10000" step="0.01" inputmode="decimal" placeholder="请填写 0.01 至 10000">
          </label>
          <label class="ml-row consent">
            <input v-model="accepted" type="checkbox">
            <span>同意每月用完额度后，按上述单价从账户余额扣款，达到月度上限后停止超额读取。可随时关闭，等级或价格变动后需重新确认。</span>
          </label>
        </template>
      </div>
      <p v-if="error" class="ml-error" role="alert">{{ error }}</p>
      <div class="ml-row ml-end">
        <button class="ml-btn" type="button" :disabled="saving" @click="show = false">取消</button>
        <button type="button" class="ml-btn" :class="usage.overage_enabled ? 'ml-danger' : 'ml-primary'"
          :disabled="saving || (!usage.overage_enabled && (!accepted || !validCap))" @click="save">
          {{ usage.overage_enabled ? '关闭超额付费' : '确认开启' }}
        </button>
      </div>
    </template>
    <p v-else class="ml-note">用完本月流量后将暂停超额读取，不会从账户余额扣款。</p>
  </MediaDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import Icon from '@/components/icons/Icon.vue'
import { formatMediaBytes, mediaLibrary, mediaTiers, type MediaUsage } from '@/api/mediaLibrary'
import MediaDialog from './MediaDialog.vue'
const props = defineProps<{ usage: MediaUsage }>()
const emit = defineEmits<{ updated: [value: MediaUsage] }>()
const meters = computed(() => [
  { label: '存储空间', traffic: false, value: props.usage.storage_bytes, limit: props.usage.storage_limit_bytes },
  { label: '本月流量', traffic: true, value: props.usage.traffic_bytes, limit: props.usage.traffic_limit_bytes },
])
const show = ref(false)
const saving = ref(false)
const error = ref('')
const cap = ref<number | ''>('')
const accepted = ref(false)
const validCap = computed(() => typeof cap.value === 'number' && cap.value >= 0.01 && cap.value <= 10000 && Number(cap.value.toFixed(2)) === cap.value)
function money(value: number) {
  return '$' + value.toLocaleString('en-US', { minimumFractionDigits: 2, maximumFractionDigits: 6 })
}
function open() {
  accepted.value = false
  cap.value = ''
  error.value = ''
  show.value = true
}
watch(() => [props.usage.price_per_gb, props.usage.tier, props.usage.allow_overage], () => { accepted.value = false })
async function save() {
  const enable = !props.usage.overage_enabled
  if (saving.value || (enable && (!accepted.value || !validCap.value))) return
  saving.value = true
  try {
    const updated = await mediaLibrary.overage(enable, props.usage.price_per_gb, enable ? Number(cap.value) : undefined)
    emit('updated', updated)
    show.value = false
  } catch {
    error.value = '设置未保存，请刷新页面确认等级、单价与月度上限。'
  } finally {
    saving.value = false
  }
}
</script>

<style scoped>
.quota { display:grid; grid-template-columns:max-content minmax(0,1fr) minmax(0,1fr) max-content; gap:clamp(18px,3vw,54px); align-items:center; padding:16px 20px; background:var(--ml-panel); border:1px solid var(--ml-line); border-radius:12px }
strong { color:var(--ml-ink); font-weight:600 }
.tier-icon { background:var(--ml-selected); color:var(--ml-blue); display:grid; place-items:center; width:36px; height:36px; border-radius:11px }
.track { height:5px; overflow:hidden; background:var(--ml-inset); border-radius:6px; margin-top:9px }
.upgrade { color:var(--ml-teal); font-weight:550 }
.track span { display:block; height:100%; background:var(--cr-focus,#84b2fd); border-radius:6px }
.traffic .track span { background:var(--ml-teal) }
.full .track span { background:var(--ml-bad) }
.consent { align-items:flex-start; cursor:pointer; font-size:12px }
.consent input { margin-top:3px }
@media (max-width:1040px) {
  .quota { grid-template-columns:1fr 1fr; gap:12px 24px; padding:14px }
  .quota > button { grid-column:2; grid-row:1; justify-self:end }
}
@media (max-width:560px) {
  .quota { grid-template-columns:1fr max-content }
  .meter { grid-column:span 2 }
}
</style>
