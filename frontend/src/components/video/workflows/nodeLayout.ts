export interface MapNode {
  id: string
  inputs: string[]
  title: string
  label?: string
  detail?: string
  image?: string
  kind?: 'shot' | 'start' | 'end' | 'source'
}

export type Point = { x: number; y: number }
export type Bounds = Point & { width: number; height: number }
export const card = { width: 206, height: 88 }
const dx = card.width + 92
const dy = card.height + 24

// Longest-path layering keeps the input and output columns centered around
// parallel shots. Imported graphs may list consumers before their sources.
export function layoutNodes(nodes: Pick<MapNode, 'id' | 'inputs'>[]) {
  const entries = new Map(nodes.map(node => [node.id, {
    id: node.id, level: 0, remaining: 0, incoming: [] as string[], outgoing: [] as string[]
  }]))
  const links: { from: string; to: string }[] = []
  for (const node of nodes) {
    const target = entries.get(node.id)!
    for (const from of new Set(node.inputs)) {
      const source = entries.get(from)
      if (!source || from === node.id) continue
      source.outgoing.push(node.id)
      target.incoming.push(from)
      target.remaining++
      links.push({ from, to: node.id })
    }
  }

  const pending = new Set(entries.values())
  const queue = [...pending].filter(entry => !entry.remaining)
  const columns: string[][] = []
  const isolated: string[] = []
  for (let i = 0; pending.size; i++) {
    // A feedback edge in an imported workflow must not block the other nodes.
    if (i === queue.length) queue.push(pending.values().next().value!)
    const current = queue[i]
    pending.delete(current)
    if (!current.incoming.length && !current.outgoing.length) {
      isolated.push(current.id)
      continue
    }
    const column = columns[current.level] ??= []
    column.push(current.id)
    for (const id of current.outgoing) {
      const next = entries.get(id)!
      if (!pending.has(next)) continue
      next.level = Math.max(next.level, current.level + 1)
      next.remaining--
      if (!next.remaining) queue.push(next)
    }
  }

  // Keep the authored order of siblings. Sort inputs of later columns by
  // upstream position to remove avoidable crossings in multi-branch graphs.
  const depth = Math.max(0, ...columns.map(column => column.length))
  const points = new Map<string, Point>()
  for (const [level, column] of columns.entries()) {
    const mean = new Map<string, number>()
    for (const id of column) {
      const ys = entries.get(id)!.incoming.flatMap(input => {
        const point = points.get(input)
        return point ? [point.y] : []
      })
      mean.set(id, ys.length ? ys.reduce((a,b) => a + b, 0) / ys.length : 0)
    }
    column.sort((a,b) => mean.get(a)! - mean.get(b)!)
    column.forEach((id, row) => points.set(id, { x: level * dx, y: (row + (depth - column.length) / 2) * dy }))
  }
  const width = Math.min(4, Math.ceil(Math.sqrt(isolated.length)))
  isolated.forEach((id,i) => points.set(id, { x: (i % width) * dx, y: (depth + Math.floor(i / width)) * dy }))
  return { links, points, entries }
}

export function boundsOf(points: Map<string, Point>): Bounds {
  if (!points.size) return { x: 0, y: 0, ...card }
  let x = Infinity, y = Infinity, right = -Infinity, bottom = -Infinity
  for (const point of points.values()) {
    x = Math.min(point.x, x)
    y = Math.min(point.y, y)
    right = Math.max(point.x + card.width, right)
    bottom = Math.max(point.y + card.height, bottom)
  }
  return { x, y, width: right - x, height: bottom - y }
}

export function connector(a: Point, b: Point): string {
  const x = a.x + card.width
  const y = a.y + card.height / 2
  const endY = b.y + card.height / 2
  const reach = Math.max(42, Math.min(240, (b.x - x) * 0.52))
  if (b.x >= x + 10) return `M${x},${y} C${x+reach},${y} ${b.x-reach},${endY} ${b.x},${endY}`
  const mid = Math.abs(y - endY) > card.height + 20 ? (y + endY) / 2 : Math.min(a.y,b.y) - 17
  return `M${x},${y} C${x+reach},${y} ${x+reach},${mid} ${x},${mid} H${b.x} C${b.x-reach},${mid} ${b.x-reach},${endY} ${b.x},${endY}`
}
