import { getRate, type ChatBillingInfo, type ModelInfo, type ReasoningEffort } from '@/api/studioChat'
import { makeChatTariff, tariffAt, type ChatTariff, type CurrentTariff } from './priceSchedule'
import { getModelPlaza, type PlazaModel } from '@/api/modelPlaza'
import { apiClient } from '@/api/client'
import { buildCodexModelsManifestUrl } from '@/api/codex'
import { getDashboardModels } from '@/api/usage'
import { getAvailable } from '@/api/channels'
import type { ApiKey } from '@/types'

export type ModelCard = ModelInfo & {
  input?:number;output?:number;perRequest?:number
  tariff?: ChatTariff; reference?:boolean; tiered?:boolean
  average?:number;ms?:number;availability?:number;ttft?:number
  rate?:number;maxContext?:number
  sampling?:'ready'|'disabled'|'error'
}
type Config = {model_plaza_enabled?:boolean; available_channels_enabled?:boolean}

// Match gateway aliases for display only. Keep the exact model ID for requests.
function modelName(id: string) {
  const prefix = Math.max(id.lastIndexOf('/'), id.lastIndexOf(':'))
  return id.slice(prefix + 1).trim().toLowerCase().replace(/[-_\s]+/g, '-')
}

export function isChatModel(id: string): boolean {
  const name = modelName(id)
  return !!name && !/^(?:gpt-image|codex-auto-review)(?:-|$)/.test(name) &&
    !/(?:^|-)openai-compact$/.test(name)
}

export function canSetReasoning(id: string): boolean {
  if (!isChatModel(id)) return false
  const name = modelName(id)
  if (/^o1-(?:mini|preview)(?:-|$)/.test(name) || /-(?:audio|realtime|transcribe|tts)(?:-|$)/.test(name)) return false
  return /^(?:gpt-?[56](?:[.-]|$)|(?:codex|o[134])(?:-|$))/.test(name)
}

export function reasoningLevels(id: string, ceiling?: string): ReasoningEffort[] {
  if (!canSetReasoning(id)) return []
  const levels: ReasoningEffort[] = ['low','medium','high']
  const name = modelName(id)
  if (/^gpt-?[56]/.test(name)) levels.push('xhigh')
  if (/^gpt-?(?:6|5\.6)(?:[.-]|$)/.test(name)) levels.push('max')
  if (ceiling === 'none' || ceiling === 'minimal') return []
  const last = levels.findIndex(level => level === ceiling)
  return last === -1 ? levels : levels.slice(0, last + 1)
}

export const money=(n:number)=>'$'+(n===0?'0':n<0.00001?'<0.00001':String(+n.toFixed(5)))
export function quote(card:ModelCard | undefined, input:number,output:number,current?:CurrentTariff) {
  if (card?.tariff) {
    const row = (current ?? tariffAt(card.tariff)).rows.find(r=>r.active)
    if (row) return row.label+' · 约 '+money(row.input*input+row.output*output)
  }
  if (card?.tiered) return '阶梯计费 · 按实际用量'
  const prefix=card?.reference?'基础参考 ':''
  if (card?.perRequest!=null) return prefix+'按次 '+money(card.perRequest)
  if (card?.input!=null && card?.output!=null) {
    return prefix+'约 '+money(card.input*input+card.output*output)
  }
  if (card?.average!=null) return '历史均价 '+money(card.average)+'/次'
  return '按实际用量计费'
}

function clearPrice(card:ModelCard) {
  card.input=card.output=card.perRequest=card.tariff=card.reference=card.tiered=undefined
}

function price(card:ModelCard,model:Pick<PlazaModel,'pricing'|'time_pricing'>,billing:ChatBillingInfo,offset:number,reference=false) {
  const p=model.pricing
  const rate=billing.effective_rate_multiplier
  if (!p && !model.time_pricing?.periods?.length) return
  clearPrice(card)
  if (p?.intervals?.length) { card.tiered=true; return }
  if (model.time_pricing?.periods?.length) {
    card.tariff=makeChatTariff(model,billing,offset)
    return
  }
  if (!p) return
  card.reference=reference
  if (p.billing_mode==='per_request' && p.per_request_price!=null) card.perRequest=p.per_request_price*rate
  if (p.billing_mode==='token' && p.input_price!=null && p.output_price!=null) {
    card.input=p.input_price*rate
    card.output=p.output_price*rate
  }
}

type Stats = {
  group_id:number
  window_hours:number
  errors_enabled:boolean
  models:Array<{model:string;success_rate:number|null;avg_ms:number|null;ttft_ms:number|null}>
  prices:Record<string,{input:number;output:number}>
}

export function successLabel(card:ModelCard) {
  if (card.availability!=null) {
    if (card.availability>99.9 && card.availability<100) return '>99.9%'
    if (card.availability>0 && card.availability<0.1) return '<0.1%'
    return Number(card.availability.toFixed(1))+'%'
  }
  switch(card.sampling) {
    case 'ready': return '无样本'
    case 'disabled': return '未统计'
    case 'error': return '未获取'
    default: return '…'
  }
}

export function duration(ms:number) {
  return ms<1000 ? Math.round(ms)+' ms' : Number((ms/1000).toFixed(2))+' s'
}
export function contextSize(value:number) {
  if(value>=1e6) return Number((value/1e6).toFixed(2))+'M'
  if(value>=1000) return Number((value/1000).toFixed(1))+'K'
  return String(value)
}

