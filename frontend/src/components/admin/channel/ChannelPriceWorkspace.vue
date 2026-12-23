<template>
    <div class="pc">
      <div class="pc-line toolbar">
        <label>渠道
          <select v-model="channelId" aria-label="选择渠道" :disabled="editing || dirty || busy || loading" @change="reload()">
            <option v-if="!channelId" :value="0" disabled>请选择渠道</option>
            <option v-for="c in channels" :key="c.id" :value="c.id">{{ c.name }}{{ c.status==='disabled'?' · 已停用':'' }}</option>
          </select>
        </label>
        <label>计费平台
          <select v-model="platform" :disabled="editing || dirty || busy || loading" @change="search=''; changeTab(tab)">
            <option v-for="item in platforms" :key="item" :value="item">{{ platformDisplayName(item) }}</option>
          </select>
        </label>
        <template v-if="!rules">
        <span class="pc-muted">美元 / 人民币 1∶1 · 每百万 Token</span>
        <button class="pc-btn pc-push" :disabled="!state || busy || editing || !watched" @click="check">{{ checking?'检查中…':'检查报价' }}</button>
        <button class="pc-btn primary" :disabled="!state || busy || editing" @click="start([manualPrice(platform,'')])">＋ 手动定价</button>
        </template>
        <RouterLink v-else class="pc-link pc-push" to="/admin/channels/pricing">配置渠道与分组 →</RouterLink>
      </div>
      <p v-if="error" class="pc-warn pc-error" role="alert">{{ error }} <button v-if="!editing && !dirty && (channelId || !channels.length)" class="pc-link" @click="init">重试</button></p>
      <div v-if="loading" class="pc-empty">正在读取渠道价格…</div>
      <div v-else-if="!channels.length" class="pc-empty">请先在<RouterLink to="/admin/channels" class="pc-link">渠道配置</RouterLink>创建渠道并关联分组。</div>
      <ChannelRules v-else-if="rules && state && channel && platform" :key="channel.id + '-' + platform + '-' + channel.version"
        :channel="channel" :groups="groups" :platform="platform" :accounts="state.accounts" :plans="state.plans"
        :quick="quick" :online="online" @dirty="dirty = $event" @saving="busy = $event" @saved="reload" />
      <section v-else-if="state && channel" class="pc-panel">
        <div v-if="editing" class="pc-body">
          <PricePlanEditor v-if="draft.length" v-show="!preview" :initial="draft" :old="prior" :channel="channel" :groups="matchingGroups" :accounts="matchingAccounts" :busy="busy" @back="cancel" @review="review" />
          <template v-if="preview">
            <div class="pc-line review-head">
              <button class="pc-btn" :disabled="busy" @click="back">← 返回</button>
              <strong>{{ rollback ? '核对回退内容' : '确认价格变更' }}</strong>
              <span>{{ channel.name }} · {{ preview.changes.length }} 项</span>
              <span class="pc-muted">预览有效至 {{ stamp(preview.expires_at) }}</span>
            </div>
            <div v-if="!rollback" class="pc-line summary">
              <span v-for="(p,i) in submitted" :key="i">{{ p.model }} · {{ p.cost_only?'仅采购':p.sale_only?'仅售价':'售价与采购' }}
                <template v-if="!p.sale_only"> · {{ scopeText(p) }} · 采购 {{ +(p.purchase*100).toFixed(6) }}%</template>
                <template v-if="!p.cost_only"> · 售价 ×{{ p.sale }}</template>
                · {{ p.watch ? '每日检查' : '不跟踪' }}
              </span>
            </div>
            <p v-else class="pc-warn">回退会恢复此次调价前的渠道售价、采购规则和跟踪设置，不追溯历史账单。</p>
            <PriceChanges :changes="preview.changes" />
            <div class="pc-line footer">
              <span class="pc-muted">仅影响确认后的请求。分组独立定价优先，额外倍率按实际配置计算。</span>
              <button class="pc-btn pc-push" :disabled="busy" @click="cancel">取消</button>
              <button class="pc-btn primary" :disabled="busy" @click="confirm">{{ busy?'保存中…':rollback?'确认回退':'确认生效' }}</button>
            </div>
          </template>
          <p v-if="editError" class="pc-warn" role="alert">{{ editError }}</p>
        </div>
        <template v-else>
          <div class="pc-line pc-tabs">
            <button v-for="item in tabs" :key="item.id" :aria-pressed="tab===item.id" @click="changeTab(item.id)">
              {{ item.name }} <span v-if="item.count">{{ item.count }}</span>
            </button>
            <span class="pc-push pc-muted">{{ watched }} 条跟踪 · 价格变化需确认</span>
          </div>
          <div v-if="tab==='catalog'" class="pc-body">
            <PriceCatalog :key="platform" :entries="channel.model_pricing || []" :platform="platform" @select="selectQuotes" />
          </div>
          <div v-else-if="tab==='pending'" class="pc-body">
            <div class="pc-line">
              <strong>报价跟踪</strong><span class="pc-muted">每日自动检查。来源暂时不可用时保留当前价格，稍后重试。</span>
              <button v-if="pending.length>1" class="pc-link pc-push" @click="take(pending)">核对当前平台 {{ Math.min(100,pending.length) }} 项</button>
            </div>
            <div v-if="!tracked.length" class="pc-empty">尚未跟踪报价。<button class="pc-link" @click="changeTab('catalog')">去在线价库选择模型</button></div>
            <div v-for="(r,i) in tracked" :key="i" class="pc-line tracked">
              <div><b>{{ r.plan.model }}</b><small>{{ sourceName(r.plan) }} · {{ r.plan.provider }} · {{ r.plan.currency }} · {{ platformDisplayName(r.plan.platform) }}</small></div>
              <div>标准价 {{ pairText(r.plan.base) }} <b v-if="r.pending"> → {{ pairText(r.pending.price) }}</b>
                <small>最近检查 {{ stamp(r.checked_at) }}</small>
              </div>
              <span v-if="r.check_error" class="pc-warn">{{ r.check_error }}</span>
              <span v-else-if="r.pending" class="pc-warn">报价有变动</span>
              <span v-else class="pc-ok">报价一致</span>
              <button v-if="r.pending && !r.check_error" class="pc-btn primary pc-push" @click="take([r])">核对新报价</button>
              <button class="pc-link" @click="editRecord(r)">设置</button>
            </div>
          </div>
          <div v-else-if="tab==='history'" class="pc-body">
            <span class="pc-muted">仅记录在「模型价格」中确认的最近 30 次调价。渠道版本未变时，可回退最近一次操作。</span>
            <div v-if="!state.history.length" class="pc-empty">此渠道还没有通过价格中心确认的变更。</div>
            <details v-for="h in state.history" :key="h.id" class="history">
              <summary>#{{ h.id }} · {{ h.rollback_of ? '回退 #'+h.rollback_of : '调整价格' }} · {{ h.changes.length }} 项 · {{ stamp(h.created_at) }} · 管理员 #{{ h.actor_id }}</summary>
              <PriceChanges :changes="h.changes" />
              <button v-if="h.can_rollback" class="pc-btn" :disabled="busy" @click="review([],h.id)">预览回退</button>
            </details>
          </div>
          <template v-else>
            <div class="pc-line filters">
              <input v-model.trim="search" type="search" placeholder="搜索模型" aria-label="搜索模型">
              <span class="pc-muted">输入 / 输出 · 采购折扣与售价倍率分别按标准价计算</span>
              <button class="pc-link pc-push" @click="changeTab('catalog')">从在线价库导入 →</button>
            </div>
            <div v-if="displayRows.length" class="pc-scroll">
              <table class="pc-table">
                <thead><tr><th>计费模型 / 来源</th><th>标准价</th><th>采购价</th><th>用户售价</th><th>售价缓存命中 / 写入</th><th>分时与阶梯</th><th>操作</th></tr></thead>
                <tbody><tr v-for="(r,i) in displayRows" :key="i">
                  <td><b>{{ r.model }}</b><small>{{ r.record ? sourceName(r.record.plan) + ' · ' + r.record.plan.currency : '手动定价' }}{{ r.record?.plan.watch ? ' · 跟踪中' : '' }}</small></td>
                  <td>{{ pairText(r.record?.plan.base) }}<small v-if="r.record?.pending" class="pc-warn">报价有变化</small></td>
                  <td>{{ pairText(r.record?.cost) }}<small v-if="r.record?.cost && !r.record.plan.sale_only">{{ +(r.record.plan.purchase*100).toFixed(4) }}% · {{ scopeText(r.record.plan) }}</small><small v-else>{{ r.record?.cost?'沿用原采购价':'未单独配置' }}</small></td>
                  <td><b>{{ pairText(r.price) }}</b><small v-if="r.record && !r.record.plan.cost_only">×{{ r.record.plan.sale }}</small></td>
                  <td>{{ priceText(r.price?.cache_read_price) }} / {{ priceText(r.price?.cache_write_price) }}</td>
                  <td><span :class="r.price?.time_pricing?.periods?.length?'pc-chip':''">{{ timeLabel(r.price) }}</span>
                    <small v-if="r.price?.time_pricing?.periods?.length">{{ timeRanges(r.price) }}</small>
                    <small v-if="r.price?.intervals?.length">{{ r.price.intervals.length }} 档上下文</small></td>
                  <td><button class="pc-link" @click="editRow(r)">调价</button></td>
                </tr></tbody>
              </table>
            </div>
            <div v-else class="pc-empty">当前条件下没有精确的 Token 定价。<button class="pc-link" @click="changeTab('catalog')">选择在线报价</button></div>
            <div class="pc-line footnote">仅列出精确模型的 Token 定价。采购栏显示价格中心的独立规则，其他成本回退请用费用试算核对。<RouterLink class="pc-link" :to="{path:base,query:{channel:channelId,platform,tab:'rules'}}">管理通配符、按次、图片与采购规则 →</RouterLink></div>
          </template>
        </template>
      </section>
    </div>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, shallowRef } from 'vue'
