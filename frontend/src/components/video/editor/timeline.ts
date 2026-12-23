export type Clip = {
  id: string
  name: string
  blob: Blob
  image: boolean
  thumbnail: string
  length: number
  start: number
  end: number
  speed: number
  volume: number
  caption: string
  fill: boolean
  flip: boolean
  motion?: 'none' | 'zoomIn' | 'zoomOut' | 'fade'
}

export type Project = {
  title: string
  ratio: '16:9' | '9:16' | '1:1' | '4:3' | '3:4' | '21:9'
  size: 480 | 720 | 1080
  fps: 24 | 25 | 30
  background: string
  fontColor: string
  fontSize: number
  watermark: string
  corner: 'topRight' | 'topLeft' | 'bottomRight' | 'bottomLeft'
  opacity: number
  clips: Clip[]
  music: { blob: Blob; name: string; volume: number; loop: boolean } | null
}

export function newProject(): Project {
  return {
    title: '未命名影片',
    ratio: '16:9',
    size: 720,
    fps: 30,
    background: '#000000',
    fontColor: '#ffffff',
    fontSize: 5,
    clips: [],
    music: null,
    watermark: '',
    corner: 'topRight',
    opacity: 0.75
  }
}

export function dimensions(project: Project) {
  const [w, h] = project.ratio.split(':').map(Number)
  const scale = project.size / Math.min(w, h)
  return { width: Math.round((w * scale) / 2) * 2, height: Math.round((h * scale) / 2) * 2 }
}

export function duration(clip: Clip) {
  return (clip.end - clip.start) / clip.speed
}

export function arrange(clips: Clip[]) {
  let offset = 0
  return clips.map((clip, index) => {
    const start = offset
    offset += duration(clip)
    return { clip, index, start, end: offset }
  })
}

export function split(clips: Clip[], index: number, at: number, newId: string) {
  const clip = clips[index]
  if (!clip || at < 0.1 || duration(clip) - at < 0.1) return clips
  const cut = clip.start + at * clip.speed
  // A still has a duration, but no meaningful in point on the source file.
  const tail = clip.image ? { start: 0, end: clip.end - cut } : { start: cut }
  return [
    ...clips.slice(0, index),
    { ...clip, end: cut },
    { ...clip, ...tail, id: newId },
    ...clips.slice(index + 1)
  ]
}

export function reorder(clips: Clip[], source: number, target: number) {
  if (target < 0 || target >= clips.length || !clips[source] || source === target) return clips
  const result = clips.slice()
  result.splice(target, 0, ...result.splice(source, 1))
  return result
}

function pad(value: number) {
  return String(value).padStart(2, '0')
}

export function clock(seconds: number) {
  const t = Math.round(seconds * 100)
  return pad(Math.floor(t / 6000)) + ':' + pad(Math.floor(t / 100) % 60) + '.' + pad(t % 100)
}

function stamp(seconds: number) {
  const t = Math.round(seconds * 1000)
  return (
    pad(Math.floor(t / 3600000)) +
    ':' +
    pad(Math.floor(t / 60000) % 60) +
    ':' +
    pad(Math.floor(t / 1000) % 60) +
    ',' +
    String(t % 1000).padStart(3, '0')
  )
}

export function captions(clips: Clip[]) {
  return arrange(clips)
    .filter((row) => row.clip.caption.trim())
    .map(
      ({ clip, start, end }, index) =>
        index + 1 + '\n' + stamp(start) + ' --> ' + stamp(end) + '\n' + clip.caption.trim()
    )
    .join('\n\n')
}

export function fitRect(
  width: number,
  height: number,
  mediaWidth: number,
  mediaHeight: number,
  cover: boolean
) {
  const scale = (cover ? Math.max : Math.min)(width / mediaWidth, height / mediaHeight)
  const w = mediaWidth * scale,
    h = mediaHeight * scale
  return { x: (width - w) / 2, y: (height - h) / 2, w, h }
}

// Preview and WebAV use the same normalized keyframe positions.
export function motionAt(motion: Clip['motion'], fraction: number) {
  const t = Math.min(1, Math.max(0, fraction))
  const scale = motion === 'zoomIn' ? 1 + 0.2 * t : motion === 'zoomOut' ? 1.2 - 0.2 * t : 1
  const opacity = motion === 'fade' ? Math.min(1, t / 0.15, (1 - t) / 0.15) : 1
  return { scale, opacity }
}