async function contexts(cards:ModelCard[],key:ApiKey,signal:AbortSignal) {
  if (key.group?.platform!=='openai') return
  const response=await fetch(buildCodexModelsManifestUrl(''), {
    headers:{Authorization:'Bearer '+key.key},signal,redirect:'error',cache:'no-store'
  })
  if(!response.ok)return
  const payload=await response.json()
  if(!Array.isArray(payload?.models) || signal.aborted)return
  const byID=new Map(cards.map(c=>[c.id,c]))
  for(const item of payload.models){
    const card=byID.get(item?.slug)
    if(!card)continue
    if(Number.isSafeInteger(item.context_window) && item.context_window>0)card.context??=item.context_window
    if(Number.isSafeInteger(item.max_context_window) && item.max_context_window>(card.context||0)){
      card.maxContext=item.max_context_window
    }
  }
}

async function statistics(cards:ModelCard[],key:ApiKey,signal:AbortSignal) {
  const prices=new Map<string,{input:number;output:number}>()
  for(let i=0;i<cards.length && !signal.aborted;i+=100) {
    const batch=cards.slice(i,i+100)
    const params=new URLSearchParams({api_key_id:String(key.id)})
    for(const card of batch)params.append('model',card.id)
    try{
      const {data}=await apiClient.get<Stats>('/usage/chat-models?'+params,{signal})
      if(data.group_id!==key.group_id || data.window_hours!==24)throw new Error('统计范围不匹配')
      const byID=new Map(data.models.map(m=>[m.model,m]))
      for(const card of batch){
        const row=byID.get(card.id)
        card.sampling=data.errors_enabled?'ready':'disabled'
        card.availability=data.errors_enabled && row?.success_rate!=null ? row.success_rate*100 : undefined
        card.ms=row?.avg_ms??undefined
        card.ttft=row?.ttft_ms??undefined
        const price=data.prices?.[card.id]
        if(price)prices.set(card.id,price)
      }
    }catch{
      for(const card of batch){
        card.sampling='error'
        card.availability=card.ms=card.ttft=undefined
      }
    }
  }
  return prices
}

export async function enrich(cards:ModelCard[],key:ApiKey,config:Config|null|undefined,signal:AbortSignal,initial=true) {
  if(!cards.length || signal.aborted)return
  const byID=new Map(cards.map(card=>[card.id,card]))
  const metrics=statistics(cards,key,signal)
  let info:ChatBillingInfo|undefined, offset=0
  const multiplier=getRate(key.key,signal,data=>{
    info=data
    const stamp=Date.parse(data.observed_at??'')
    if(Number.isFinite(stamp))offset=stamp-Date.now()
  }).catch(()=>undefined)
  async function prices() {
    const [base,rate]=await Promise.all([metrics,multiplier])
    if (signal.aborted) return
    // Apply each refresh together so the 2-minute poll never swaps a scheduled
    // price for a historical average while the public catalogue is in flight.
    let models:Pick<PlazaModel,'name'|'pricing'|'time_pricing'>[]=[]
    if (key.group_id && rate!=null) {
      if (config?.model_plaza_enabled) {
        const plaza=await getModelPlaza({signal}).catch(()=>undefined)
        models=plaza?.groups.find(g=>g.id===key.group_id)?.models??[]
      } else if(config?.available_channels_enabled!==false && base.size<cards.length) {
        const channels=await getAvailable({signal}).catch(()=>[])
        models=channels.flatMap(c=>c.platforms).filter(p=>p.groups.some(g=>g.id===key.group_id))
          .flatMap(p=>p.supported_models)
      }
    }
    if (signal.aborted) return
    for(const c of cards){
      c.rate=rate
      clearPrice(c)
    }
    if(rate==null || !key.group_id)return
    const billing=info??{effective_rate_multiplier:rate}
    for(const [id,p] of base) {
      const card=byID.get(id)
      if(card && Number.isFinite(p.input) && Number.isFinite(p.output)){
        card.input=p.input*rate
        card.output=p.output*rate
      }
    }
    // /channels/available does not expose windows, so only advertise a reference price.
    const reference=!config?.model_plaza_enabled
    for(const m of models) {
      const card=byID.get(m.name)
      if (card && !(reference && base.has(card.id))) price(card,m,billing,offset,reference)
    }
  }
  async function history() {
    const {models}=await getDashboardModels({api_key_id:key.id,model_source:'requested'})
    for(const item of models||[]) {
      const card=byID.get(item.model)
      if (card && item.requests>0 && item.actual_cost!=null) card.average=item.actual_cost/item.requests
    }
  }
  await Promise.allSettled([prices(),initial && contexts(cards,key,signal),initial && history()])
}
export function sampleHint(card:ModelCard) {
  switch(card.sampling) {
    case 'ready': return card.availability==null?'近 24 小时没有已记录的请求':'当前分组近 24 小时已记录请求的成功率'
    case 'disabled': return '未开启错误采集，无法计算成功率'
    case 'error': return '分组统计暂不可用'
    default: return '正在读取分组统计'
  }
}

export function provider(id:string) {
  if (/claude/i.test(id)) return 'Anthropic'
  if (/gemini/i.test(id)) return 'Google'
  if (/deepseek/i.test(id)) return 'DeepSeek'
  if (/gpt|^o\d|^codex/i.test(id)) return 'OpenAI'
  if (/qwen/i.test(id)) return 'Qwen'
  if (/grok/i.test(id)) return 'xAI'
  return '其他'
}
export function pretty(id:string) {
  return id.replace(/^claude-(opus|sonnet|haiku)-(\d)-(\d)$/i, (_,tier,a,b) => 'Claude '+tier[0].toUpperCase()+tier.slice(1)+' '+a+'.'+b)
    .replace(/^gpt-([\d.]+)-([a-z])/i, (_,version,initial) => 'GPT-'+version+' '+initial.toUpperCase())
    .replace(/^gpt-/i,'GPT-').replace(/^gemini-/i,'Gemini ').replace(/^deepseek-/i,'DeepSeek ')
}