import { useRoute,useRouter } from 'vue-router'
import ChannelRules from './ChannelRules.vue'
import { rulePlatform } from './channelRules'
import PriceCatalog from '@/components/admin/channel/PriceCatalog.vue'
import PricePlanEditor from '@/components/admin/channel/PricePlanEditor.vue'
import PriceChanges from '@/components/admin/channel/PriceChanges.vue'
import { apiClient } from '@/api/client'
import channelsAPI, { type Channel, type ChannelModelPricing } from '@/api/admin/channels'
import { getAllIncludingInactive } from '@/api/admin/groups'
import type { ModelPricePlan, PricePreview, PriceState, PriceRecord, PriceSource, SourceQuote } from '@/api/admin/priceCenter'
import { fromQuote, manualPrice, pairText, priceText, sourceName, sameModel, scopeText } from '@/components/admin/channel/priceDraft'
import { listPlatformIds,platformDisplayName } from '@/constants/platformCatalog'
import { extractApiErrorMessage } from '@/utils/apiError'
import { useAppStore } from '@/stores/app'
import type { AdminGroup } from '@/types'

const app=useAppStore()
const route=useRoute()
const router=useRouter()
const tab=ref(String(route.query.tab || 'rates'))
const rules = computed(() => tab.value === 'rules')
const dirty = ref(false)
const quick = ref(route.query.quick === 'domestic')
const online = route.query.source === 'online'
const base='/admin/price-center'
const channels=shallowRef<Channel[]>([])
const groups=shallowRef<AdminGroup[]>([])
const channelId=ref(Number(route.query.channel)||0)
const platform=ref(String(route.query.platform || ''))
const channel=shallowRef<Channel>()
const state=shallowRef<PriceState>()
const search=ref('')
const loading=ref(true)
const busy=ref(false)
const checking=ref(false)
const error=ref('')
const editError=ref('')
const draft=shallowRef<ModelPricePlan[]>([])
const prior=shallowRef<(ModelPricePlan|undefined)[]>([])
const submitted=shallowRef<ModelPricePlan[]>([])
const preview=shallowRef<PricePreview>()
const rollback=ref(false)
const editing=computed(()=>!!draft.value.length||!!preview.value)
const activeGroups=computed(()=>groups.value.filter(g=>channel.value?.group_ids?.includes(g.id)))
const matchingGroups=computed(()=>activeGroups.value.filter(g=>g.platform==='composite'||g.platform===platform.value))
const matchingAccounts=computed(()=>state.value?.accounts.filter(a=>!a.platform||a.platform===platform.value)||[])
const platforms=computed(()=>{
  const ids = listPlatformIds().filter(id=>id!=='composite' && (!activeGroups.value.length||activeGroups.value.some(g=>g.platform==='composite'||g.platform===id)))
  if (!rules.value) return ids
  return Array.from(new Set([
    ...ids,
    ...(channel.value?.model_pricing || []).map(p => p.platform || 'anthropic'),
    ...(channel.value?.account_stats_pricing_rules || []).map(r => rulePlatform(r, groups.value))
  ]))
})
const tracked=computed(()=>state.value?.plans.filter(r=>r.plan.watch).sort((a,b)=>Number(!!b.pending)-Number(!!a.pending))||[])
const watched=computed(()=>tracked.value.length)
const pending=computed(()=>tracked.value.filter(r=>r.pending&&!r.check_error&&r.plan.platform===platform.value))
const tabs=computed(()=>[
  {id:'rates',name:'当前价格',count:rows.value.length},
  {id:'catalog',name:'在线价库'},
  {id:'pending',name:'待确认',count:tracked.value.filter(r=>r.pending||r.check_error).length},
  {id:'history',name:'调价记录'}
])
interface PriceRow {model:string;price?:ChannelModelPricing;record?:PriceRecord}
const rows=computed(()=>{
  const out:PriceRow[]=[]
  const records=state.value?.plans.filter(r=>r.plan.platform===platform.value)||[]
  for(const price of channel.value?.model_pricing||[]){
    if(price.platform!==platform.value || (price.billing_mode && price.billing_mode!=='token'))continue
    for(const model of price.models.filter(m=>!m.includes('*'))){
      const record=records.find(r=>!r.plan.cost_only&&sameModel(r.plan.model,model))
      out.push({model,price,record})
    }
  }
  for(const record of records.filter(r=>!out.some(row=>row.record===r))){
    out.push({model:record.plan.model,price:out.find(row=>sameModel(row.model,record.plan.model))?.price,record})
  }
  return out
})
const displayRows=computed(()=>rows.value.filter(r=>r.model.toLowerCase().includes(search.value.toLowerCase())))
const stamp=(date:string|null)=>date?new Date(date).toLocaleString('zh-CN',{hour12:false}):'尚未检查'
function timeLabel(p?:ChannelModelPricing){
  const t=p?.time_pricing
  if(!t?.periods?.length)return p?'全天 ×1':'—'
  return (t.weekdays_only?'工作日 ':'每天 ')+[...new Set(t.periods.map(v=>'×'+v.multiplier))].join(' / ')
}
function timeRanges(p?:ChannelModelPricing){
  return p?.time_pricing?.periods.map(t=>t.start_time.slice(0,5)+'–'+t.end_time.slice(0,5)).join(' · ')
}
let mounted=true
async function init(){
  loading.value=true
  error.value=''
  try{
    const [list,all]=await Promise.all([channelsAPI.list(1,100),getAllIncludingInactive()])
    const items=list.items.slice()
    for(let page=2;page<=Math.ceil(list.total/100);page++) items.push(...(await channelsAPI.list(page,100)).items)
    if(!mounted)return
    channels.value=items
    groups.value=all
    if(route.query.channel && (!Number.isSafeInteger(channelId.value) || !items.some(c=>c.id===channelId.value))){
      channelId.value=0
      error.value='渠道不存在或已删除，请重新选择渠道'
      return
    }
    if(!channelId.value)channelId.value=items[0]?.id||0
    if(channelId.value)await reload()
  }catch(e){error.value=extractApiErrorMessage(e,'无法加载渠道列表')}
  finally{loading.value=false}
}
let sequence=0
async function reload(){
  if(channel.value)quick.value=false
  const seq=++sequence
  const id=channelId.value
  error.value=''
  loading.value=true
  search.value=''
  state.value=undefined
  channel.value=undefined
  try{
    const [c,res]=await Promise.all([channelsAPI.getById(id),apiClient.get<PriceState>(base+'/state',{params:{channel_id:id}})])
    if(seq!==sequence)return
    if(c.version && res.data.version && c.version !== res.data.version)throw new Error('渠道数据已更新，请重新加载')
    channel.value=rules.value ? c : {...c,model_pricing:res.data.pricing||[]}
    state.value=res.data
    if(!platforms.value.includes(platform.value))platform.value=(channel.value.model_pricing||[]).find(p=>platforms.value.includes(p.platform))?.platform ||
      (rules.value && c.account_stats_pricing_rules?.length ? rulePlatform(c.account_stats_pricing_rules[0],groups.value) : '') || platforms.value[0] || ''
    changeTab(tab.value)
  }catch(e){if(seq===sequence)error.value=extractApiErrorMessage(e,'读取价格失败')}
  finally{if(seq===sequence)loading.value=false}
}
function changeTab(value:string){
  tab.value=value
  void router.replace({query:{channel:channelId.value,tab:value,platform:platform.value}})
}
function canLeave(){
  if (busy.value) return false
  return !(dirty.value || editing.value) || window.confirm('当前有未保存的价格草稿，确认放弃并离开？')
}
defineExpose({canLeave})
function start(plans:ModelPricePlan[],old:(ModelPricePlan|undefined)[]=[]){
  draft.value=plans
  prior.value=old
  editError.value=''
  rollback.value=false
  if(plans[0]) platform.value=plans[0].platform
}
function editRecord(r:PriceRecord){start([r.plan],[r.plan])}
function editRow(r:PriceRow){
  if(r.record)editRecord(r.record)
  else start([manualPrice(platform.value,r.model,r.price)])
}
function selectQuotes(source:PriceSource,quotes:SourceQuote[]){
  const matches=quotes.map(q=>rows.value.find(r=>!r.record?.plan.cost_only && sameModel(r.model,q.model)))
  start(quotes.map((q,i)=>fromQuote(platform.value,source,q,matches[i]?.price,matches[i]?.record?.plan)),matches.map(r=>r?.record?.plan))
}
function take(records:PriceRecord[]){
  const list=records.slice(0,100)
  start(list.map(r=>fromQuote(r.plan.platform,r.plan.source,r.pending!,undefined,r.plan)),list.map(r=>r.plan))
}
function cancel(){
  draft.value=[]
  preview.value=undefined
  submitted.value=[]
  editError.value=''
  rollback.value=false
}
function back(){
  if(rollback.value)cancel()
  else {preview.value=undefined;editError.value=''}
}
async function check(){
  if(busy.value)return
  busy.value=checking.value=true
  try{
    await apiClient.post(base+'/check',{channel_id:channelId.value},{timeout:90000})
    changeTab('pending')
    await reload()
  }catch(e){error.value=extractApiErrorMessage(e,'检查失败，请稍后重试')}
  finally{busy.value=checking.value=false}
}
async function review(plans:ModelPricePlan[],rollbackID=0){
  if(busy.value || !state.value)return
  busy.value=true
  editError.value=''
  error.value=''
  try{
    const {data}=await apiClient.post<PricePreview>(base+'/preview',{plans,channel_id:channelId.value,version:state.value.version,rollback_id:rollbackID},{timeout:60000})
    rollback.value=!!rollbackID
    submitted.value=plans
    preview.value=data
  }catch(e){
    const msg=extractApiErrorMessage(e,'无法生成预览')
    if(rollbackID)error.value=msg
    else editError.value=msg
  }finally{busy.value=false}
}
async function confirm(){
  if(busy.value||!preview.value)return
  busy.value=true
  try{
    await apiClient.post(base+'/confirm',{id:preview.value.id})
    app.showSuccess(rollback.value?'已回退价格':'价格已生效')
    cancel()
    changeTab('rates')
    await reload()
  }catch(e){editError.value=extractApiErrorMessage(e,'确认失败，请刷新后重试')}
  finally{busy.value=false}
}
let poll:ReturnType<typeof setInterval> | undefined
async function refreshNotices(){
  if(rules.value || document.hidden || editing.value || loading.value || busy.value || !state.value || !watched.value)return
  const id=channelId.value
  try{
    const {data}=await apiClient.get<PriceState>(base+'/state',{params:{channel_id:id}})
    if(channelId.value!==id || editing.value || busy.value || loading.value || !state.value)return
    if(state.value.version!==data.version){
      error.value='其他管理员已修改渠道配置，请刷新后再调价。'
      return
    }
    state.value=data
  }catch{/* Keep the current selection on transient network errors. */}
}
onMounted(()=>{
  void init()
  if(!rules.value)poll=setInterval(refreshNotices,60000)
})
onUnmounted(()=>{mounted=false; sequence++; clearInterval(poll)})
</script>

