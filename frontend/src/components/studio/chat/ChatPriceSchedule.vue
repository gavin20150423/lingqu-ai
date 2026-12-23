<template>
  <section class="schedule" aria-label="分时价格">
    <header>
      <b>分时价格</b>
      <span>{{ tariff.timezone === 'Asia/Shanghai' ? '北京时间' : tariff.timezone }}{{ tariff.weekdays ? ' · 仅工作日' : '' }}</span>
    </header>
    <div v-for="row in current.rows" :key="row.multiplier" class="period" :class="{ active:row.active }">
      <div class="timing">
        <b>{{ row.label }} {{ row.multiplier }}×</b>
        <span v-if="row.active" class="now">当前</span>
        <span>{{ row.times }}</span>
      </div>
      <div class="prices">
        <span>输入 <b>{{ money(row.input*1e6) }}</b></span>
        <span>输出 <b>{{ money(row.output*1e6) }}</b></span>
        <span v-if="row.cacheRead!=null">缓存读取 <b>{{ money(row.cacheRead*1e6) }}</b></span>
      </div>
    </div>
    <footer>每百万 Token · 已计入当前分组倍率{{ tariff.keyPeak ? '，分组倍率也会随时间变化' : '' }}</footer>
  </section>
</template>

<script setup lang="ts">
import { money } from './catalog'
import type { ChatTariff, CurrentTariff } from './priceSchedule'

defineProps<{tariff: ChatTariff; current: CurrentTariff}>()
</script>

<style scoped>
.schedule { display:grid; gap:6px; font-size:12px; color:var(--soft); line-height:1.55 }
header,.timing,.prices { display:flex; gap:4px 10px; align-items:baseline; flex-wrap:wrap }
header { justify-content:space-between }
header b,.timing b,.prices b { font-weight:580; color:var(--cr-blue, #e2ebff) }
header b { font-size:13px }
.period { border:1px solid var(--edge); border-radius:9px; padding:8px 11px; min-width:0 }
.active { border-color:var(--cr-teal-line, #4ac4ce63); background:var(--cr-teal-soft, #38ccde0b) }
.active .timing b,.now { color:var(--cyan) }
.now { font-size:11px; border-radius:4px; padding:0 5px; background:var(--cr-teal-soft, #38ccde1a) }
.timing span:last-child { overflow-wrap:anywhere; font-size:11.5px }
.prices { margin-top:3px; column-gap:16px }
.prices span { white-space:nowrap }
footer,header span { color:var(--dim); font-size:11.5px }
</style>
