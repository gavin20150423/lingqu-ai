import { beforeEach, describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import { nextTick } from 'vue'
import Storyboard from '../Storyboard.vue'
import { makeShot, motions, readShots, scriptShots, shotPrompt, workflowShots } from '../storyboard'

describe('storyboard',()=>{
  it('splits an ordered script and preserves meaningful numeric descriptions',()=>{
    const rows=scriptShots('镜头 01：晨曦\r\nShot 2: 追逐\n\n3D 动画')
    expect(rows.map(shotPrompt)).toEqual(['晨曦','追逐','3D 动画'])
    expect(shotPrompt(makeShot(rows[0].text,4,motions[2]))).toBe('缓慢推近，晨曦')
  })
  it('round-trips JSON with new identities and no unrelated input fields',()=>{
    const row=makeShot('灯光',6,'缓慢拉远')
    const [loaded]=readShots([{...row,extra:'ignored'}])
    expect(loaded.id).not.toBe(row.id)
    expect(loaded).toEqual({...row,id:loaded.id})
  })
  it('rejects oversized or invalid projects without adding partial rows',()=>{
    expect(()=>scriptShots('x\n'.repeat(51))).toThrow()
    expect(()=>readShots([makeShot('镜湖'),{text:'山峰',seconds:-1}])).toThrow()
    expect(()=>readShots([{text:'湖',motion:'任意'}])).toThrow()
    expect(()=>readShots([{}])).toThrow()
  })
})

describe('workflow shots', () => {
  beforeEach(() => localStorage.clear())
  const mountBoard = (owner = 41) => mount(Storyboard, { props: { owner } })

  it('preserves existing shots, order, timing and motion when saving to a workflow', async () => {
    const board = mountBoard()
    board.vm.add('雪山', 6)
    expect(board.vm.addBatch([{ text: '湖面', seconds: 1 }, { text: '星空', seconds: 30 }])).toBe(true)
    await nextTick()
    await board.get('article select').setValue('缓慢推近')
    await board.get('.reuse').trigger('click')
    const rows = [
      { text: '缓慢推近，雪山', seconds: 6 },
      { text: '湖面', seconds: 1 },
      { text: '星空', seconds: 30 }
    ]
    expect(board.emitted('reuse')).toEqual([[rows]])
    board.unmount()
    const personal = mountBoard(42)
    expect(personal.find('.reuse').exists()).toBe(false)
    personal.unmount()
    const restored = mountBoard()
    await restored.get('.reuse').trigger('click')
    expect(restored.emitted('reuse')).toEqual([[rows]])
    restored.unmount()
  })

  it('keeps the caption, aspect and required media with their shot on transfer and reload', async () => {
    const board=mountBoard()
    const row={text:'雨幕',seconds:5,ratio:'9:16',caption:'天晴',requirements:'请提供首帧。'}
    expect(board.vm.addBatch([row])).toBe(true)
    await nextTick()
    await board.get('[title="复制镜头"]').trigger('click')
    board.unmount()
    const restored=mountBoard()
    await restored.get('.reuse').trigger('click')
    expect(restored.emitted('reuse')).toEqual([[[row,row]]])
    expect(()=>workflowShots([{...row,ratio:'0:0'}])).toThrow()
    expect(()=>readShots([{...row,caption:'x'.repeat(181)}])).toThrow()
    restored.unmount()
  })

  it('rejects the entire transfer on capacity and validation errors', async () => {
    const board = mountBoard()
    const row = { text: '雪山', seconds: 3 }
    board.vm.add('旧镜头')
    expect(board.vm.addBatch(Array(50).fill(row))).toBe(false)
    await nextTick()
    expect(board.get('[role=status]').text()).toContain('50')
    for (const invalid of [0, 31, 1.25, NaN]) {
      expect(board.vm.addBatch([row, { ...row, seconds: invalid }])).toBe(false)
    }
    expect(board.vm.addBatch([{ ...row, text: '   ' }])).toBe(false)
    expect(board.vm.addBatch([{ ...row, text: 'a'.repeat(12001) }])).toBe(false)
    expect(board.vm.addBatch([])).toBe(false)
    expect(board.findAll('article')).toHaveLength(1)
    await board.get('.reuse').trigger('click')
    expect(board.emitted('reuse')).toEqual([[[{ text: '旧镜头', seconds: 5 }]]])
    board.unmount()
  })

  it('keeps long legacy shots readable and asks the user to adjust them before transfer', async () => {
    localStorage.setItem('lingqu:story:v1:41', JSON.stringify({ shots: [makeShot('天空', 120)] }))
    const board = mountBoard()
    await board.get('.reuse').trigger('click')
    expect(board.emitted('reuse')).toBeUndefined()
    expect(board.get('[role=status]').text()).toContain('30')
    await board.get('article input[aria-label="计划时长"]').setValue('30')
    await board.get('.reuse').trigger('click')
    expect(board.emitted('reuse')).toEqual([[[{ text: '天空', seconds: 30 }]]])
    board.unmount()
  })

  it('strips unrelated fields on the way to a workflow', () => {
    const row = { text: ' 云海 ', seconds: 5, extra: 'unrelated' }
    expect(workflowShots([row])).toEqual([{ text: '云海', seconds: 5 }])
  })
})
