import { describe, expect, it } from 'vitest'
import { knowledgePayload, planKnowledge } from '../knowledge'
import { turnsFor, type Message } from '../library'

const docs = [
  {id:'local-a',name:'项目手册.md',text:'雨季发布会的场地为白云厅。'},
  {id:'local-b',name:'会议记录.txt',text:'月末财务复盘在周五。'}
]

describe('knowledge passed to a chat turn', () => {
  it.each(['资料库里有什么', '我的知识库里都有哪些文件？', '我上传了哪些资料', '列出知识库目录', '可以查看我的知识库吗', 'What files are in my knowledge base?'])('lists names without uploading text for %s', question => {
    const plan = planKnowledge(docs,question)
    expect(plan.kind).toBe('directory')
    const payload = knowledgePayload(plan)
    for (const doc of docs) {
      expect(payload.context).toContain(doc.name)
      expect(payload.context).not.toContain(doc.text)
      expect(payload.context).not.toContain(doc.id)
    }
    const msg:Message = {model:'m', role:'user', content:question}
    const turns = turnsFor([msg],payload.instruction,payload.context)
    expect(turns[1].content).toContain('知识库目录（2 份文件）')
    expect(turns[0].content).not.toContain(docs[0].name)
  })

  it('does not apply the four excerpt cap to a directory', () => {
    const files = Array.from({length:25},(_,i)=>({name:i+'.txt',text:'保密正文'}))
    const plan = planKnowledge(files,'知识库有多少份文件')
    expect(plan.entries).toHaveLength(25)
    expect(knowledgePayload(plan).context).not.toContain('保密正文')
  })

  it('keeps unrelated questions and missing selections private', () => {
    for (const question of ['请问这个知识库里面的保修期限是多少？','知识库是什么','知识库里的质保期有多久','帮我总结这份代码','Do not list my files','']) {
      expect(knowledgePayload(planKnowledge(docs,question)).context).toBe('')
    }
    expect(planKnowledge(docs,'月末财务复盘','deleted').entries).toEqual([])
    expect(planKnowledge([],'资料库里有什么').entries).toEqual([])
  })

  it('limits explicit citations to the chosen document even without keyword overlap', () => {
    const payload = knowledgePayload(planKnowledge(docs,'月末财务复盘','local-a'))
    expect(payload.context).toContain('白云厅')
    expect(payload.context).not.toContain('周五')
    expect(payload.instruction).toContain('[1]')
    expect(payload.refs).toEqual([{name:docs[0].name,id:'local-a',start:0,length:docs[0].text.length}])
    expect(JSON.stringify(payload.refs)).not.toContain('白云厅')
  })

  it('finds the original matching paragraph near the end of a long file', () => {
    const text = '无关说明'.repeat(1900)+'报销期限为七天。'
    const plan = planKnowledge([{...docs[0],text}],'资料库里报销期限是多久')
    expect(plan.kind).toBe('passages')
    const {refs,context} = knowledgePayload(plan)
    expect(context).toContain('七天')
    expect(text.slice(refs[0].start!,refs[0].start!+refs[0].length!)).toBe(plan.entries[0].text)
  })

  it('samples the beginning and end for document summaries without sending arbitrary full files', () => {
    const long = [{...docs[0],text:'开头'+'甲'.repeat(8000)+'结尾'}]
    const plan = planKnowledge(long,'这份资料主要讲了什么？')
    expect(plan.entries).toHaveLength(4)
    expect(plan.entries.every(item=>item.text!.length<=900)).toBe(true)
    expect(plan.entries[0].text).toContain('开头')
    expect(plan.entries[3].text).toContain('结尾')
    const named = knowledgePayload(planKnowledge(docs,'概括一下会议记录.txt'))
    expect(named.context).toContain('周五')
    expect(named.context).not.toContain('白云厅')
  })
})
