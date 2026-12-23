import { inject, type ComputedRef, type InjectionKey } from 'vue'
import { localPreview } from '@/components/studio/preview'
import type { VideoSampleGroup } from './generator/sampleCatalog'

// A studio changes its key when switching modes. Each mounted child keeps its
// original data source, including while an async request is being cancelled.
export const videoPreviewKey: InjectionKey<ComputedRef<string>> = Symbol('video-preview')
export const useVideoPreview = () => inject(videoPreviewKey, null)?.value || ''

export function previewQuery(id: string) {
  return id ? { sample: '1', ...(id === '1' ? {} : { preview: id }) } : {}
}

export function previewSuffix(id: string) {
  return id ? '&' + new URLSearchParams(previewQuery(id)).toString() : ''
}

const channelName = (id: string) => 'lingqu:video:preview:' + id

// Only the public projection is exchanged. No storage, credentials or mock API keys.
export function shareVideoPreview(id: string, project: () => VideoSampleGroup[]) {
  if (!import.meta.env.DEV || !localPreview || !id || typeof BroadcastChannel === 'undefined') return
  const channel = new BroadcastChannel(channelName(id))
  channel.onmessage = ({ data }) => {
    if (data === 'catalog') channel.postMessage(JSON.parse(JSON.stringify(project())))
  }
  return () => channel.close()
}

export async function previewGroups(id: string): Promise<VideoSampleGroup[]> {
  if (!import.meta.env.DEV || !localPreview || !id) throw new Error('示例仅在本地提供。')
  if (id === '1') {
    const [{ createVideoAccountSamples }, { sampleVideoGroups }] = await Promise.all([
      import('@/components/account/videoAccountSamples'), import('./generator/sampleCatalog')
    ])
    const { accounts, groups, tariffs } = createVideoAccountSamples()
    return sampleVideoGroups(accounts, groups, tariffs)
  }
  return new Promise((resolve, reject) => {
    const channel = new BroadcastChannel(channelName(id))
    const timer = window.setTimeout(() => {
      channel.close()
      reject(new Error('示例已断开，请重新打开预览。'))
    }, 2500)
    channel.onmessage = ({ data }) => {
      if (!Array.isArray(data)) return
      window.clearTimeout(timer)
      channel.close()
      resolve(data)
    }
    channel.postMessage('catalog')
  })
}
