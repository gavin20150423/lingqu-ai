<template>
  <MediaDialog v-if="request" :key="request.quote.access_id" title="确认使用流量" @close="request.settle(false)">
    <div class="ml-row asset-info">
      <span class="action-icon">
        <Icon :name="request.action === '下载' ? 'download' : request.action === '播放' ? 'play' : request.action === '查看' ? 'eye' : 'link'" size="md" />
      </span>
      <strong class="ml-truncate" :title="request.fileName">{{ request.fileName }}</strong>
      <span class="ml-push ml-note">{{ formatMediaBytes(request.quote.size_bytes) }}</span>
    </div>
    <p v-if="request.renewed" role="status" class="renewed">上次确认已过期或额度有变，请重新核对本次用量。</p>
    <dl class="ml-stack summary">
      <div class="ml-row amount">
        <dt>本次扣除流量</dt>
        <dd class="ml-push">{{ formatMediaBytes(request.quote.traffic_bytes) }}</dd>
      </div>
      <div v-if="request.quote.free_bytes" class="ml-row">
        <dt>已减免</dt><dd class="ml-push">{{ formatMediaBytes(request.quote.free_bytes) }}</dd>
      </div>
      <div class="ml-row">
        <dt>扣除后本月剩余</dt><dd class="ml-push">{{ formatMediaBytes(request.quote.remaining_bytes) }}</dd>
      </div>
      <div class="ml-row" :class="{ paid: request.quote.cost > 0 }">
        <dt>超额费用<span v-if="request.quote.paid_bytes">（{{ formatMediaBytes(request.quote.paid_bytes) }}）</span></dt>
        <dd class="ml-push">{{ request.quote.cost > 0 ? '余额扣款 $' + price(request.quote.cost) : '无' }}</dd>
      </div>
    </dl>
    <p class="terms">
      <template v-if="request.quote.direct">确认后，获取临时访问权限即按完整文件扣量。中途停止或网络中断仍会扣除上述额度。</template>
      <template v-else>开始读取后按完整文件大小扣量，中途停止也会扣除上述额度。</template>
      <span>5 分钟内对同一文件重试{{ request.action }}不会重复扣量。命中本地缓存免费。</span>
    </p>
    <footer class="ml-row ml-end">
      <button class="ml-btn" type="button" @click="request.settle(false)">取消</button>
      <button class="ml-btn ml-primary" type="button" @click="request.settle(true)">确认{{ request.action }}</button>
    </footer>
  </MediaDialog>
</template>

<script setup lang="ts">
import { onBeforeUnmount } from 'vue'
import { pendingMediaAccess as request } from '@/api/mediaAccess'
import { formatMediaBytes } from '@/api/mediaLibrary'
import Icon from '@/components/icons/Icon.vue'
import MediaDialog from './MediaDialog.vue'

const price = (cost: number) => cost.toLocaleString('en-US', { minimumFractionDigits: 2, maximumFractionDigits: 8 })
onBeforeUnmount(() => { while (request.value) request.value.settle(false) })
</script>

<style scoped>
.asset-info strong { font-size:14px; font-weight:600; color:var(--ml-ink) }
.asset-info .ml-note { white-space:nowrap }
.action-icon { display:grid; place-items:center; flex:none; width:32px; height:32px; color:var(--ml-blue); background:var(--ml-selected); border-radius:9px }
.renewed, .paid { color:var(--ml-bad) }
.summary { padding:14px; background:var(--ml-inset); border-radius:11px }
.summary .ml-row { flex-wrap:wrap }
.summary dd { color:var(--ml-ink); font-weight:550 }
.summary .paid dd { color:inherit }
.amount { border-bottom:1px solid var(--ml-control); padding-bottom:10px }
.amount dd { font-size:20px; color:var(--ml-teal); font-weight:650 }
.terms { line-height:1.75 }
.terms span { display:block; color:var(--ml-muted); font-size:12px }
footer button { min-width:84px }
</style>
