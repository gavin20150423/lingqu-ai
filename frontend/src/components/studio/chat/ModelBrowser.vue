<template>
  <div class="browser">
    <div class="search-row">
      <div class="filter">
        <Icon name="search" size="sm"/>
        <input ref="search" v-model="query" aria-label="搜索模型" placeholder="搜索模型或厂商"/>
        <button v-if="query" aria-label="清空搜索" @click="query=''"><Icon name="x" size="xs"/></button>
      </div>
      <label class="order" :class="{active:order!=='family'}" :title="orders[order]">
        <Icon name="filter" size="sm"/>
        <select v-model="order" aria-label="模型排序">
          <option v-for="(name,id) in orders" :key="id" :value="id">{{ name }}</option>
        </select>
      </label>
    </div>
    <div v-if="vendors.length>1" class="vendors">
      <button v-for="v in ['全部',...vendors]" :key="v" :aria-pressed="vendor===v" @click="vendor=v">{{ v }}</button>
    </div>
    <div class="legend">
      <span>{{ visible.length }} 个模型</span>
      <span title="当前分组近 24 小时已记录的请求，横线表示没有样本">24h 请求成功率</span>
    </div>
    <div class="models">
      <section v-for="[family,items] in sections" :key="family">
        <button class="family" :aria-expanded="!closed.has(family)" @click="toggle(family)">
          <Icon :name="closed.has(family)?'chevronRight':'chevronDown'" size="xs"/>
          {{ family }}<span>{{ items.length }}</span>
        </button>
        <template v-if="!closed.has(family)">
          <button v-for="item in items" :key="item.id" class="model" :class="{picked:model===item.id}"
            :aria-pressed="model===item.id" :disabled="busy" :title="item.id" @click="$emit('pick',item.id)">
            <span class="mark"><ModelIcon :model="item.id" size="21px"/></span>
            <span class="name">{{ pretty(item.id) }}</span>
            <span class="status" :class="tone(item)" :title="sampleHint(item)" :aria-label="item.availability!=null?'成功率 '+successLabel(item):sampleHint(item)">{{ item.sampling==='ready' && item.availability==null?'—':successLabel(item) }}</span>
            <span class="metadata">
              <span v-if="item.context">{{ contextSize(item.context) }} 上下文</span>
              <span v-else>{{ provider(item.id) }}</span>
              <span v-if="item.tariff" class="rate" title="查看模型与费用了解各时段单价">分时计价</span>
              <span v-else-if="item.rate!=null" class="rate">{{ item.rate }}×</span>
              <span v-if="item.ttft!=null">首字 {{ duration(item.ttft) }}</span>
              <span v-else-if="item.ms!=null">耗时 {{ duration(item.ms) }}</span>
            </span>
          </button>
        </template>
      </section>
      <p v-if="!visible.length">{{ loading?'正在读取模型…':catalog.length?'没有匹配的模型':'当前分组暂无模型' }}</p>
    </div>
  </div>
</template>

<script setup lang="ts">
import {computed,ref,watch} from 'vue'
import Icon from '@/components/icons/Icon.vue'
import ModelIcon from '@/components/common/ModelIcon.vue'
import {duration,contextSize,successLabel,sampleHint,pretty,provider,type ModelCard} from './catalog'

const props=defineProps<{catalog:ModelCard[];model:string;busy:boolean;loading:boolean}>()
defineEmits<{pick:[id:string]}>()
const search=ref<HTMLInputElement>()
const query=ref('')
const vendor=ref('全部')
const orders={family:'按系列分组',success:'成功率优先',speed:'首字最快',context:'上下文最长'}
const order=ref<keyof typeof orders>('family')
const closed=ref(new Set<string>())
const vendors=computed(()=>[...new Set(props.catalog.map(c=>provider(c.id)))])
const visible=computed(()=>{
  const term=query.value.trim().toLowerCase()
  return props.catalog.filter(c=>(vendor.value==='全部'||provider(c.id)===vendor.value) &&
    [c.id,pretty(c.id),provider(c.id)].join(' ').toLowerCase().includes(term))
})
const sections=computed(()=>{
  const result=new Map<string,ModelCard[]>()
  const sorted=[...visible.value].sort((a,b)=>{
    if(order.value==='success')return (b.availability??-1)-(a.availability??-1)
    if(order.value==='speed')return (a.ttft??Infinity)-(b.ttft??Infinity)
    if(order.value==='context')return (b.context??0)-(a.context??0)
    return b.id.localeCompare(a.id,'en',{numeric:true})
  })
  for(const card of sorted){
    const series=pretty(card.id).match(/^GPT-\d+/i)?.[0]
    const label=order.value!=='family' ? orders[order.value] : series ? series+' 系列' : provider(card.id)
    if(!result.has(label))result.set(label,[])
    result.get(label)!.push(card)
  }
  return result
})
function tone(item:ModelCard){
  if(item.availability==null)return ''
  return item.availability>=95?'good':item.availability>=80?'fair':'poor'
}
function toggle(name:string){
  if(closed.value.has(name))closed.value.delete(name)
  else closed.value.add(name)
}
watch([query,vendor,order],()=>closed.value.clear())
watch(()=>props.catalog,()=>{vendor.value='全部';query.value='';closed.value.clear()})
defineExpose({focus(){
  vendor.value='全部'
  query.value=''
  closed.value.clear()
  search.value?.focus()
}})
</script>