<style scoped>
.pc{display:grid;gap:16px;min-width:0;grid-template-columns:minmax(0,1fr);color:var(--adm-text);font-size:13px;line-height:1.6;font-variant-numeric:tabular-nums}
.pc :deep(.pc-line){display:flex;align-items:center;gap:10px 14px;flex-wrap:wrap}
.pc :deep(.pc-push){margin-left:auto}
.pc :deep(.pc-muted),.pc small,.footnote{font-size:12px;color:var(--adm-muted)}
.pc small{display:block;margin-top:4px}
.pc :deep(.pc-chip){font-size:12px;color:var(--adm-accent);background:var(--adm-selected);padding:3px 7px;border-radius:5px}
.pc :deep(.pc-warn){color:#d58831}
.pc :deep(.pc-ok){color:#129f7e}
.pc-error{padding:10px;border:1px solid currentColor;border-radius:8px}
.pc :deep(.pc-link){color:var(--adm-accent);font-weight:550}
.pc :deep(.pc-link:hover){text-decoration:underline}
.pc :deep(.pc-btn),.pc .toolbar select,.pc .filters input,.pc :deep(.plan-box .pc-grid input),.pc :deep(.plan-box .pc-grid select),.pc :deep(.pc-line input[type=number]){height:34px;padding:0 11px;background:var(--adm-surface);border:1px solid var(--adm-line);border-radius:7px;color:var(--adm-text);font-size:13px}
.pc .toolbar label{display:flex;align-items:center;gap:10px;color:var(--adm-muted)}
.pc .toolbar select{min-width:150px;max-width:65vw}
.pc .toolbar label:first-child select{min-width:min(240px,60vw)}
.pc :deep(.pc-btn:hover){background:var(--adm-hover)}
.pc :deep(.pc-btn.primary){background:var(--adm-accent);color:var(--adm-surface);border-color:transparent;font-weight:600}
.pc :deep(button:disabled){opacity:.5;cursor:not-allowed}
.pc :deep(button:not(:disabled)){cursor:pointer}
.pc :deep(input[type=checkbox]){accent-color:var(--adm-accent)}
.pc-panel{border-radius:12px;border:1px solid var(--adm-line);background:var(--adm-surface);min-width:0}
.pc :deep(.pc-body){padding:18px;min-width:0;display:grid;gap:16px;grid-template-columns:minmax(0,1fr)}
.pc .pc-tabs{gap:0 24px;padding:0 18px;border-bottom:1px solid var(--adm-line)}
.pc-tabs button{height:48px;color:var(--adm-muted);font-weight:550;border-bottom:2px solid transparent}
.pc-tabs button[aria-pressed=true]{color:var(--adm-accent);border-bottom-color:currentColor}
.pc-tabs button span{font-size:11px;margin-left:4px;background:var(--adm-raised);padding:2px 6px;border-radius:8px}
.filters,.footnote{padding:14px 18px}
.pc-scroll{overflow:auto;max-height:calc(100dvh - 300px);min-height:150px}
.pc-table{border-collapse:separate;border-spacing:0;width:100%;text-align:left;white-space:nowrap}
.pc-table th,.pc-table td{padding:12px 16px;border-bottom:1px solid var(--adm-line)}
.pc-table th{position:sticky;top:0;background:var(--adm-raised);color:var(--adm-muted);font-size:12px;font-weight:500;padding-block:9px;z-index:1}
.pc-table b{font-weight:600}
.pc-table tbody tr:hover{background:var(--adm-hover)}
.pc-empty{padding:66px 14px;text-align:center;color:var(--adm-muted)}
.history,.tracked,.footer{padding:14px 0;border-top:1px solid var(--adm-line)}
.history summary{cursor:pointer;margin-bottom:8px}
.tracked>div{min-width:min(270px,100%)}
.summary{background:var(--adm-raised);padding:12px;border-radius:7px}
@media(max-width:760px){
  .pc .toolbar label,.pc .toolbar label:first-child{flex:1 1 100%;white-space:nowrap;justify-content:space-between}
  .pc .toolbar select,.pc .toolbar label:first-child select{min-width:0;max-width:none;width:calc(100% - 70px)}
  .pc .toolbar .pc-muted,.pc-tabs .pc-push{display:none}
  .pc .pc-tabs{gap:0 13px;padding:0 12px}
  .pc-body,.filters{padding:12px}
  .filters input{flex:1;min-width:120px}
  .filters .pc-muted{order:3}
  .pc-scroll{max-height:none;overflow:visible}
  .pc-table,.pc-table tbody{display:block}
  .pc-table thead{display:none}
  .pc-table tr{display:grid;grid-template-columns:1fr 1fr;position:relative;gap:10px;padding:14px;border-top:1px solid var(--adm-line)}
  .pc-table td{border:0;padding:0;white-space:normal;overflow-wrap:anywhere;min-width:0}
  .pc-table td:first-child{grid-column:1/-1;padding-right:55px}
  .pc-table td:last-child{position:absolute;right:14px;top:14px}
  .pc-table td:nth-child(2){grid-column:1/-1}
  .pc-table td:nth-child(2)::before{content:"标准价";margin-right:8px}
  .pc-table td:nth-child(3)::before{content:"采购价"}
  .pc-table td:nth-child(4)::before{content:"用户售价"}
  .pc-table td:nth-child(5)::before{content:"缓存命中 / 写入"}
  .pc-table td:nth-child(6)::before{content:"分时与阶梯"}
  .pc-table td::before{color:var(--adm-muted);font-size:12px}
  .pc-table td:nth-child(n+3)::before{display:block;margin-bottom:4px}
}
</style>
