export const motions = ['自由运镜', '固定镜头', '缓慢推近', '缓慢拉远', '横向平移', '环绕主体', '低机位跟拍', '航拍俯冲'] as const
export const maxShots = 50
export const maxPrompt = 12000
export const maxWorkflowSeconds = 30
export const workflowRatios=['16:9','9:16','1:1','4:3','3:4','21:9']
interface Notes {
  sourceId?:string
  caption?:string
  ratio?:string
  requirements?:string
}
export type WorkflowShot = Pick<Shot, 'text' | 'seconds'> & Notes
export interface Shot extends Notes {
  id: string
  text: string
  seconds: number
  motion: typeof motions[number]
}
function notesOf(row: Notes) {
  const notes:Notes={}
  if(typeof row.sourceId==='string'&&/^[\w.-]{1,120}$/.test(row.sourceId))notes.sourceId=row.sourceId
  if(row.caption!==undefined){
    if(typeof row.caption!=='string'||row.caption.length>180)throw Error('单个镜头的字幕最多 180 字。')
    if(row.caption)notes.caption=row.caption
  }
  if(row.ratio!==undefined){
    if(!workflowRatios.includes(row.ratio))throw Error('请检查镜头画幅。')
    notes.ratio=row.ratio
  }
  if(row.requirements!==undefined){
    if(typeof row.requirements!=='string'||row.requirements.length>500)throw Error('请检查镜头素材要求。')
    if(row.requirements)notes.requirements=row.requirements
  }
  return notes
}
export function makeShot(text: string, seconds = 5, motion: Shot['motion'] = motions[0], notes:Notes={}): Shot {
  if (typeof text !== 'string' || text.length > maxPrompt ||
      !Number.isInteger(seconds) || seconds < 1 || seconds > 120 || !motions.includes(motion)) {
    throw Error('请检查镜头内容、运镜和时长，每个镜头最多 12,000 字、120 秒。')
  }
  return { id: crypto.randomUUID(), text, seconds, motion, ...notesOf(notes) }
}

export function readShots(data: unknown): Shot[] {
  if (!Array.isArray(data) || data.length > maxShots) throw Error('仅支持最多 50 个镜头的分镜文件。')
  return data.map(row => makeShot(row?.text, row?.seconds, row?.motion, row))
}

export function scriptShots(script: string): Shot[] {
  const lines = script.split(/\r?\n/).map(line => line.replace(/^\s*(?:镜头|分镜|shot)\s*\d+\s*[：:、.]\s*/i,'').trim()).filter(Boolean)
  if (lines.length > maxShots) throw Error('每行对应一个镜头，最多支持 50 个镜头。')
  return lines.map(line => makeShot(line))
}

export function shotPrompt(shot: Shot) {
  return (shot.motion === motions[0] ? '' : shot.motion + '，') + shot.text.trim()
}

// Keep legacy storyboard files (up to 120s) readable. Only transfer valid
// workflow shots, without silently shortening old drafts or dropping a row.
export function workflowShots(rows: WorkflowShot[]): WorkflowShot[] {
  if (!Array.isArray(rows) || !rows.length || rows.length > maxShots) {
    throw Error('工作流需要 1 至 50 个镜头。')
  }
  return Array.from(rows, (row, index) => {
    const label = '镜头 ' + (index + 1)
    if (typeof row?.text !== 'string' || !row.text.trim()) throw Error(label + ' 还没有画面描述。')
    const text = row.text.trim()
    if (text.length > maxPrompt) throw Error(label + ' 的描述和运镜合计不能超过 12,000 字。')
    if (!Number.isInteger(row.seconds) || row.seconds < 1 || row.seconds > maxWorkflowSeconds) {
      throw Error(label + ' 的工作流时长需为 1 至 30 整秒。')
    }
    return { text, seconds: row.seconds, ...notesOf(row) }
  })
}
