import { makeShot, maxShots, motions, type Shot } from '../storyboard'

// Toonflow v118workflow publishes this seven-column Markdown interchange
// format separately from its canvas JSON. Only text from the tables is used.
export const toonflowSource = 'https://github.com/dolfly/toonflow/blob/2112d7cd65374d11ce67f64790705618c261f597/packages/skills/v118workflow/references/storyboardTable.md#L26-L39'
const fields = ['序号', '画面描述', '时长', '景别', '运镜', '台词', '音效']

function cells(line: string) {
  const values: string[] = []
  let current = ''
  for (let i = line.startsWith('|') ? 1 : 0; i < line.length; i++) {
    if (line[i] === '\\' && (line[i+1] === '|' || line[i+1] === '\\')) current += line[++i]
    else if (line[i] === '|') {
      values.push(current)
      current = ''
      if (values.length > fields.length) break
    } else current += line[i]
  }
  if (current || !line.endsWith('|')) values.push(current)
  return values.map(s => s.trim().replace(/<br\s*\/?>/gi, '\n'))
}

function fail(line: number, message: string): never {
  throw Error('Toonflow 分镜表第 ' + (line+1) + ' 行' + message)
}

function parseRow(row: string[], line: number, requirements: string): Shot {
  if (row.length !== fields.length) fail(line, '应有七列，正文中的竖线需写成 \\|。')
  const [number, description, duration, scale, camera, dialogue, sound] =
    row.map(value => /^(?:-|—|无)$/.test(value) ? '' : value)
  if (!number || !description) fail(line, '缺少序号或画面描述。')
  const seconds = Number(/^约?\s*(\d+(?:\.\d+)?)\s*(?:秒|s)?$/i.exec(duration)?.[1])
  if (!Number.isFinite(seconds) || seconds <= 0 || seconds > 120) fail(line, '请填写大于 0 且不超过 120 秒的时长。')
  const motion = motions.find(value => value === camera)
  const text = [
    scale, description, motion ? '' : camera,
    dialogue && '台词「' + dialogue + '」',
    sound && '音效为' + sound,
  ].filter(Boolean).join('，')
  return makeShot(text, Math.max(1, Math.round(seconds)), motion, {
    // Long lines are retained in the prompt even when they cannot fit a subtitle.
    caption: dialogue.length <= 180 ? dialogue : undefined,
    requirements,
  })
}

/** Return undefined for ordinary Markdown and scripts. A recognized but
 * malformed table fails atomically, instead of importing headings as shots. */
export function readToonflow(script: string): Shot[] | undefined {
  if (!script.includes('画面描述') || !script.includes('|')) return
  const lines = script.split(/\r?\n/).map(s => s.trim())
  const shots: Shot[] = []
  let requirements = ''
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i]
    if (/^#{2,3}\s/.test(line)) requirements = ''
    const assets = /^引用资产名称\s*[：:](.*)$/.exec(line)
    if (assets) requirements = assets[1].trim()
    if (!line.includes('画面描述') || !line.includes('序号') || !line.includes('|')) continue
    const header = cells(line)
    if (header[0] !== fields[0] || header[1] !== fields[1]) continue
    if (header.length !== fields.length || !fields.every((f,n) => header[n] === f)) {
      fail(i, '请使用官方七列表头。')
    }
    const separator = cells(lines[i+1] || '')
    if (separator.length !== fields.length || !separator.every(s => /^:?-+:?$/.test(s))) {
      fail(i+1, '缺少七列 Markdown 表格分隔线。')
    }
    i++
    const before = shots.length
    while (i+1 < lines.length && lines[i+1].includes('|') && !lines[i+1].startsWith('#')) {
      i++
      if (shots.length === maxShots) fail(i, '超出最多 ' + maxShots + ' 个镜头的限制。')
      shots.push(parseRow(cells(lines[i]),i,requirements))
    }
    if (shots.length === before) fail(i, '缺少镜头数据。')
    requirements = ''
  }
  return shots.length ? shots : undefined
}
