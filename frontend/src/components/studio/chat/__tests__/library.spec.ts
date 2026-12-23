import { describe, expect, it } from 'vitest'
import { branch, estimateTokens, newThread, retrieve, transcript, turnsFor, type Message } from '../library'
import { quote } from '../catalog'

describe('personal chat context', () => {
  const prompt: Message = {role:'user', model:'first', content:'简报', files:[{name:'doc',text:'document only'}]}
  const answer: Message = {role:'assistant', model:'first', content:'reply'}
  it('isolates a branch and keeps the original context after switching models', () => {
    const root = {...newThread('first'), messages:[prompt,answer,prompt], instruction:'respond briefly'}
    const child = branch(root,1)
    child.model = 'next'
    child.messages[0].files[0].text = 'new'
    expect(child.parent).toBe(root.id)
    expect(child.instruction).toBe(root.instruction)
    expect(child.messages).toHaveLength(2)
    expect(root.messages[0].files?.[0].text).toBe('document only')
    expect(transcript(child)).not.toContain('document only')
    expect(transcript(child)).not.toContain('respond briefly')
  })
  it('omits failed pairs, sends text and images separately and includes knowledge only once', () => {
    const turns=turnsFor([prompt,{...answer,issue:'stopped'},{...prompt,content:'again'},answer,
      {...prompt,model:'second',files:[{name:'a',image:'data:image/png;base64,AAA'}]}], 'persona', 'references')
    expect(turns.map(t=>t.role)).toEqual(['system','user','assistant','user'])
    expect(turns[1].content).toContain('document only')
    expect(turns[1].content).not.toContain('references')
    expect(turns[3].content).toEqual([{type:'text',text:'简报\n\nreferences'},{type:'image_url',image_url:{url:'data:image/png;base64,AAA'}}])
    expect(estimateTokens(turns)).toBeGreaterThan(20)
  })
  it('limits Chinese retrieval to four relevant snippets', () => {
    const files=[{name:'x',text:'发行计划'.repeat(1300)},{name:'y',text:'unrelated'}]
    const results=retrieve(files,'下周发行计划是什么')
    expect(results).toHaveLength(4)
    expect(results.every(r=>r.name==='x' && r.text.length<=900)).toBe(true)
    expect(retrieve(files,'missing')).toEqual([])
  })
  it('keeps the actual question after a long Chinese preamble and picks up spaced PDF text', () => {
    const preamble=Array.from({length:250},(_,i)=>String.fromCharCode(0x4e00+i)).join('')
    const docs=[{name:'发运.pdf',text:'冷 链 配 送 时 效为两天。'}]
    expect(retrieve(docs,preamble+'，请问冷链配送时效是多少？')[0]?.text).toContain('两天')
  })
  it('does not send unrelated files based on generic question words, English substrings or file extensions', () => {
    const docs=[
      {name:'文档.pdf',text:'请问这个资料里面的内容是什么？'},
      {name:'billing.pdf',text:'The user may have paid for it.'},
    ]
    expect(retrieve(docs,'请问这个知识库里面的保修期限是多少？')).toEqual([])
    expect(retrieve(docs,'What is the AI model?')).toEqual([])
    expect(retrieve(docs,'missing.pdf')).toEqual([])
  })
  it('does not split matching terms from their values at snippet boundaries', () => {
    const docs=[{name:'员工手册.md',text:'甲'.repeat(639)+'暗号是青龙。'+'乙'.repeat(1500)}]
    const matches=retrieve(docs,'请问暗号是什么')
    expect(matches).toHaveLength(1)
    expect(matches[0].text).toContain('暗号是青龙')
    expect(matches[0].text.length).toBeLessThanOrEqual(900)
    const english=[{name:'handbook',text:'x'.repeat(640)+'airplane'}]
    expect(retrieve(english,'airplane')).toEqual([])
    const holiday=[{name:'手册',text:'甲'.repeat(650)+'请假需提前三天。'}]
    expect(retrieve(holiday,'请假')).toHaveLength(1)
  })
  it('prefers relevant passages inside the requested file over a repeating filename bonus', () => {
    const docs=[{name:'合同.pdf',text:'甲'.repeat(4600)+'续费金额为 123 元。'}]
    const matches=retrieve(docs,'请问合同.pdf 的续费金额是多少？')
    expect(matches).toHaveLength(1)
    expect(matches[0].text).toContain('续费金额为 123 元')
    expect(retrieve(docs,'合同.pdf')).toHaveLength(1)
  })
  it('never duplicates knowledge or puts it in an assistant turn when objects are reused', () => {
    const repeated=turnsFor([prompt,answer,prompt],'memory','knowledge')
    expect(repeated[0]).toEqual({role:'system',content:'memory'})
    expect(repeated[1].content).not.toContain('knowledge')
    expect(repeated[3].content).toContain('knowledge')
    expect(turnsFor([prompt,answer],'','knowledge')[1].content).toBe('reply')
  })
  it('distinguishes unknown, historical, flat and token prices', () => {
    expect(quote(undefined,100,10)).toBe('按实际用量计费')
    expect(quote({id:'a',average:0.45},100,10)).toBe('历史均价 $0.45/次')
    expect(quote({id:'a',perRequest:0,average:0.45},100,10)).toBe('按次 $0')
    expect(quote({id:'a',input:.002,output:.003},100,10)).toBe('约 $0.23')
  })
})
