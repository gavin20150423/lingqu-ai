<template>
  <section class="op-box">
    <div class="op-top">
      <h3>分组缓存命中率</h3>
      <span class="op-meta">近 24 小时 · 北京时间</span>
      <input v-if="groups.length" v-model="query" class="op-push" type="search" placeholder="搜索分组名称或 ID" aria-label="搜索缓存分组" />
    </div>
    <template v-if="current">
      <div class="op-table cache-list">
        <table>
          <thead>
            <tr><th>分组</th><th>请求数</th><th>读取 Token</th><th>24 小时命中率</th><th>今日命中率</th><th>逐小时趋势</th></tr>
          </thead>
          <tbody>
            <tr v-for="group in filtered" :key="group.group_id" :class="{ selected: group === current }">
              <td><b>{{ group.group_name || '#' + group.group_id }}</b></td>
              <td>{{ num(group.requests_24h) }}</td>
              <td>{{ num(group.read_tokens_24h) }}</td>
              <td v-for="period in periods" :key="period">
                <template v-if="hasInput(group, period)">
                  <b>{{ pct(group[`cache_hit_rate_${period}`]) }}</b>
                  <small>最高 {{ pct(group[`max_cache_hit_rate_${period}`]) }} · 最低 {{ pct(group[`min_cache_hit_rate_${period}`]) }}</small>
                </template>
                <span v-else class="op-meta">暂无输入</span>
              </td>
              <td><button type="button" class="op-action" :aria-pressed="current === group" @click="chosen = group.group_id">
                {{ group === current ? '当前分组' : '查看趋势' }}
              </button></td>
            </tr>
          </tbody>
        </table>
      </div>
      <div class="op-top">
        <b>{{ current.group_name || '#' + current.group_id }}</b>
        <span class="op-meta">每小时 Token 与缓存命中率</span>
      </div>
      <div v-if="points.length" class="cache-chart">
        <Line :data="chart" :options="options" aria-label="分组逐小时 Token 与缓存命中率" />
      </div>
      <p v-else class="op-state">暂无逐小时记录</p>
      <p class="op-notice">命中率按缓存读取量占输入、缓存写入和缓存读取总量的比例计算。最高和最低值只统计有输入的小时，今日从零点开始计算。</p>
    </template>
    <p v-else class="op-state">{{ groups.length ? '没有符合筛选条件的分组' : '近 24 小时暂无可用的分组缓存数据' }}</p>
  </section>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { Chart, CategoryScale, LinearScale, PointElement, LineElement, Tooltip, Legend, type ChartOptions } from 'chart.js'
import { Line } from 'vue-chartjs'
import { isDark } from '@/composables/useAppearance'
import { matches, num, when, type OpsCacheGroup } from './OpsData'

Chart.register(CategoryScale, LinearScale, PointElement, LineElement, Tooltip, Legend)
const props = defineProps<{ groups: OpsCacheGroup[] }>()
const periods = ['24h', 'today'] as const
const query = ref('')
const chosen = ref('')
const filtered = computed(() => props.groups.filter(g => matches(query.value, g.group_id, g.group_name)))
const current = computed(() => filtered.value.find(g => g.group_id === chosen.value) ?? filtered.value[0])
const points = computed(() => current.value?.hourly ?? [])

function hasInput(g: OpsCacheGroup, p: typeof periods[number]) {
  return g[`input_tokens_${p}`] + g[`cache_creation_tokens_${p}`] + g[`read_tokens_${p}`] > 0
}
function pct(n?: number | null) {
  return n == null ? '—' : num(n, 2) + '%'
}
const series = [
  ['输入', 'input_tokens', '#5285f4'], ['输出', 'output_tokens', '#0ca889'],
  ['缓存写入', 'cache_creation_tokens', '#ea992e'], ['缓存读取', 'read_tokens', '#13adc9']
] as const
const chart = computed(() => ({
  labels: points.value.map(p => when(p.at).slice(-5)),
  datasets: [
    ...series.map(([label, key, color]) => ({
      label, borderColor: color, backgroundColor: color, data: points.value.map(p => p[key])
    })),
    {
      label: '命中率', yAxisID: 'rate', borderDash: [4, 4], borderColor: '#9877fa', backgroundColor: '#9877fa',
      data: points.value.map(p => p.input_tokens + p.cache_creation_tokens + p.read_tokens > 0 ? p.cache_hit_rate : null)
    }
  ]
}))
const options = computed<ChartOptions<'line'>>(() => {
  const color = isDark.value ? '#a3b1c6' : '#55647b'
  return {
    responsive: true, maintainAspectRatio: false, animation: false,
    interaction: { intersect: false, mode: 'index' },
    elements: { line: { borderWidth: 2 }, point: { radius: 1.5, hoverRadius: 4 } },
    plugins: {
      legend: { labels: { color, usePointStyle: true, boxHeight: 7 } },
      tooltip: { callbacks: {
        title: items => {
          const point = points.value[items[0]?.dataIndex]
          return point ? when(point.at) + ' · ' + num(point.requests) + ' 次请求' : ''
        },
        label: item => item.dataset.label + '  ' + (item.dataset.yAxisID === 'rate' ? pct(item.parsed.y) : num(item.parsed.y))
      } }
    },
    scales: {
      x: { ticks: { color, maxRotation: 0 }, grid: { display: false } },
      y: { beginAtZero: true, ticks: { color }, grid: { color: 'rgba(130,145,165,.16)' } },
      rate: { min: 0, max: 100, position: 'right', ticks: { color, callback: n => n + '%' }, grid: { display: false } }
    }
  }
})
</script>

<style scoped>
.ops-workspace .cache-list { max-height: 285px }
.cache-list .selected td { background: color-mix(in srgb, var(--adm-accent) 6%, transparent) }
.cache-list .selected button { font-weight: 600 }
.cache-chart { position: relative; height: 250px; padding: 10px 16px }
</style>
