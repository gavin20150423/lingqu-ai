<template>
  <section class="edit-zone">
    <div class="pc-line">
      <button type="button" class="pc-btn" :disabled="busy" @click="emit('back')">← 返回</button>
      <strong>{{ plans.length > 1 ? '批量定价 · ' + plans.length + ' 个模型' : '设置价格' }}</strong>
      <span class="pc-muted">按百万 Token 定价 · 美元和人民币按原数值 1∶1 计入</span>
    </div>
    <div v-if="plans.length>1" class="pc-line batch">
      <label>批量采购 <input v-model.number="discount" type="number" min="0.01" step="any"> %</label>
      <label>售价 × <input v-model.number="sale" type="number" min="0.01" step="any"></label>
      <button class="pc-btn" type="button" @click="applyBatch">填入所有模型</button>
    </div>
    <div v-for="(p,i) in plans" :key="i" class="plan-box">
      <div class="pc-line">
        <b>{{ p.model || '新模型' }}</b>
        <span class="pc-chip">{{ sourceName(p) }} · {{ p.currency }}</span>
        <span v-if="p.source_model" class="pc-muted">{{ p.provider }} / {{ p.source_model }}</span>
        <label v-if="p.source_model" class="pc-push"><input v-model="p.watch" type="checkbox"> 每日检查报价</label>
        <button v-if="plans.length > 1" class="pc-link" @click="remove(i)">移除</button>
      </div>
      <div class="pc-grid">
        <label>用户计费模型<input v-model.trim="p.model" :disabled="!!old[i]" placeholder="精确模型名"></label>
        <label v-if="!p.source_model">标准价币种<select v-model="p.currency"><option>USD</option><option>CNY</option></select></label>
        <label>采购匹配模型<input v-model.trim="p.upstream" :disabled="p.sale_only" :placeholder="p.model || '默认与计费模型相同'"></label>
        <label>调整项目
          <select :value="p.sale_only ? 'sale' : p.cost_only ? 'cost' : 'all'" @change="mode(p,($event.target as HTMLSelectElement).value)">
            <option value="all">售价与采购价</option><option value="sale">仅改售价</option><option value="cost">单独配置采购价</option>
          </select>
        </label>
        <label v-if="!p.sale_only">采购价适用范围
          <select v-model="scope[i]" @change="p.account_ids=[];p.group_ids=[]">
            <option value="all">全部关联分组</option>
            <option value="groups">指定分组</option>
            <option value="accounts">指定账号</option>
          </select>
        </label>
      </div>
      <p v-if="!p.source_model && !p.sale_only && p.base.cache_read_price == null" class="pc-muted">未填缓存价格时保留原有实价。没有配置采购缓存价时，请先核对缓存成本再确认。</p>
      <div v-if="!p.sale_only && scope[i] !== 'all'" class="scope-options">
        <template v-if="scope[i] === 'accounts'">
          <label v-for="a in accounts" :key="a.id"><input v-model="p.account_ids" type="checkbox" :value="a.id"> {{ a.name }} · #{{ a.id }} · ×{{ a.rate }}</label>
          <span v-if="!accounts.length">当前渠道未关联账号</span>
        </template>
        <template v-else>
          <label v-for="g in groups" :key="g.id"><input v-model="p.group_ids" type="checkbox" :value="g.id"> {{ g.name }} · #{{ g.id }}</label>
        </template>
      </div>
      <p v-if="old[i] && !p.cost_only && !p.sale_only && !old[i]?.sale_only && scopeText(old[i]!)!==scopeText(p)" class="pc-warn">
        采购范围将由 {{ scopeText(old[i]!) }} 改为 {{ scopeText(p) }}。要保留原规则，请选择单独配置采购价。
      </p>
      <div class="pc-grid rates">
        <label v-for="[key,label] in rateKeys" :key="key">{{ label }}
          <input :value="perTokenToMTok(p.base[key])" type="number" step="any" min="0" placeholder="—"
            @input="setPrice(p,key,($event.target as HTMLInputElement).value)">
        </label>
      </div>
      <details class="plan-tiers">
        <summary class="cursor-pointer text-xs">上下文阶梯 · {{ p.base.intervals?.length || 0 }} 档</summary>
        <div class="pc-line mt-2">
          <span class="pc-muted">填写每档的标准输入、输出单价。采购折扣与售价倍率分别作用于各档。</span>
          <button type="button" class="pc-link pc-push" @click="addTier(p)">＋ 添加阶梯</button>
        </div>
        <IntervalRow v-for="(iv, j) in apiIntervalsToForm(p.base.intervals || [])" :key="j"
          class="mt-2" mode="token" :platform="p.platform" :interval="iv"
          @update="updateTier(p,j,iv,$event)" @remove="p.base.intervals.splice(j,1);p.watch=false" />
        <p v-if="!p.base.intervals?.length && old[i]?.base.intervals?.length" class="pc-warn mt-2">
          现有阶梯需保留至少一档。可返回后重新调价，恢复原阶梯。
        </p>
      </details>
      <div class="pc-line factors">
        <label v-if="!p.sale_only">采购折扣 <input type="number" min="0.01" step="any" :value="Number((p.purchase*100).toFixed(8))" @input="p.purchase=Number(($event.target as HTMLInputElement).value)/100"> %</label>
        <label v-if="!p.cost_only">售价倍率 × <input v-model.number="p.sale" type="number" min="0.01" step="any"></label>
        <span v-if="!p.sale_only">采购 {{ amount(p,p.purchase) }}</span>
        <span v-if="!p.cost_only">售价 {{ amount(p,p.sale) }}</span>
        <span v-if="!p.sale_only && !p.cost_only && p.sale>0" :class="p.purchase>p.sale?'pc-warn':'pc-ok'">基础毛利率 {{ ((1-p.purchase/p.sale)*100).toFixed(1) }}%</span>
      </div>
      <details :open="plans.length===1 && !!schedules[i].periods.length">
        <summary>峰谷时段 · {{ schedules[i].periods.length ? schedules[i].periods.map(t => t.start_time.slice(0,5)+'–'+t.end_time.slice(0,5)+' ×'+t.multiplier).join('，') : '全天 ×1' }}</summary>
        <div class="pc-line">
          <button class="pc-link" @click="updateTime(i,scheduleToForm(baseSchedule('deepseek'))!)">套用 DeepSeek 工作日双峰</button>
          <button class="pc-link" @click="updateTime(i,apiTimePricingToForm(null))">清除分时</button>
          <span class="pc-muted">其余时段按基础价 ×1，工作日按周一至周五计算。</span>
        </div>
        <TimePricingSection :model-value="schedules[i]" @update:model-value="updateTime(i,$event)" />
      </details>
      <p v-if="p.clear_schedule && old[i]?.source_schedule" class="pc-warn">本次预览将取消原有高峰时段，请核对。</p>
      <p v-if="schedules[i].periods.length && peakGroups.length && !p.cost_only" class="pc-warn">分组峰时与模型峰时相乘。重叠时 {{ peakGroups.map(g=>g.name+' ×'+g.peak_rate_multiplier+' ×'+schedules[i].periods[0].multiplier+' = ×'+ +(g.peak_rate_multiplier*Number(schedules[i].periods[0].multiplier)).toFixed(4)).join('，') }}（按首个时段举例）。</p>
    </div>
    <PriceSimulation :plans="plans" :channel="channel" :groups="groups" :accounts="accounts" />
    <div class="pc-line bottom">
      <span class="pc-muted">采购价只用于成本统计。分组倍率和账号倍率会分别影响实际收入和成本。</span>
      <button class="pc-btn primary pc-push" :disabled="busy" @click="review">{{ busy?'正在核对…':'预览调价' }}</button>
    </div>
    <p v-if="warning" class="pc-warn" role="alert">{{ warning }}</p>
  </section>
