import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import NodeMap from '../NodeMap.vue'
import { boundsOf, card, connector, layoutNodes, type MapNode } from '../nodeLayout'

const nodes: MapNode[] = [
  { id: 'target', title: '导出', inputs: ['a','b'], kind: 'end' },
  { id: 'start', title: '全局设置', inputs: [], kind: 'start' },
  { id: 'b', title: '起点', inputs: ['start'], kind:'shot', image:'/brand/home/tide.webp' },
  { id: 'a', title: '终点', inputs: ['start'], kind:'shot', image:'https://example.invalid/external.webp' }
]

describe('workflow node layout', () => {
  it('layers unsorted inputs and preserves authored order of parallel shots', () => {
    const { points, links } = layoutNodes(nodes)
    const start = points.get('start')!
    const first = points.get('b')!
    const second = points.get('a')!
    const end = points.get('target')!
    expect(links).toHaveLength(4)
    expect(start.x + card.width).toBeLessThan(first.x)
    expect(second.x + card.width).toBeLessThan(end.x)
    expect(first.x).toBe(second.x)
    expect(first.y + card.height).toBeLessThan(second.y)
    expect(start.y).toEqual((first.y + second.y)/2)
    expect(end.y).toEqual(start.y)
    expect(boundsOf(points)).toMatchObject({ width:end.x + card.width, height:second.y + card.height })
  })

  it('displays cycles, detached nodes and ignores missing, repeated or self links', () => {
    const { points, links } = layoutNodes([
      { id: 'a', inputs: ['b','b','a','missing'] },
      { id: 'b', inputs: ['a'] },
      { id: 'detached', inputs: [] },
      { id: 'c', inputs: ['a'] }
    ])
    expect(links).toHaveLength(3)
    expect(points.size).toBe(4)
    expect(new Set(Array.from(points.values(), p=>p.x+':'+p.y)).size).toBe(4)
    for (const {from,to} of links) {
      expect(connector(points.get(from)!, points.get(to)!)).not.toMatch(/NaN|Infinity/)
    }
  })

  it('lays out long imported chains without recursive traversal', () => {
    const graph = Array.from({ length:1024 }, (_,k)=>({
      id:String(k), inputs:k ? [String(k-1)] : []
    }))
    const { points }=layoutNodes(graph.reverse())
    expect(points.get('1023')!.x).toBeGreaterThan(1023 * card.width)
  })
})

describe('workflow canvas', () => {
  beforeEach(()=>{
    vi.spyOn(HTMLElement.prototype,'clientWidth','get').mockReturnValue(850)
    vi.spyOn(HTMLElement.prototype,'clientHeight','get').mockReturnValue(540)
  })
  afterEach(()=>{ vi.restoreAllMocks() })

  it('uses local artwork only, emits a selection and supports restoring a fit view', async () => {
    const wrapper = mount(NodeMap, {props:{nodes, selected:'b'}})
    expect(wrapper.findAll('.unit')).toHaveLength(4)
    expect(wrapper.findAll('img')).toHaveLength(1)
    expect(wrapper.get('img').attributes('src')).toContain('/brand/home/tide.webp')
    expect(wrapper.get('.current b').text()).toBe('起点')
    await wrapper.get('[data-node="a"]').trigger('click')
    expect(wrapper.emitted('select')).toEqual([['a']])
    const initial=wrapper.get('.world').attributes('style')
    await wrapper.get('button[title="放大"]').trigger('click')
    expect(wrapper.get('.world').attributes('style')).not.toBe(initial)
    await wrapper.get('button[title="显示全部节点"]').trigger('click')
    expect(wrapper.get('.world').attributes('style')).toBe(initial)
    wrapper.unmount()
  })

  it('keeps the initial view readable and navigates to distant nodes on selection', async () => {
    const graph = Array.from({ length:1024 }, (_,k)=>({
      id:String(k), title:'视频节点 '+k, inputs:k ? [String(k-1)] : []
    }))
    const wrapper = mount(NodeMap, {props:{nodes:graph, selected:'0'}})
    expect(parseInt(wrapper.get('.amount').text())).toBeGreaterThanOrEqual(80)
    expect(wrapper.findAll('.unit').length).toBeLessThan(20)
    await wrapper.setProps({selected:'1023'})
    expect(wrapper.get('.current b').text()).toBe('视频节点 1023')
    wrapper.unmount()
  })
})
