import { computed, ref, shallowReactive } from 'vue'
import type { MediaAsset, MediaPurpose } from './mediaLibrary'

export interface MediaAccessQuote {
  access_id: string
  purpose: MediaPurpose
  size_bytes: number
  free_bytes: number
  traffic_bytes: number
  paid_bytes: number
  remaining_bytes: number
  cost: number
  expires_at: string
  confirmed: boolean
  direct?: boolean
}

interface Confirmation {
  fileName: string
  action: string
  quote: MediaAccessQuote
  renewed: boolean
  settle: (confirmed: boolean) => void
}

// Only one native dialog can have focus. Distinct files may be requested together.
const queue = shallowReactive<Confirmation[]>([])
export const pendingMediaAccess = computed<Confirmation | undefined>(() => queue[0])
export const mediaUsageRevision = ref(0)

export function confirmMediaAccess(asset: MediaAsset, quote: MediaAccessQuote, signal: AbortSignal, renewed: boolean) {
  return new Promise<void>((resolve, reject) => {
    const cancel = () => prompt.settle(false)
    const prompt: Confirmation = {
      fileName: asset.name,
      action: quote.purpose === 'download' ? '下载' : quote.purpose === 'reference' ? '引用' : asset.kind === 'image' ? '查看' : '播放',
      quote,
      renewed,
      settle(confirmed) {
        const index = queue.indexOf(prompt)
        if (index === -1) return
        queue.splice(index, 1)
        signal.removeEventListener('abort', cancel)
        window.removeEventListener('offline', cancel)
        if (confirmed && !signal.aborted) resolve()
        else reject(new DOMException('已取消读取素材', 'AbortError'))
      },
    }
    queue.push(prompt)
    signal.addEventListener('abort', cancel, { once: true })
    window.addEventListener('offline', cancel, { once: true })
    if (signal.aborted) cancel()
  })
}

export function mediaAccessError(error: unknown) {
  const e = error as { status?: number; name?: string; code?: string } | undefined
  if (e?.name === 'AbortError' || e?.code === 'ERR_CANCELED') return ''
  if (e?.status === 402) return '可用流量不足，请检查本月剩余额度、超额付费上限和账户余额。'
  if (e?.status === 409) return '本次流量额度或费用已变化，请重新操作并确认。'
  if (e?.code === 'MEDIA_DIRECT_READ_FAILED') return '未能读取完整文件。如果已扣量，请在首次确认后 5 分钟内重试相同操作，不会重复扣量。'
  if (e?.status === 429) return '已触发素材访问保护，请稍后重试或联系管理员。'
  if (e?.status === 403 || e?.status === 404) return '素材已删除或当前账号无权读取。'
  return '素材读取失败，请检查网络或稍后重试。'
}