</template>

<script setup lang="ts">
import { computed,ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Channel } from '@/api/admin/channels'
import type { ModelPricePlan, PriceAccount } from '@/api/admin/priceCenter'
import type { AdminGroup } from '@/types'
import PriceSimulation from './PriceSimulation.vue'
import TimePricingSection from './TimePricingSection.vue'
import IntervalRow from './IntervalRow.vue'
import { apiIntervalsToForm, apiTimePricingToForm, formIntervalsToAPI, formTimePricingToAPI, perTokenToMTok, validateIntervals, validateTimePricing, type IntervalFormEntry, type TimePricingFormEntry } from './types'
import { baseSchedule, scheduleToForm } from './domesticPricing'
import { copyPrice, priceText, rateKeys, sourceName, scopeText } from './priceDraft'

const props=defineProps<{ initial:ModelPricePlan[]; old:(ModelPricePlan|undefined)[]; channel:Channel; groups:AdminGroup[]; accounts:PriceAccount[]; busy:boolean }>()
const {t}=useI18n()
const emit=defineEmits<{back:[];review:[plans:ModelPricePlan[]]}>()
const plans=ref(copyPrice(props.initial))
const old=ref([...props.old])
const schedules=ref(plans.value.map(p=>apiTimePricingToForm(p.base.time_pricing)))
const scope=ref(plans.value.map(p=>p.account_ids?.length?'accounts':p.group_ids?.length?'groups':'all'))
const peakGroups=computed(()=>props.groups.filter(g=>g.peak_rate_enabled && g.peak_rate_multiplier!==1))
const warning=ref('')
const discount=ref(100)
const sale=ref(1)
function applyBatch(){
  for(const p of plans.value){p.purchase=discount.value/100;p.sale=sale.value}
}
function remove(i:number){
  for(const items of [plans.value,old.value,scope.value,schedules.value]) items.splice(i,1)
}
function amount(p:ModelPricePlan,f:number){
  return [p.base.input_price,p.base.output_price].map(n=>priceText(n==null?null:n*f)).join(' / ')
}
function setPrice(p:ModelPricePlan,key:typeof rateKeys[number][0],value:string){
  p.base[key]=value===''?null:Number(value)/1e6
  p.watch=false
}
function addTier(p: ModelPricePlan) {
  const tiers = p.base.intervals ??= []
  const previous = tiers[tiers.length - 1]
  tiers.push({
    min_tokens: previous?.max_tokens ?? 0, max_tokens: null, tier_label: '', sort_order: tiers.length,
    input_price: p.base.input_price, output_price: p.base.output_price, cache_read_price: null,
    cache_write_price: null, per_request_price: null, input_multiplier: null, output_multiplier: null,
    cache_write_multiplier: null, cache_read_multiplier: null
  })
  p.watch=false
}
function updateTier(p: ModelPricePlan, index: number, before: IntervalFormEntry, after: IntervalFormEntry) {
  const changed = formIntervalsToAPI([after])[0]
  // Only copy edited fields. Untouched high-precision values may not round-trip through the display unit.
  const target = p.base.intervals[index]
  for (const key of Object.keys(after) as (keyof IntervalFormEntry)[]) {
    if (before[key] !== after[key]) Object.assign(target, { [key]: changed[key] })
  }
  p.watch=false
}
function mode(p:ModelPricePlan,value:string){
  p.sale_only=value==='sale'
  p.cost_only=value==='cost'
}
function updateTime(i:number,v:TimePricingFormEntry){
  schedules.value[i]=v
  const p=plans.value[i]
  p.base.time_pricing=formTimePricingToAPI(v)
  p.clear_schedule=!v.periods.length
  if(p.source_schedule)p.watch=false
}
function review(){
  warning.value=''
  for(const [i,p] of plans.value.entries()){
    if(!p.model || !(Number(p.base.input_price)>0 && Number(p.base.output_price)>0)) warning.value='请填写模型名称和有效的输入、输出单价。'
    else if((!p.sale_only && !(p.purchase>0))||(!p.cost_only && !(p.sale>0))) warning.value='采购折扣与售价倍率必须大于零。'
    else if(!p.sale_only && scope.value[i]!=='all' && !p.group_ids.length && !p.account_ids.length) warning.value='请勾选采购价适用的账号或分组。'
    else if(p.base.intervals?.some(iv => !(Number(iv.input_price)>0 && Number(iv.output_price)>0))) warning.value='每个阶梯都需要填写大于零的输入、输出单价。'
    else warning.value=validateIntervals(apiIntervalsToForm(p.base.intervals || []),'token',t)||validateTimePricing(schedules.value[i],t)||''
    if(warning.value)return
  }
  emit('review',copyPrice(plans.value))
}
</script>