<style scoped>
.browser { display:flex; flex-direction:column; min-height:0; flex:1; font-size:12px; color:var(--dim) }
button,.filter,.order,.search-row,.legend,.metadata,.vendors { display:flex; align-items:center }
button { cursor:pointer }
button:disabled { cursor:wait }
button:focus-visible,.filter:focus-within,.order:focus-within { outline:2px solid var(--accent); outline-offset:-2px }
.search-row { gap:8px }
.filter,.order { height:36px; border-radius:10px; background:var(--cr-inset, #0c1019); border:1px solid var(--cr-control-line, #272e3b); gap:8px; justify-content:center }
.filter { padding:0 11px; flex:1; min-width:0 }
.filter input { flex:1; min-width:0; background:none; border:0; padding:0; font-size:12px; color:var(--fg); outline:0; box-shadow:none }
.filter input::placeholder { color:var(--cr-subtle, #8893a9) }
.order { position:relative; width:36px; flex:none }
.order select { position:absolute; inset:0; width:100%; height:100%; opacity:0; cursor:pointer; color-scheme:var(--cr-scheme, dark) }
.order:hover,.order.active,.vendors [aria-pressed=true] { background:var(--cr-active, #222d46); color:var(--cr-blue-deep, #bcd6ff) }
.vendors { gap:6px; overflow:auto; flex:none; padding-top:10px; scrollbar-width:thin }
.vendors button { padding:4px 8px; border-radius:7px; white-space:nowrap }
.legend { margin:16px 3px 5px; justify-content:space-between; font-size:11.5px }
.models { flex:1; overflow:auto; min-height:0; scrollbar-width:thin; scrollbar-color:var(--cr-scroll, #333d51) transparent; margin:0 -8px; padding:0 5px; font-variant-numeric:tabular-nums }
.family { width:100%; gap:6px; font-weight:600; height:33px; color:var(--cr-copy, #b2bdd3); padding:0 6px; font-size:12px }
.family span { font-size:10px; font-weight:500; color:var(--cr-subtle, #98a7c2); background:var(--cr-inset, #202737); border-radius:6px; padding:0 5px }
section+section { border-top:1px solid var(--edge); margin-top:8px; padding-top:5px }
.model { display:grid; width:100%; grid-template-columns:33px minmax(0,1fr) auto; column-gap:10px; row-gap:5px; align-items:center; text-align:left; padding:11px 9px; margin:2px 0; border-radius:12px; border:1px solid transparent; transition:background-color .15s,border-color .15s }
.model:enabled:hover { background-color:var(--cr-hover, #191f2c) }
.model.picked { background:linear-gradient(105deg,var(--cr-active, #1e304d),var(--cr-active-soft, #182337)); border-color:var(--cr-active-line, #354f76) }
.mark { display:grid; grid-row:1 / 3; width:33px; height:33px; place-items:center; border-radius:11px; color:var(--cr-ink, #eef4ff); background:var(--cr-inset, #1b2130); box-shadow:inset 0 0 0 1px var(--cr-line, #ffffff0e) }
.picked .mark { background:var(--cr-active, #2b4163); color:var(--cr-blue-deep, #ccedff) }
.name,.metadata { overflow:hidden; white-space:nowrap; text-overflow:ellipsis }
.name { color:var(--cr-ink, #edf2ff); font-size:13.5px; line-height:19px; font-weight:620 }
.status { display:flex; align-items:center; gap:5px; font-size:11.5px; line-height:18px; white-space:nowrap; font-weight:550 }
.status:not(.good,.poor,.fair) { color:var(--cr-subtle, #8995ac) }
.good { color:var(--cr-good, #62e7bd) }
.fair { color:var(--cr-warn, #f8c375) }
.poor { color:var(--cr-bad, #ff938d) }
:is(.good,.fair,.poor)::before { content:''; width:5px; height:5px; border-radius:50%; background:currentColor }
.metadata { grid-column:2/4; color:var(--cr-muted, #9aa8c2); gap:7px; font-size:11.5px; line-height:16px }
.metadata span+span::before { content:'·'; margin-right:7px; color:var(--cr-subtle, #73819d) }
.rate { color:var(--cr-blue, #bdc9e0) }
.picked .metadata { color:var(--cr-blue-deep, #b0c8ea) }
.models p { padding:20px 0; text-align:center }
@media(max-height:780px) { .model { padding-block:8px } .legend { margin-top:10px } }
</style>
