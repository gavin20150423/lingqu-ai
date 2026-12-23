import { shallowReactive } from 'vue'
import type { ApiKey } from '@/types'
import { isWorkshopKey } from '@/utils/creationAccess'
import { imageCapability, imageDimensions, type ImageCapability } from '@/utils/imageCapabilities'
import { readModels } from './studioChat'

// Only messages authored here are suitable for display in the image editor.
class ArtworkError extends Error {}

export interface Artwork {
  id: string
  owner: number
  created: number
  prompt: string
  size: string
  model: string
  quality: string
  blob: Blob
}

export interface ImageRequest {
  prompt: string
  model: string
  quality: string
  size: string
  reference?: Blob
  references?: Blob[]
  platform?: string
  mask?: Blob
}

export async function listImageModels(key: ApiKey, signal: AbortSignal): Promise<string[]> {
  if (!isWorkshopKey(key) || !key.key) return []
  const platform = key.group?.platform
  if (platform !== 'gemini') {
    return (await readModels(key.key, signal)).map(m => m.id).filter(id => imageCapability(id, platform))
  }

  const ids = new Set<string>()
  const seen = new Set<string>()
  let page = ''
  do {
    seen.add(page)
    const response = await fetch('/v1beta/models' + (page ? '?pageToken=' + encodeURIComponent(page) : ''), {
      headers: { Authorization: 'Bearer ' + key.key }, signal, redirect: 'error', cache: 'no-store'
    })
    if (!response.ok) throw new ArtworkError('无法读取该分组的模型列表，请稍后重试。')
    const data = await response.json()
    if (!Array.isArray(data?.models)) throw new ArtworkError('模型列表格式异常。')
    for (const model of data.models) {
      if (typeof model?.name !== 'string') continue
      if (Array.isArray(model.supportedGenerationMethods) && !model.supportedGenerationMethods.includes('generateContent')) continue
      const id = model.name.replace(/^models\//, '')
      if (imageCapability(id, platform)) ids.add(id)
    }
    page = typeof data.nextPageToken === 'string' ? data.nextPageToken : ''
  } while (page && !seen.has(page) && seen.size < 10)
  return [...ids]
}

let database: Promise<IDBDatabase> | undefined
async function store(mode: IDBTransactionMode) {
  const db = await (database ??= new Promise<IDBDatabase>((resolve, reject) => {
    const request = indexedDB.open('lingqu-workshop', 1)
    request.onupgradeneeded = () => {
      request.result.createObjectStore('artworks', { keyPath: 'id' }).createIndex('owner', 'owner')
    }
    request.onsuccess = () => resolve(request.result)
    request.onerror = () => reject(request.error)
  }))
  return db.transaction('artworks', mode).objectStore('artworks')
}

export async function gallery(owner: number): Promise<Artwork[]> {
  const db = await store('readonly')
  return new Promise((resolve, reject) => {
    const query = db.index('owner').getAll(owner)
    query.onsuccess = () => resolve(query.result.sort((a,b) => b.created - a.created))
    query.onerror = () => reject(query.error)
  })
}

async function write(art: Artwork, remove = false) {
  const db = await store('readwrite')
  return new Promise<void>((resolve, reject) => {
    db.transaction.oncomplete = () => resolve()
    db.transaction.onabort = () => reject(db.transaction.error)
    if (remove) db.delete(art.id)
    else db.put(art)
  })
}

export function removeArtwork(art: Artwork) {
  return write(art, true)
}

function validateImages(input: ImageRequest, cap: ImageCapability) {
  if (!input.prompt.trim()) throw new ArtworkError('请先输入画面描述。')
  if (!Object.prototype.hasOwnProperty.call(cap.sizes, input.size)) throw new ArtworkError('当前模型不支持这个画幅。')
  if (cap.defaultQuality ? !Object.prototype.hasOwnProperty.call(cap.qualities, input.quality) : input.quality !== '') {
    throw new ArtworkError('当前模型不支持这个' + cap.qualityLabel + '。')
  }
  if (input.reference && input.references?.length) throw new ArtworkError('请勿重复添加首张参考图。')
  const refs = input.reference ? [input.reference] : input.references ?? []
  if (refs.length > cap.maxReferences) throw new ArtworkError('当前模型最多支持 ' + cap.maxReferences + ' 张参考图。')
  if (!refs.length && cap.requiresReference) throw new ArtworkError('当前模型需要提供参考图。')
  if (input.mask && (!cap.mask || !refs.length || !input.mask.size || input.mask.type !== 'image/png')) {
    throw new ArtworkError('当前模型或图片不支持此蒙版。')
  }
  const maxMB = cap.family === 'Qwen' || cap.family === 'Seedream' ? 10 : 15
  for (const ref of refs) {
    if (!ref.size || !['image/png', 'image/jpeg', 'image/webp'].includes(ref.type)) throw new ArtworkError('请使用 PNG、JPEG 或 WebP 图片。')
    if (ref.size > maxMB * 1024 * 1024) throw new ArtworkError('单张参考图不能超过 ' + maxMB + ' MB。')
  }
  return refs
}

function toDataUrl(blob: Blob) {
  return new Promise<string>((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(String(reader.result))
    reader.onerror = () => reject(new ArtworkError('无法读取参考图，请重新添加。'))
    reader.readAsDataURL(blob)
  })
}

async function prepareImageRequest(input: ImageRequest, cap: ImageCapability, refs: Blob[]) {
  const { model, prompt, size, quality, mask } = input
  const generations = '/v1/images/generations'
  const endpoint = refs.length ? '/v1/images/edits' : generations
  if (cap.family === 'GPT' || (cap.family === 'Gemini' && input.platform !== 'gemini')) {
    const params = {
      model, prompt, n: 1, size: imageDimensions(cap, size, quality),
      ...(cap.family === 'GPT' ? { quality } : { response_format: 'b64_json' })
    }
    if (!refs.length) return { endpoint, body: JSON.stringify(params) }
    const body = new FormData()
    for (const [name, value] of Object.entries(params)) body.set(name, String(value))
    refs.forEach((blob, i) => {
      const name = refs.length === 1 ? 'reference' : 'reference-' + (i + 1)
      body.append(refs.length === 1 ? 'image' : 'image[]', blob, name + '.' + blob.type.split('/')[1])
    })
    if (mask) body.set('mask', mask, 'mask.png')
    return { endpoint, body }
  }

  const urls = await Promise.all(refs.map(toDataUrl))
  if (cap.family === 'Gemini') {
    const images = urls.map((url, i) => ({ inlineData: { mimeType: refs[i].type, data: url.slice(url.indexOf(',') + 1) } }))
    return {
      endpoint: '/v1beta/models/' + encodeURIComponent(model) + ':generateContent',
      body: JSON.stringify({
        contents: [{ role: 'user', parts: [{ text: prompt }, ...images] }],
        generationConfig: {
          responseModalities: ['TEXT', 'IMAGE'],
          imageConfig: { aspectRatio: size, imageSize: quality || undefined }
        }
      })
    }
  }
  if (cap.family === 'Grok') {
    const images = urls.map(url => ({ type: 'image_url', url }))
    return {
      endpoint,
      body: JSON.stringify({
        model, prompt, n: 1, aspect_ratio: size, resolution: quality, response_format: 'b64_json',
        ...(images.length > 1 ? { images } : { image: images[0] })
      })
    }
  }
  // Seedream and Qwen use the generations endpoint even with reference images.
  return {
    endpoint: generations,
    body: JSON.stringify({
      model, prompt, size: imageDimensions(cap, size, quality), response_format: 'b64_json',
      image: urls.length > 1 ? urls : urls[0]
    })
  }
}

interface GeminiCandidate {
  content?: { parts?: { thought?: boolean; inlineData?: { data?: string }; inline_data?: { data?: string } }[] }
}

function nativeGeminiImage(candidates?: GeminiCandidate[]) {
  for (const candidate of candidates ?? []) {
    for (const part of candidate.content?.parts ?? []) {
      const data = part.inlineData?.data ?? part.inline_data?.data
      if (data && !part.thought) return { b64_json: data }
    }
  }
}

export async function renderImage(key: string, request: ImageRequest) {
  const cap = imageCapability(request.model, request.platform)
  if (!cap) throw new ArtworkError('当前分组不支持所选生图模型。')
  const { endpoint, body } = await prepareImageRequest(request, cap, validateImages(request, cap))
  const headers = new Headers({ Authorization: 'Bearer ' + key })
  if (typeof body === 'string') headers.set('Content-Type', 'application/json')
  const response = await fetch(endpoint, {
    method: 'POST', headers, body, redirect: 'error', cache: 'no-store'
  })
  if (!response.ok) {
    const errors: Record<number,string> = {
      400: '请检查提示词、图片和尺寸是否符合模型要求。', 401: '密钥已失效，请重新连接。',
      402: '账户余额或额度不足。', 403: '暂时无法使用此模型，请检查图像创作权限。',
      413: '图片过大，请压缩后重试。', 429: '生成请求较多，请稍后再试。',
      503: '当前模型暂不可用，请切换模型。'
    }
    throw new ArtworkError(errors[response.status] || '生图请求未完成，状态码 ' + response.status)
  }
  const result = await response.json()
  const image = request.platform === 'gemini' ? nativeGeminiImage(result.candidates) : result.data?.[0]
  let blob: Blob
  if (typeof image?.b64_json === 'string' && image.b64_json) {
    const bytes = Uint8Array.from(atob(image.b64_json), ch => ch.charCodeAt(0))
    const type = bytes[0] === 255 ? 'image/jpeg' : bytes[0] === 82 ? 'image/webp' : 'image/png'
    blob = new Blob([bytes], { type })
  } else if (typeof image?.url === 'string' && /^https:\/\//.test(image.url)) {
    const file = await fetch(image.url, { credentials: 'omit', referrerPolicy: 'no-referrer', redirect: 'error' })
    if (!file.ok) throw new ArtworkError('原图下载失败，请在使用记录中检查生成结果。')
    blob = await file.blob()
  } else throw new ArtworkError('未收到生成的图片，请先核对使用记录。')
  const decoded = await createImageBitmap(blob)
  decoded.close()
  return blob
}

// Keep a submitted request alive when navigating between studio pages.
// Never retry a chargeable submission automatically.
interface Job {
  started: number
  pending?: Pick<ImageRequest, 'model' | 'quality' | 'size' | 'prompt'> & { keyId?: number; editing: boolean }
  art?: Artwork
  error?: string
  unsaved?: boolean
}
export const imageJobs = shallowReactive(new Map<number, Job>())

export async function generateArtwork(owner: number, key: string, input: ImageRequest, keyId?: number) {
  if (imageJobs.get(owner)?.started) return
  const { model, quality, size, prompt } = input
  imageJobs.set(owner, {
    started: Date.now(),
    pending: { model, quality, size, prompt, keyId, editing: !!(input.reference || input.references?.length) }
  })
  try {
    const blob = await renderImage(key, input)
    const art: Artwork = { id: crypto.randomUUID(), owner, created: Date.now(), prompt, size, model, quality, blob }
    try {
      await write(art)
      imageJobs.set(owner, { started: 0, art })
    } catch {
      imageJobs.set(owner, { started: 0, art, unsaved: true })
    }
  } catch (error) {
    imageJobs.set(owner, { started: 0, error: error instanceof ArtworkError
      ? error.message : '连接中断，请先核对使用记录，避免重复计费。' })
  }
}
