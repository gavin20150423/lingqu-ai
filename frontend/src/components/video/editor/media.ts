import { dimensions, type Clip, type Project } from './timeline'

// Share a pixel-identical canvas with the export path, including text fit and shadow.
export function drawWatermark(canvas: HTMLCanvasElement, project: Project) {
  const { width, height } = dimensions(project)
  canvas.width = width
  canvas.height = height
  const ctx = canvas.getContext('2d')
  if (!ctx || !project.watermark.trim()) return
  const unit = Math.min(width, height)
  const pad = Math.round(unit * 0.045)
  const right = project.corner.endsWith('Right')
  const top = project.corner.startsWith('top')
  ctx.font = '600 ' + Math.round(unit * 0.04) + 'px sans-serif'
  ctx.textAlign = right ? 'right' : 'left'
  ctx.textBaseline = top ? 'top' : 'bottom'
  ctx.fillStyle = '#ffffff'
  ctx.globalAlpha = project.opacity
  ctx.shadowBlur = unit * 0.008
  ctx.shadowColor = '#000a'
  ctx.fillText(project.watermark.trim(), right ? width - pad : pad, top ? pad : height - pad, width * 0.6)
}

function loadMedia(element: HTMLMediaElement, src: string, event: 'loadeddata' | 'loadedmetadata') {
  return new Promise<void>((resolve, reject) => {
    const stop = () => {
      clearTimeout(timer)
      element.removeEventListener(event, done)
      element.removeEventListener('error', failed)
    }
    const done = () => {
      stop()
      resolve()
    }
    const failed = () => {
      stop()
      reject(Error('浏览器无法读取素材，请检查音视频编码。'))
    }
    const timer = window.setTimeout(failed, 20000)
    element.addEventListener(event, done)
    element.addEventListener('error', failed)
    element.preload = 'auto'
    element.src = src
  })
}

export async function validateMusic(blob: Blob) {
  const url = URL.createObjectURL(blob)
  const audio = new Audio()
  try {
    await loadMedia(audio, url, 'loadedmetadata')
    if (!Number.isFinite(audio.duration) || audio.duration <= 0) throw Error('请选择有效的音乐文件。')
  } finally {
    audio.removeAttribute('src')
    audio.load()
    URL.revokeObjectURL(url)
  }
}

function thumbnail(source: CanvasImageSource, w: number, h: number) {
  const canvas = document.createElement('canvas')
  canvas.width = 240
  canvas.height = 135
  const ctx = canvas.getContext('2d')
  const scale = Math.max(canvas.width / w, canvas.height / h)
  ctx?.drawImage(
    source,
    (canvas.width - w * scale) / 2,
    (canvas.height - h * scale) / 2,
    w * scale,
    h * scale
  )
  return canvas.toDataURL('image/jpeg', 0.76)
}

export async function readMedia(blob: Blob, name: string): Promise<Clip> {
  const clip = {
    blob,
    name,
    id: crypto.randomUUID(),
    start: 0,
    speed: 1,
    volume: 1,
    caption: '',
    fill: false,
    flip: false
  }
  if (/^image\/(png|jpeg|webp)$/i.test(blob.type)) {
    const bitmap = await createImageBitmap(blob)
    try {
      return {
        ...clip,
        image: true,
        length: 30,
        end: 4,
        thumbnail: thumbnail(bitmap, bitmap.width, bitmap.height)
      }
    } finally {
      bitmap.close()
    }
  }
  const head = new Uint8Array(await blob.slice(0, 12).arrayBuffer())
  if (String.fromCharCode(...head.slice(4, 8)) !== 'ftyp')
    throw Error('请导入 MP4 视频或 PNG、JPEG、WebP 图片。')
  const url = URL.createObjectURL(blob)
  const video = document.createElement('video')
  video.muted = true
  video.playsInline = true
  try {
    await loadMedia(video, url, 'loadeddata')
    const length = video.duration
    if (!video.videoWidth || !video.videoHeight || !Number.isFinite(length) || length < 0.1) {
      throw Error('无法读取视频长度或画面，请使用可播放的 MP4 文件。')
    }
    return {
      ...clip,
      image: false,
      length,
      end: length,
      thumbnail: thumbnail(video, video.videoWidth, video.videoHeight)
    }
  } finally {
    video.removeAttribute('src')
    video.load()
    URL.revokeObjectURL(url)
  }
}

async function draft(owner: number, value?: Project | null): Promise<Project | undefined> {
  if (!owner) throw Error('请先登录')
  const db = await new Promise<IDBDatabase>((resolve, reject) => {
    const req = indexedDB.open('lingqu-video-editor', 1)
    req.onupgradeneeded = () => req.result.createObjectStore('drafts')
    req.onsuccess = () => resolve(req.result)
    req.onerror = () => reject(req.error)
  })
  try {
    return await new Promise<Project | undefined>((resolve, reject) => {
      const tx = db.transaction('drafts', value === undefined ? 'readonly' : 'readwrite')
      const store = tx.objectStore('drafts')
      const read = value === undefined ? store.get(owner) : null
      if (value === null) store.delete(owner)
      else if (value !== undefined) store.put(value, owner)
      tx.oncomplete = () => resolve(read?.result)
      tx.onabort = () => reject(tx.error)
    })
  } finally {
    db.close()
  }
}

export const readDraft = (owner: number) => draft(owner)
export const saveDraft = (owner: number, project: Project) => draft(owner, project)
export const deleteDraft = (owner: number) => draft(owner, null)
