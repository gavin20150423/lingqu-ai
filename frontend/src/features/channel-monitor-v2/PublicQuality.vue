<template>
  <section v-if="visible.length" class="quality" aria-label="模型质量巡检">
    <header>
      <Icon name="beaker" size="sm" />
      <h3>模型质量巡检</h3>
      <span v-if="examples" class="sample">示例数据</span>
      <span>鹈鹕骑车 · SVG 动画</span>
      <button type="button" :aria-expanded="explaining" @click="explaining = !explaining">如何判定</button>
    </header>
    <p v-if="explaining" class="method">
      开启视觉评审的计划会将动画首帧和六帧拼图交给评审模型，检查画面、踏板与双脚的配合、车轮转动和动作连贯性。
      同一评审配置下，前 3 次有效结果建立基线，随后取此前最多 7 次参考分数的中位数。低于基线至少 15 分标记波动并冻结基线，连续两轮才提示下降。
      旧版结构分单独展示。未评分和失败的记录不计入基线。分数仅反映这项绘图任务的表现，无法判定模型身份或通用能力。
    </p>
    <div v-for="(item, index) in rows" :key="item.group_id + '/' + item.model" class="result">
      <div class="model">
        <strong>{{ item.model }}</strong>
        <span>{{ displayWorkspaceName(item.group_name) || '#' + item.group_id }}</span>
      </div>
      <QualityGallery :result="item" :thumbnail="index < 2" :examples="examples" :pictures="pictures">
        <template #reading="{ view }">
          <QualityReading :result="item" :on-inspect="view" />
        </template>
      </QualityGallery>
    </div>
    <footer>
      <span>点击柱形查看最近 12 次作品 · 虚线为当前基线，灰色短线表示未评分或旧记录</span>
      <button v-if="visible.length > 2" type="button" :aria-expanded="expanded" @click="expanded = !expanded">
        {{ expanded ? '收起' : '查看全部 ' + visible.length + ' 项' }}
      </button>
    </footer>
  </section>
</template>

<script setup lang="ts">
import { computed, ref, shallowRef, watch } from 'vue'
import type { MonitorDimensions, MonitorFilter } from '@/api/channelMonitorV2'
import { publicQuality, type QualityResult } from '@/api/monitorQuality'
import { displayWorkspaceName } from '@/components/studio/preview'
import Icon from '@/components/icons/Icon.vue'
import QualityReading from './QualityReading.vue'
import QualityGallery from './QualityGallery.vue'

const props = defineProps<{
  filter: MonitorFilter
  groups: MonitorDimensions['groups']
  examples: boolean
  samples?: QualityResult[]
  pictures?: Record<string, string>
  revision: number
}>()
const expanded = ref(false)
const explaining = ref(false)
const results = shallowRef<QualityResult[]>([])

watch(() => [props.examples, props.revision], (_, __, onCleanup) => {
  if (props.examples) {
    results.value = []
    return
  }
  const request = new AbortController()
  onCleanup(() => request.abort())
  // Active checks are independent. Failure here must not hide passive channel telemetry.
  publicQuality(request.signal)
    .then(rows => { if (!request.signal.aborted) results.value = rows })
    .catch(() => { if (!request.signal.aborted) results.value = [] })
}, { immediate:true })

const visible = computed(() => {
  const { groupIds, platforms, models } = props.filter
  const items = props.examples ? props.samples || [] : results.value
  const byPlatform = new Set(props.groups.filter(group => group.platform && platforms.includes(group.platform)).map(group => group.id))
  return items.filter(item => (!platforms.length || byPlatform.has(item.group_id))
    && (!groupIds.length || groupIds.includes(item.group_id))
    && (!models.length || models.includes(item.model)))
})
const rows = computed(() => expanded.value ? visible.value : visible.value.slice(0, 2))
</script>

<style scoped>
.quality { border:1px solid var(--edge); background:var(--panel); color:var(--fg); border-radius:12px; font-size:12px }
header,footer,.model { display:flex; align-items:center; gap:8px; flex-wrap:wrap; color:var(--dim) }
header,footer,.result,.method { padding:11px 16px }
header svg,button { color:var(--accent) }
h3,.model strong { font-weight:600; color:var(--fg); font-size:13px }
button { margin-left:auto; font-weight:550 }
button:hover { text-decoration:underline }
.sample { padding:1px 6px; border-radius:5px; color:var(--accent); background:var(--tile); font-size:11px }
.result { display:grid; grid-template-columns:minmax(130px,1fr) minmax(440px,1.8fr) 120px; gap:10px; align-items:center }
.method,footer,.result { border-top:1px solid var(--edge) }
.method { background:var(--base); color:var(--soft); line-height:1.75 }
.model { min-width:0; overflow-wrap:anywhere }
footer { font-size:11px; padding-block:8px }
@media(max-width:1020px) {
  .result { grid-template-columns:minmax(110px,1fr) minmax(210px,1.6fr) 120px }
}
@media(max-width:760px) {
  .result { grid-template-columns:minmax(0,1fr) auto }
  .result :deep(.reading) { grid-area:2/1/3/-1 }
  header,.result,footer,.method { padding-inline:12px }
  header span:last-of-type { display:none }
}
</style>
