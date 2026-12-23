<template>
  <div class="overview">
    <section class="welcome">
      <StudioFlow />
      <div>
        <time>{{ date }}</time>
        <h1>{{ greeting }}，{{ name }}</h1>
        <div class="shortcuts">
          <RouterLink v-if="menu?.chat !== false" to="/chat" class="primary"><Icon name="sparkles" size="sm"/>开始对话<Icon name="arrowRight" size="sm"/></RouterLink>
          <RouterLink v-if="menu?.keys !== false" to="/keys?create=1"><Icon name="plus" size="sm"/>创建密钥</RouterLink>
        </div>
      </div>
    </section>
    <button v-if="failed" class="notice" @click="$emit('reload',days)">部分数据加载失败，点击重试</button>
    <section class="stats">
      <component v-for="m in metrics" :key="m.label" :is="menu?.[m.to.slice(1)] === false ? 'div' : 'RouterLink'"
        v-bind="menu?.[m.to.slice(1)] === false ? {} : { to: m.to }" class="metric panel" :style="{ '--tone': m.color }">
        <div><Icon :name="m.icon" size="sm"/>{{ m.label }}</div>
        <b>{{ m.value }}</b><small>{{ m.detail }}</small>
        <svg v-if="trend.length > 1 && m.line" viewBox="0 0 100 45" aria-hidden="true">
          <defs><linearGradient :id="m.icon" x1="0" y1="0" x2="0" y2="1"><stop stop-color="currentColor" stop-opacity=".25"/><stop offset="1" stop-color="currentColor" stop-opacity="0"/></linearGradient></defs>
          <path :d="m.line + ' L100 45 H0Z'" :fill="'url(#'+m.icon+')'"/>
          <path :d="m.line" stroke="currentColor" fill="none" stroke-width="1.6"/>
        </svg>
      </component>
    </section>
    <div class="graphs" :aria-busy="loading">
      <section class="panel">
        <header>
          <h2>用量趋势</h2>
          <div class="range"><button v-for="n in [7,30]" :key="n" :class="{ active: days === n }" :disabled="loading" @click="$emit('reload',n)">近 {{ n }} 天</button></div>
        </header>
        <div class="legend"><span><i/>输入 Token</span><span><i/>输出 Token</span></div>
        <div class="chart">
          <Line v-if="trend.length" :data="lines" :options="options" />
          <p v-else>{{ loading ? '加载中…' : '暂无用量数据' }}</p>
        </div>
      </section>
      <section class="panel mix">
        <header><h2>模型分布</h2><small>近 {{ days }} 天 · Token</small></header>
        <div v-if="total" class="distribution">
          <div class="circle">
            <Doughnut :data="rings" :options="donutOptions"/>
            <div><b>{{ short(total) }}</b><small>总 Token</small></div>
          </div>
          <div class="models">
            <div v-for="(model,i) in top" :key="model.model">
              <i :style="{background: colors[i]}"/><span :title="model.model">{{ model.model }}</span>
              <b>{{ (model.total_tokens/total*100).toFixed(1) }}%</b>
            </div>
          </div>
        </div>
        <p v-else>{{ loading ? '加载中…' : '暂无模型调用' }}</p>
      </section>
    </div>
    <section class="panel recent">
      <header><h2>最近调用</h2><RouterLink v-if="menu?.usage !== false" to="/usage">查看全部<Icon name="arrowRight" size="xs"/></RouterLink></header>
      <div class="table-wrap">
        <table>
          <thead><tr><th>模型</th><th>Token</th><th>耗时</th><th>费用</th><th>调用时间</th></tr></thead>
          <tbody>
            <tr v-for="log in recent.slice(0,5)" :key="log.id">
              <td><span><ModelIcon :model="log.model" size="18px"/>{{ log.model }}</span></td>
              <td>{{ (log.input_tokens + log.output_tokens + log.cache_read_tokens + log.cache_creation_tokens).toLocaleString() }}</td>
              <td>{{ log.duration_ms == null ? '—' : log.duration_ms + ' ms' }}</td>
              <td>${{ log.actual_cost.toFixed(5) }}</td>
              <td>{{ new Date(log.created_at).toLocaleString('zh-CN', { hour12:false }) }}</td>
            </tr>
          </tbody>
        </table>
      </div>
      <p v-if="!recent.length">{{ loading ? '加载中…' : '暂无调用记录' }}</p>
    </section>
    <footer>
      <button @click="copyToClipboard(baseUrl, '已复制 API 地址')"><Icon name="terminal" size="sm"/> {{ baseUrl }} <Icon name="copy" size="xs"/></button>
      <RouterLink v-if="stats && menu?.keys !== false" to="/keys"><Icon name="key" size="sm"/>已启用 {{ stats.active_api_keys }} / {{ stats.total_api_keys }} 把密钥</RouterLink>
      <RouterLink v-if="status && menu?.monitor !== false" to="/monitor"><i :class="health"/>{{ status }}<Icon name="chevronRight" size="xs"/></RouterLink>
    </footer>
  </div>
</template>
<script setup lang="ts">
import { computed } from 'vue'
import { Line, Doughnut } from 'vue-chartjs'
import { Chart, CategoryScale, LinearScale, ArcElement, PointElement, LineElement, Filler, Tooltip, Legend, type ChartOptions, type ScriptableContext } from 'chart.js'
import { useAuthStore } from '@/stores/auth'
import { useAppStore } from '@/stores/app'
import type { HealthState } from '@/api/channelMonitorV2'
import { useClipboard } from '@/composables/useClipboard'
import { isDark } from '@/composables/useAppearance'
import Icon from '@/components/icons/Icon.vue'
import ModelIcon from '@/components/common/ModelIcon.vue'
import StudioFlow from './StudioFlow.vue'
import type { UserDashboardStats } from '@/api/usage'
import type { ModelStat, TrendDataPoint, UsageLog } from '@/types'

