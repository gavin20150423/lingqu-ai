<template>
  <section class="ops-workspace" :aria-label="titles[tab]">
    <header v-if="tab !== 'balances'" class="op-bar">
      <template v-if="tab === 'profit'">
        <label for="op-business-day">统计日期</label>
        <input id="op-business-day" v-model="date" type="date" :max="today" @change="ensureDate" />
        <button class="op-action" type="button" :disabled="date === today" @click="date = today">今天</button>
        <span class="op-meta">北京时间</span>
      </template>
      <template v-else>
        <strong>{{ titles[tab] }}</strong>
        <RouterLink v-if="tab === 'costs'" to="/admin/price-center?tab=accounts">核对账号计费 ↗</RouterLink>
        <RouterLink v-else-if="tab === 'video'" to="/admin/price-center?tab=video">查看统一售价 ↗</RouterLink>
        <RouterLink v-if="tab === 'costs' || tab === 'video'" to="/admin/upstreams?tab=tasks">后台任务中心 ↗</RouterLink>
      </template>
      <button type="button" class="op-btn op-push" :disabled="refreshing" @click="refresh">
        <Icon name="refresh" size="sm" :class="{ 'animate-spin': refreshing }" />刷新数据
      </button>
    </header>
    <OpsProfitPanel v-if="tab === 'profit'" :key="key" :date="date" :reports-allowed="reportsAllowed" @date="date = $event" />
    <OpsBalancePanel v-else-if="tab === 'balances'" :key="key" :probe-allowed="probeAllowed" :manage="manage" :isolated="isolated" :preview="preview" />
    <OpsPricePanel v-else-if="tab === 'costs' || tab === 'video'" :key="key" :tab="tab" :manage="manage" :isolated="isolated" :probe-allowed="probeAllowed" />
    <OpsSystemPanel v-else :key="key" :tab="tab" :manage="manage" :isolated="isolated" :probe-allowed="probeAllowed" />
  </section>
</template>

<script setup lang="ts">
import { computed, onScopeDispose, ref } from 'vue'
import Icon from '@/components/icons/Icon.vue'
import OpsBalancePanel from './OpsBalancePanel.vue'
import OpsPricePanel from './OpsPricePanel.vue'
import OpsProfitPanel from './OpsProfitPanel.vue'
import OpsSystemPanel from './OpsSystemPanel.vue'

const props = defineProps<{ tab: string; writable: boolean; probeAllowed: boolean; reportsAllowed?: boolean; manage?: boolean; isolated?: boolean; preview?: boolean }>()
const titles: Record<string, string> = {
  balances: '上游余额', costs: '上游成本追踪', video: '视频规格报价', profit: '经营分析',
  alerts: '推送与告警', diagnostics: '调度运行状况'
}
const today = new Intl.DateTimeFormat('sv-SE', { timeZone: 'Asia/Shanghai' }).format(new Date())
const date = ref(today)
const revision = ref(0)
const key = computed(() => [props.tab, revision.value, props.tab === 'profit' ? date.value : '', props.preview, props.isolated].join(':'))
const refreshing = ref(false)
let delay: ReturnType<typeof setTimeout>
function refresh() {
  revision.value++
  refreshing.value = true
  delay = setTimeout(() => { refreshing.value = false }, 800)
}
function ensureDate() {
  if (!date.value || date.value > today) date.value = today
}
onScopeDispose(() => clearTimeout(delay))
</script>

<style src="./OpsPanel.css"></style>