<style scoped>
.edit-zone,.plan-box{display:grid;gap:14px;min-width:0}
.plan-box{padding:16px;border:1px solid var(--adm-line);border-radius:10px}
.pc-grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(180px,100%),1fr));gap:10px}
.pc-grid label{display:grid;gap:6px;color:var(--adm-muted);font-size:12px}
.rates{grid-template-columns:repeat(auto-fit,minmax(min(144px,100%),1fr))}
.pc-grid input,.pc-grid select{width:100%;min-width:0}
.scope-options{display:flex;gap:14px;flex-wrap:wrap;max-height:140px;overflow:auto}
.pc-line label,.scope-options label{display:flex;align-items:center;gap:6px}
.pc-line input[type=number]{width:85px}
.factors,.batch{background:var(--adm-raised);padding:10px 12px;border-radius:8px}
summary{cursor:pointer;color:var(--adm-accent);padding:4px 0 8px}
.bottom{padding:12px 0;border-top:1px solid var(--adm-line)}
@media(max-width:600px){.plan-box{padding:12px}.pc-grid,.rates{grid-template-columns:repeat(2,minmax(0,1fr))}.pc-grid label{min-width:0}.pc-grid input,.pc-grid select{max-width:100%}.pc-line b{overflow-wrap:anywhere}}
</style>