Chart.register(CategoryScale, LinearScale, ArcElement, PointElement, LineElement, Filler, Tooltip, Legend)

const props = defineProps<{
  stats: UserDashboardStats | null
  trend: TrendDataPoint[]
  models: ModelStat[]
  recent: UsageLog[]
  baseUrl: string
  health: HealthState
  status: string
  days: number
  loading: boolean
  failed: boolean
}>()
defineEmits<{ reload: [days: number] }>()
const auth = useAuthStore()
const app = useAppStore()
const menu = computed(() => app.cachedPublicSettings?.user_menu_config?.visibility)
const { copyToClipboard } = useClipboard()
const now = new Date()
const date = now.toLocaleDateString('zh-CN', { month:'long', day:'numeric', weekday:'long' })
const greeting = ['夜深了','早上好','下午好','晚上好'][Math.floor(now.getHours()/6)]
const name = computed(() => auth.user?.username || auth.user?.email.split('@')[0] || '朋友')
const short = (n:number) => n >= 1e6 ? (n/1e6).toFixed(2)+'M' : n>=1000 ? +(n/1000).toFixed(1)+'k' : n.toLocaleString()
function spark(values: number[]) {
  const step = 100/Math.max(1, values.length-1)
  const min = Math.min(...values)
  const scale = 30/(Math.max(...values)-min || 1)
  const y = (i:number) => 36-(values[i]-min)*scale
  return values.map((_,i) => i === 0 ? 'M0 '+y(0) :
    `C${(i-.56)*step} ${y(i-1)},${(i-.44)*step} ${y(i)},${i*step} ${y(i)}`).join(' ')
}
const metrics = computed(() => {
  const s = props.stats
  return [
    { label:'今日请求', icon:'bolt', color:'#84adff', value:s?.today_requests.toLocaleString() ?? '—', detail:'累计 '+(s?.total_requests.toLocaleString() ?? '—')+' 次', to:'/usage', line:spark(props.trend.map(t=>t.requests)) },
    { label:'今日 Token', icon:'cube', color:'#71dfd2', value:s?.today_tokens.toLocaleString() ?? '—', detail:'累计 '+(s ? short(s.total_tokens) : '—'), to:'/usage', line:spark(props.trend.map(t=>t.total_tokens)) },
    { label:'今日消费', icon:'dollar', color:'#b79bff', value:s ? '$'+s.today_actual_cost.toFixed(4) : '—', detail:'累计 '+(s ? '$'+s.total_actual_cost.toFixed(2) : '—'), to:'/billing', line:spark(props.trend.map(t=>t.actual_cost)) },
    { label:'平均响应', icon:'clock', color:'#ffc081', value:s ? Math.round(s.average_duration_ms)+' ms' : '—', detail:s ? s.rpm+' RPM · '+short(s.tpm)+' TPM' : '—', to:'/usage', line:props.recent.length > 1 ? spark(props.recent.map(r=>r.duration_ms || 0).reverse()) : '' }
  ] as const
})
const colors = ['#789eff','#a58bff','#5bddce','#ffae77','#525e78']
const sorted = computed(() => [...props.models].filter(m => m.total_tokens > 0).sort((a,b) => b.total_tokens - a.total_tokens))
const total = computed(() => sorted.value.reduce((n,m) => n+m.total_tokens,0))
const top = computed(() => sorted.value.length <= 5 ? sorted.value : [...sorted.value.slice(0,4), {
  model:'其他',total_tokens:sorted.value.slice(4).reduce((n,m)=>n+m.total_tokens,0)
}])
const rings = computed(() => ({
  labels: top.value.map(m=>m.model),
  datasets:[{data:top.value.map(m=>m.total_tokens), backgroundColor:colors, borderColor:isDark.value ? '#12151e' : '#fff', borderWidth:3, borderRadius:4, hoverOffset:3}]
}))
const donutOptions: ChartOptions<'doughnut'> = {
  cutout:'77%', maintainAspectRatio:false, plugins:{legend:{display:false}}
}
const lines = computed(() => ({
  labels:props.trend.map(t=>t.date.slice(5,10).replace('-','/')),
  datasets:(['input_tokens','output_tokens'] as const).map((key,i) => ({
    data:props.trend.map(t=>t[key]), label:i ? '输出' : '输入', borderColor:colors[i], borderWidth:2.4, pointRadius:0, pointHoverRadius:4,
    tension:.35, fill:true,
    backgroundColor:({ chart }: ScriptableContext<'line'>) => {
      const fill = chart.ctx.createLinearGradient(0,0,0,chart.height)
      fill.addColorStop(0, colors[i]+'50')
      fill.addColorStop(1, colors[i]+'00')
      return fill
    }
  }))
}))
const tickColor = computed(() => isDark.value ? '#8b93a9' : '#586d87')
const options = computed<ChartOptions<'line'>>(() => ({
  maintainAspectRatio:false, interaction:{mode:'index',intersect:false}, plugins:{legend:{display:false}},
  scales:{
    x:{grid:{display:false},border:{display:false},ticks:{color:tickColor.value,maxRotation:0,maxTicksLimit:7}},
    y:{beginAtZero:true,border:{display:false,dash:[4,4]},grid:{color:isDark.value ? '#272d39' : '#dce4f0'},ticks:{color:tickColor.value,maxTicksLimit:5,callback:v=>short(Number(v))}}
  }
}))
</script>
<style scoped src="./overview.css"></style>
