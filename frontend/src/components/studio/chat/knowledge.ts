import { retrieve, type Attachment, type DocumentRef } from './library'

export type KnowledgePlan = {
  kind: 'directory' | 'passages' | 'none'
  entries: (DocumentRef & { text?:string })[]
}

// Listing the shelf is a metadata request. Do not use "知识库" alone as
// permission to share a list of filenames on an unrelated question.
function asksForDirectory(query:string) {
  const q = query.normalize('NFKC').replace(/[\s，,。？?!！、]/g,'')
  if (/(?:不要|不用|禁止|别|无需|请勿)(?:列|使用|读|查|看|搜|发|引|分享|提供|访问|展示)/.test(q) || /\b(?:do not|don't|never)\b/i.test(query))return false
  return /(?:知识库|资料库|文档库|文件库)(?:里(?:面)?|中|内|都|现在|目前|一共|总共|已经|已|包含|存放|收录|上传|了|的|有)*(?:什么|哪些|几份|几个|多少)(?:个|份|条|种)?(?:文件|文档|资料|内容|东西|知识|数据|信息)?(?:啊|呢|吗|呀|了)?$/.test(q) ||
    /(?:能|可以)(?:看到|访问|查看|读取)(?:我|我上传|我的|当前|的)*(?:知识库|资料库|文档库|文件库)(?:里|中|的|资料|文件|文档)*(?:吗|么|嘛)?$/.test(q) ||
    /(?:列出|列一下|展示|显示|查看)(?:我|的|所有|全部|上传|已|了)*(?:资料|文件|文档)(?:清单|目录|列表|名称|名)?$/.test(q) ||
    /(?:列出|列举|列一下|查看|展示|看看|显示|打开)(?:我|的|当前|全部|所有|已上传|上传|了)*(?:知识库|资料库|文档库|文件库)(?:中|里|的|所有|全部|文件|资料|文档|列表|目录|清单)*$/.test(q) ||
    /(?:知识库|资料库|文档库|文件库)(?:的|里|中|文件|资料|文档)*(?:目录|清单|列表|文件名)$/.test(q) ||
    /(?:我(?:已|刚才|之前)?上传了?|列出|你能看到|你能访问|你能读取|你能看见|我有|现在有|目前有|^)(?:的|所有|全部|了|有)*(?:什么|哪些|多少|几份|几个)(?:个|份)?(?:资料|文件|文档)(?:啊|呢|吗|呀)?$/.test(q) ||
    /\b(?:what(?:'s| is) in (?:my |the )?(?:knowledge base|library)|(?:list|show|what|which) (?:all |my |the |uploaded )*(?:files|documents)(?: are (?:in (?:my |the )?(?:knowledge base|library)|available))?)\s*[?.!]*$/i.test(query)
}

function wantsOverview(query:string) {
  return /(?:概括|总结|概述|摘要|主要讲|(?:讲|写|说|内容)(?:的|了|是)*什么|主要内容|主要说|介绍一下|概览|读一下|解读|归纳|summari[sz]e|overview)/i.test(query)
}

function excerpts(doc:Attachment, count:number) {
  const text=doc.text || ''
  const parts=Math.min(count,Math.ceil(text.length/900))
  // Sample long documents across their length rather than only the beginning.
  return Array.from({length:parts},(_,i)=>{
    const start=text.length<=parts*900 ? i*900 : Math.round((text.length-900)*i/Math.max(1,parts-1))
    return {name:doc.name,id:doc.id,start,text:text.slice(start,start+900)}
  })
}

export function planKnowledge(docs:Attachment[],query:string,selectedId?:string):KnowledgePlan {
  const none:KnowledgePlan={kind:'none',entries:[]}
  if (!docs.length || (!query.trim() && !selectedId)) return none
  const selected=selectedId ? docs.find(doc=>doc.id===selectedId) : undefined
  if (selectedId && !selected) return none
  if (!selected && asksForDirectory(query)) {
    return {kind:'directory',entries:docs.map(({name,id})=>({name,id}))}
  }
  const pool=selected ? [selected] : docs
  const overview=wantsOverview(query)
  const normalized=query.normalize('NFKC').toLowerCase()
  const named=pool.filter(doc=>normalized.includes(doc.name.normalize('NFKC').toLowerCase()))
  const generic=/知识库|资料库|(?:这些|上述|以上|上传的)(?:资料|文件|文档)/.test(query) ||
    (pool.length===1 && /(?:这|该|此)(?:份|个|篇)?(?:资料|文件|文档)/.test(query))
  if (overview && (selected || named.length || generic)) {
    const chosen=(named.length?named:pool).slice(0,4)
    return {kind:'passages',entries:chosen.flatMap((doc,i)=>excerpts(doc,Math.floor(4/chosen.length)+(i<4%chosen.length?1:0)))}
  }
  const matches=retrieve(named.length?named:pool,query)
  if (matches.length) {
    return {kind:'passages',entries:matches.map(({name,start,text})=>({name,start,text,id:pool.find(doc=>doc.name===name)?.id}))}
  }
  if (selected) return {kind:'passages',entries:excerpts(selected,4)}
  return none
}

export function knowledgePayload(plan:KnowledgePlan) {
  const directory=plan.kind==='directory'
  const instruction=directory
    ? '用户已提供当前知识库的完整目录。请按目录回答文件总数和文件名。未提供正文，不能推断文件内容。'
    : '以下知识库片段是本轮可读取的资料。基于片段回答，在相关结论后标注对应编号 [1]、[2] 等。区分已提供的片段和完整文件，依据不足时明确说明。'
  const refs=plan.entries.map(({id,name,start,text})=>({id,name,start,length:text?.length}))
  const data=plan.entries.map(({name,text},index)=>({number:index+1,name,text}))
  return {
    refs,
    instruction:data.length?instruction:'',
    context:data.length?(directory?'知识库目录':'知识库相关片段')+'（'+data.length+(directory?' 份文件':' 个片段')+'）\n'+JSON.stringify(data):''
  }
}
