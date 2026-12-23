import type { MediaAsset } from './mediaLibrary'

export interface MediaTicket {
  url: string
  if_match: string
}

const publicTOS = /^[a-z0-9][a-z0-9-]{1,61}[a-z0-9]\.tos-s3-[a-z]{2}-[a-z0-9]+(?:-[a-z0-9]+)*\.volces\.com$/
const etag = /^"[A-Za-z0-9._+-]{1,128}"$/

// The URL and conditional header are deliberately scoped to this request. Do not
// use the site API client, persist the ticket, or propagate network errors with URLs.
export async function readDirectMedia(ticket: MediaTicket, asset: MediaAsset, owner: number, signal: AbortSignal) {
  const transfer = new AbortController()
  const abort = () => transfer.abort()
  signal.addEventListener('abort', abort, { once: true })
  const timeout = setTimeout(abort, 20 * 60 * 1000)
  try {
    if (signal.aborted) throw new Error()
    const url = new URL(ticket.url)
    const params = url.searchParams
    if (url.protocol !== 'https:' || url.username || url.password || url.port || url.hash ||
        !publicTOS.test(url.hostname) || url.pathname !== `/media/u${owner}/${asset.id}` ||
        !etag.test(ticket.if_match) || params.get('X-Amz-SignedHeaders') !== 'host;if-match' ||
        !params.get('X-Amz-Signature')) throw new Error()
    const response = await fetch(url.href, {
      method: 'GET', mode: 'cors', credentials: 'omit', referrerPolicy: 'origin',
      redirect: 'error', cache: 'no-store', headers: { 'If-Match': ticket.if_match }, signal: transfer.signal,
    })
    if (response.status !== 200 || response.redirected) throw new Error()
    const blob = await response.blob()
    if (blob.size !== asset.size_bytes || /^(text\/|application\/json)/i.test(blob.type)) throw new Error()
    return blob.type === asset.mime ? blob : blob.slice(0, blob.size, asset.mime)
  } catch {
    if (signal.aborted) throw new DOMException('已取消读取素材', 'AbortError')
    throw Object.assign(new Error('未能读取完整文件'), { code: 'MEDIA_DIRECT_READ_FAILED' })
  } finally {
    clearTimeout(timeout)
    signal.removeEventListener('abort', abort)
  }
}
