import {describe,it,expect} from 'vitest'
import {manualPrice,fromQuote,sameModel} from '../priceDraft'
import type {SourceQuote} from '@/api/admin/priceCenter'
const standard=manualPrice('openai','deepseek-v4-pro')
const offer:SourceQuote={ model:standard.model,provider:'deepseek',currency:'CNY',
  price:{...standard.base,input_price:0.000001,output_price:0.000002} }
describe('price center drafts',()=>{
  it('preserves the nominal currency and only suggests weekday peaks on first import',()=>{
    const p=fromQuote('openai',{kind:'basellm'},offer)
    expect(p.base.input_price).toBe(1e-6)
    expect(p.base.time_pricing?.periods.map(x=>x.multiplier)).toEqual([2,2])
    expect(p.base.time_pricing?.weekdays_only).toBe(true)
    expect(offer.price.time_pricing).toBeNull()
    expect(fromQuote('openai',p.source,offer,offer.price).base.time_pricing).toBeNull()
  })
  it('edits the base only once and keeps independent account terms for a pending price',()=>{
    const p={...standard,model:'public',cost_only:true,account_ids:[12],purchase:.82,sale:1.45,clear_schedule:true}
    const next=fromQuote('openai',{kind:'models'},{...offer,currency:'USD'},undefined,p)
    expect(next).toMatchObject({model:'public',source_model:'deepseek-v4-pro',currency:'USD',watch:true,purchase:.82,sale:1.45,cost_only:true,account_ids:[12]})
    expect(next.base.input_price).toBe(1e-6)
    expect(next.base.time_pricing).toBeNull()
    next.account_ids.push(8)
    expect(p.account_ids).toEqual([12])
  })
  it('matches the same aliases as the gateway and leaves original channel rows intact',()=>{
    const p=manualPrice('openai',standard.model,offer.price)
    expect(p.sale_only).toBe(true)
    expect(p.watch).toBe(false)
    p.base.input_price=4e-6
    expect(offer.price.input_price).toBe(1e-6)
    expect(sameModel('Claude-Sonnet-4.5','claude-sonnet-4-5')).toBe(true)
    expect(sameModel('glm-5.3','glm-5-3')).toBe(false)
  })
  it('previews a removed provider schedule without removing manual schedules',()=>{
    const src={kind:'basellm'} as const
    const manual=fromQuote('openai',src,offer)
    const published=fromQuote('openai',src,{...offer,price:manual.base})
    expect(published.source_schedule).toBe(true)
    expect(fromQuote('openai',src,offer,undefined,published).clear_schedule).toBe(true)
    expect(fromQuote('openai',src,offer,undefined,manual).base.time_pricing?.periods.length).toBe(2)
  })
})
