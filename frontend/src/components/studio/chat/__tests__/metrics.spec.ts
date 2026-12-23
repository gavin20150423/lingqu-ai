import {afterEach,describe,expect,it,vi} from 'vitest'
import type {ApiKey} from '@/types'
import {apiClient} from '@/api/client'
import {enrich,quote,sampleHint,successLabel,type ModelCard} from '../catalog'

vi.mock('@/api/client',()=>({apiClient:{get:vi.fn()}}))
vi.mock('@/api/usage',()=>({getDashboardModels:async()=>({models:[]})}))

const key={key:'test',id:23,group_id:9,group:{platform:'openai'}} as ApiKey
const signal=new AbortController().signal
const stats={
  group_id:9,window_hours:24,errors_enabled:true,
  models:[{model:'gpt-6.2-sol',success_rate:.875,avg_ms:1800,ttft_ms:500}],
  prices:{'gpt-6.2-sol':{input:2e-6,output:10e-6}}
}
function setup(rate=1.5) {
  vi.stubGlobal('fetch',vi.fn(async (url:string)=>Response.json(url.includes('billing')
    ?{effective_rate_multiplier:rate}
    :{models:[{slug:'gpt-6.2-sol',context_window:500000,max_context_window:872000}]})))
}
afterEach(()=>{vi.unstubAllGlobals();vi.clearAllMocks()})
describe('group chat metrics',()=>{
  it('uses only the selected group schedule, never a stale or historical quote for a tier',async()=>{
    setup()
    const cards:ModelCard[]=[{id:'gpt-6.2-sol',average:99}]
    const pricing={billing_mode:'token',input_price:1e-6,output_price:3e-6,intervals:[]}
    const model={
      name:cards[0].id,pricing,time_pricing:{
        timezone:'UTC',periods:[
          {start_time:'00:00',end_time:'12:00',multiplier:2},
          {start_time:'12:00',end_time:'00:00',multiplier:2}
        ]
      }
    }
    const plaza=(intervals:unknown[])=>({data:{groups:[
      {id:8,models:[{...model,pricing:{...pricing,input_price:10}}]},
      {id:9,models:[{...model,pricing:{...pricing,intervals}}]}
    ]}})
    vi.mocked(apiClient.get).mockResolvedValueOnce({data:stats}).mockResolvedValueOnce(plaza([]))
      .mockResolvedValueOnce({data:stats}).mockResolvedValueOnce(plaza([{min_tokens:0}]))
    await enrich(cards,key,{model_plaza_enabled:true},signal,false)
    expect(cards[0].input).toBeUndefined()
    expect(quote(cards[0],1e6,1e6)).toBe('全天 · 约 $12')
    await enrich(cards,key,{model_plaza_enabled:true},signal,false)
    expect(cards[0].tariff).toBeUndefined()
    expect(quote(cards[0],1e6,1e6)).toContain('阶梯计费')
  })
  it('marks prices without schedule metadata as reference only',async()=>{
    setup()
    const cards:ModelCard[]=[{id:'deepseek-custom'}]
    const model={name:cards[0].id,pricing:{billing_mode:'token',input_price:1e-6,output_price:3e-6}}
    vi.mocked(apiClient.get).mockResolvedValueOnce({data:stats})
      .mockResolvedValueOnce({data:[{platforms:[{groups:[{id:9}],supported_models:[model]}]}]})
    await enrich(cards,key,{available_channels_enabled:true},signal,false)
    expect(cards[0].tariff).toBeUndefined()
    expect(quote(cards[0],1e6,1e6)).toBe('基础参考 约 $6')
  })
  it('separates actual grouped request outcomes, token windows and effective quotes',async()=>{
    setup()
    vi.mocked(apiClient.get).mockResolvedValue({data:stats})
    const cards:ModelCard[]=[{id:'gpt-6.2-sol'},{id:'model/a+b'}]
    await enrich(cards,key,{available_channels_enabled:false},signal)
    expect(apiClient.get).toHaveBeenCalledWith('/usage/chat-models?api_key_id=23&model=gpt-6.2-sol&model=model%2Fa%2Bb',{signal})
    expect(cards[0]).toMatchObject({rate:1.5,context:500000,maxContext:872000,ms:1800,ttft:500})
    expect(successLabel(cards[0])).toBe('87.5%')
    expect(successLabel(cards[1])).toBe('无样本')
    expect(quote(cards[0],1e6,1e6)).toEqual('约 $18')
  })
  it('avoids stale success percentages with disabled error logs, and keeps a zero multiplier',async()=>{
    setup(0)
    vi.mocked(apiClient.get).mockResolvedValue({data:{...stats,errors_enabled:false}})
    const cards:ModelCard[]=[{id:'gpt-6.2-sol',availability:100}]
    await enrich(cards,key,{},signal,false)
    expect(cards[0].availability).toBeUndefined()
    expect(sampleHint(cards[0])).toContain('未开启错误采集')
    expect(quote(cards[0],100,100)).toEqual('约 $0')
    expect(successLabel({id:'m',availability:0})).toBe('0%')
    expect(successLabel({id:'m',availability:99.99})).toBe('>99.9%')
  })
  it('does not present a different group as a sample for this model',async()=>{
    setup()
    vi.mocked(apiClient.get).mockResolvedValue({data:{...stats,group_id:10}})
    const cards:ModelCard[]=[{id:'gpt-6.2-sol',availability:100,ms:400}]
    await enrich(cards,key,{available_channels_enabled:false},signal)
    expect(successLabel(cards[0])).toBe('未获取')
    expect(cards[0].ms).toBeUndefined()
    expect(cards[0].input).toBeUndefined()
    expect(cards[0].rate).toBe(1.5)
  })
})
