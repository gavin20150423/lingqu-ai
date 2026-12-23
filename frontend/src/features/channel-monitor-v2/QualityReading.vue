<template>
  <div class="reading" :data-state="currentStatus">
    <strong class="state"><i aria-hidden="true" />{{ stateLabels[currentStatus] || '待检测' }}</strong>
    <span class="scores">
      <template v-if="current?.score != null">
        <b>{{ current.score }}</b><span> {{ current.task === visionTask ? '/ 100' : '结构分' }}</span>
      </template>
      <span v-else>未评分</span>
      <small v-if="current && result.baseline != null">基线 {{ result.baseline }}</small>
    </span>
    <div class="sequence" :role="onInspect ? 'group' : 'img'" :aria-label="onInspect ? '按检测时间查看绘图，从早到晚' : trendLabel">
      <component v-for="item in samples" :is="onInspect ? 'button' : 'span'" :key="item.checked_at"
                 :type="onInspect ? 'button' : undefined" class="point" :data-state="item.status"
                 :title="sampleTitle(item)" :aria-label="onInspect ? '查看 ' + sampleTitle(item) : undefined"
                 @click="onInspect?.(item)">
        <i v-if="item.score != null && sameScale(item, result)" :style="{ height:Math.max(item.score, 4) + '%' }" />
        <i v-else class="missing" />
      </component>
      <i v-if="current && result.baseline != null" :style="{ bottom:result.baseline + '%' }" />
      <small v-if="!samples.length">尚无记录</small>
    </div>
    <time :datetime="latest?.checked_at" title="最近一次检测">{{ checkTime(latest?.checked_at) }}</time>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type { QualityResult, QualitySample } from '@/api/monitorQuality'
import { checkTime, ratingLabel, sameScale, stateLabels, visionTask } from './qualityFormat'

const props = defineProps<{ result: QualityResult; onInspect?: (sample: QualitySample) => void }>()
const latest = computed(() => props.result.history?.[0])
const current = computed(() => latest.value && sameScale(latest.value, props.result) ? latest.value : undefined)
const currentStatus = computed(() => latest.value && !current.value ? 'pending' : props.result.status)
const samples = computed(() => (props.result.history || []).slice(0, 12).reverse())

function sampleTitle(item: QualitySample) {
  const score = item.score == null ? '未评分' : ratingLabel(item) + ' ' + item.score + ' 分'
  return [checkTime(item.checked_at), score, stateLabels[item.status]].join(' · ')
}
const trendLabel = computed(() => samples.value.length ? '从早到晚 ' + samples.value.map(sampleTitle).join('，') : '尚无记录')
</script>

<style scoped>
.reading {
  --muted:var(--adm-muted,var(--dim)); --text:var(--adm-text,var(--fg));
  display:grid; align-items:center; gap:8px 14px; min-width:0; font-size:12px;
  grid-template-columns:84px minmax(106px,1fr) minmax(96px,1fr) 90px;
  color:var(--muted); font-variant-numeric:tabular-nums;
}
[data-state] { --mark:var(--muted) }
[data-state=normal] { --mark:var(--ui-good,#138467) }
[data-state=watch], [data-state=invalid] { --mark:var(--ui-warning,#af6018) }
:is([data-state=decline],[data-state=failed],[data-state=render_failed],[data-state=judge_failed]) { --mark:var(--ui-danger,#c6324a) }
.dark [data-state=normal] { --mark:#66d9b1 }
.dark :is([data-state=watch],[data-state=invalid]) { --mark:#fac477 }
.dark :is([data-state=decline],[data-state=failed],[data-state=render_failed],[data-state=judge_failed]) { --mark:#ff859a }
.state { display:flex; align-items:center; gap:6px; font-weight:550; color:var(--mark) }
.state i { background:currentColor; width:6px; height:6px; border-radius:50%; flex:none }
.scores { display:flex; align-items:baseline; flex-wrap:wrap; gap:2px 4px }
.scores b { color:var(--text); font-size:15px; font-weight:600 }
small { font-size:11px }
.scores small { margin-left:2px }
.sequence { display:flex; align-items:end; height:28px; max-width:180px; position:relative }
.point { display:flex; flex:1; height:100%; align-items:end; max-width:18px; border-radius:3px; padding:0; min-width:0 }
.point i { flex:1; margin-inline:1px; border-radius:2px; background:var(--mark); opacity:.75 }
.point:last-of-type i, .point:hover i { opacity:1 }
button.point:is(:hover,:focus-visible) { outline:1px solid currentColor; outline-offset:1px }
.sequence small { align-self:center }
.sequence .missing { background:var(--muted); height:3px; opacity:.6 }
.sequence > i { position:absolute; left:0; right:0; border-bottom:1px dashed var(--text); opacity:.42; pointer-events:none }
@media(max-width:1020px) {
  .reading { grid-template-columns:1fr 1fr }
}
</style>
