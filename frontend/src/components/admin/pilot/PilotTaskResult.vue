<template>
  <div class="task-result">
    <div class="op-bar">
      <b class="op-dot" :class="labels[result.status]?.[1]">{{ labels[result.status]?.[0] || '结果未知' }}</b>
      <span class="op-meta">
        <template v-if="result.started_at && result.manual != null">{{ result.manual ? '手动' : '定时' }} · </template>
        <template v-if="result.started_at">
          {{ when(result.started_at, true) }}
          <template v-if="history && result.finished_at"> 至 {{ when(result.finished_at, true) }}</template>
        </template>
        <template v-else>完成于 {{ when(result.finished_at, true) }}</template>
      </span>
    </div>
    <div class="counts">
      <span>检查 {{ num(result.checked) }}</span>
      <span>尝试 {{ num(result.attempted) }}</span>
      <span :class="{ 'op-ok': result.succeeded }">成功 {{ num(result.succeeded) }}</span>
      <span :class="{ 'op-bad': result.failed }">失败 {{ num(result.failed) }}</span>
      <span>跳过 {{ num(result.skipped) }}</span>
    </div>
    <p v-if="result.message" class="op-meta">{{ result.message }}</p>
  </div>
</template>

<script setup lang="ts">
import type { PilotTaskRun } from './api'
import { num, when } from './OpsData'

defineProps<{ result: PilotTaskRun; history?: boolean }>()
const labels: Record<PilotTaskRun['status'], [string, string]> = {
  success: ['成功', 'op-ok'], partial: ['部分完成', 'op-warn'],
  failed: ['失败', 'op-bad'], skipped: ['已跳过', 'op-meta']
}
</script>

<style scoped>
.task-result { display:grid; gap:4px; min-width:0; overflow-wrap:anywhere }
.counts { display:flex; flex-wrap:wrap; gap:2px 12px; font-size:12px }
</style>
