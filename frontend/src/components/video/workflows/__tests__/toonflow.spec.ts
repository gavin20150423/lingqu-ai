import { describe, expect, it } from 'vitest'
import { shotPrompt, workflowShots } from '../../storyboard'
import { readToonflow } from '../toonflow'

const header = '|序号|画面描述|时长|景别|运镜|台词|音效|\n|---|:---|---:|:---:|---|---|---|'
const row = '|1|晨雾散开|3.5s|全景|缓慢推近|出发！|鸟鸣|'
describe('Toonflow seven-column storyboard tables', () => {
  it('captures shots in order without importing headings, node references or other prose', () => {
    const rows = readToonflow([
      '## 场1：湖边', '### 片段1（约4s）','引用资产名称：湖面、木船','引用资产：node-private-id',
      header, row, '', '### 片段2', header, '|1|左\\|右灯依次亮起|约 2 秒|近景|倾斜俯拍|无|—|',
      '', '创作备忘',
    ].join('\r\n'))!
    expect(rows).toHaveLength(2)
    expect(rows[0]).toMatchObject({motion:'缓慢推近',seconds:4,caption:'出发！',requirements:'湖面、木船'})
    expect(shotPrompt(rows[0])).toContain('缓慢推近，全景，晨雾散开')
    expect(rows[0].text).toContain('鸟鸣')
    expect(JSON.stringify(rows)).not.toContain('node-private-id')
    expect(rows[1].text).toBe('近景，左|右灯依次亮起，倾斜俯拍')
    expect(rows[1].requirements).toBeUndefined()
    expect(workflowShots(rows)).toHaveLength(2)
  })
  it('accepts pasted tables without outer pipes and converts line breaks to plain text', () => {
    const script = header + '\n1 | 火车驶来<br/>穿过隧道 | 0.4 | 中景 | 固定镜头 | — | 鸣笛'
    expect(readToonflow(script)?.[0]).toMatchObject({seconds:1,text:'中景，火车驶来\n穿过隧道，音效为鸣笛'})
  })
  it('ignores ordinary scripts, but rejects malformed or oversized tables as a whole', () => {
    expect(readToonflow('镜头 1 画面描述\n|角色|风格|')).toBeUndefined()
    expect(() => readToonflow(header)).toThrow('缺少镜头')
    expect(() => readToonflow(header + '\n' + row + '\n|2|坏行|')).toThrow('七列')
    expect(() => readToonflow(header + '\n' + row.replace('3.5s','0秒'))).toThrow('时长')
    expect(() => readToonflow(header + '\n' + row.replace('3.5s','121'))).toThrow('时长')
    expect(() => readToonflow(header + ('\n' + row).repeat(51))).toThrow('50')
  })
})
