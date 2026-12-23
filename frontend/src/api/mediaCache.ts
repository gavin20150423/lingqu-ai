import { effectScope, watch } from 'vue'
import { useAuthStore } from '@/stores/auth'

// Memory only. A video job and its imported copy share the same immutable content.
const maxBytes = 256 * 1024 * 1024
const retained = new Map<string, Blob>()
interface Transfer { controller: AbortController; promise: Promise<Blob>; readers: number }
const transfers = new Map<string, Transfer>()
let bytes = 0
let account: ReturnType<typeof useAuthStore> | undefined
let scope: ReturnType<typeof effectScope> | undefined

function cancelled() {
  return new DOMException('已取消读取素材', 'AbortError')
}

export function forgetMedia(key: string) {
  bytes -= retained.get(key)?.size || 0
  retained.delete(key)
  transfers.get(key)?.controller.abort()
  transfers.delete(key)
}

function clear() {
  retained.clear()
  bytes = 0
  transfers.forEach(item => item.controller.abort())
  transfers.clear()
}

export function mediaOwner() {
  const auth = useAuthStore()
  if (account !== auth) {
    clear()
    scope?.stop()
    account = auth
    scope = effectScope(true)
    scope.run(() => watch(() => auth.user?.id, clear, { flush: 'sync' }))
    window.addEventListener('storage', onStorage)
  }
  const id = auth.user?.id
  if (!id) throw cancelled()
  // Another tab can switch the bearer token before this tab updates its store.
  const persisted = localStorage.getItem('auth_user')
  if (persisted && JSON.parse(persisted)?.id !== id) {
    clear()
    throw cancelled()
  }
  return id
}

function onStorage(event: StorageEvent) {
  if (event.key !== 'auth_user' && event.key !== null) return
  try {
    if (JSON.parse(event.newValue || 'null')?.id !== account?.user?.id) clear()
  } catch {
    clear()
  }
}

export function rememberMedia(key: string, value: Blob) {
  if (!value.size || value.size > maxBytes) return
  bytes -= retained.get(key)?.size || 0
  retained.delete(key)
  retained.set(key, value)
  bytes += value.size
  while (bytes > maxBytes) {
    const first = retained.keys().next().value
    if (first === undefined) break
    forgetMedia(first)
  }
}

export function peekMedia(key: string) {
  mediaOwner()
  return retained.get(key)
}

// Deduplicate simultaneous previews, references and downloads. One reader closing
// a modal must not cancel the request while another reader still needs it.
export async function cachedMediaBlob(
  key: string,
  load: (signal: AbortSignal) => Promise<Blob>,
  signal?: AbortSignal,
): Promise<Blob> {
  if (signal?.aborted) throw cancelled()
  const owner = mediaOwner()
  const hit = retained.get(key)
  if (hit) {
    rememberMedia(key, hit)
    return hit
  }
  let transfer = transfers.get(key)
  if (!transfer) {
    const controller = new AbortController()
    const promise = load(controller.signal).then(blob => {
      if (controller.signal.aborted || owner !== mediaOwner()) throw cancelled()
      rememberMedia(key, blob)
      return blob
    }).finally(() => {
      if (transfers.get(key)?.controller === controller) transfers.delete(key)
    })
    transfer = { controller, promise, readers: 0 }
    transfers.set(key, transfer)
  }
  const task = transfer
  task.readers++
  return new Promise<Blob>((resolve, reject) => {
    const abort = () => reject(cancelled())
    signal?.addEventListener('abort', abort, { once: true })
    task.promise.then(resolve, reject)
    task.promise.then(cleanup, cleanup)
    function cleanup() {
      signal?.removeEventListener('abort', abort)
    }
  }).finally(() => {
    if (--task.readers === 0 && transfers.get(key) === task) forgetMedia(key)
  })
}
