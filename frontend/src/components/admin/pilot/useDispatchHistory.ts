import { computed, onScopeDispose, shallowReactive, watch, type Ref } from 'vue'
import { pilotGet } from './api'
import type { Channel, Dashboard, Timeline } from './DispatchData'

interface HistoryPage {
  rows: Map<string, Timeline>
  expires: number
}

// One read per visible group, even if the group has a full page of accounts.
export function useDispatchHistory(
  dashboard: Ref<Dashboard | undefined>, visible: Ref<Channel[]>, preview: Ref<boolean>
) {
  const pages = shallowReactive(new Map<string, HistoryPage>())
  const groups = computed(() => new Set(visible.value.map(row => row.group.id)))
  const pending = new Map<string, symbol>()
  const queued = new Set<string>()
  let active = 0
  let closed = false
  function timeline(row: Channel): Timeline | undefined {
    const page = pages.get(row.group.id)
    if (!page) return
    return page.rows.get(row.id) ?? { accountId: row.id, loaded: false }
  }
  async function read(id: string) {
    const token = Symbol()
    pending.set(id, token)
    active++
    let data: Timeline[] = []
    try {
      if (import.meta.env.DEV && preview.value) {
        const { previewTimeline } = await import('./DispatchPreview')
        data = dashboard.value?.channels?.filter(row => row.group.id === id).map(previewTimeline) ?? []
      } else {
        const result = await pilotGet<{channels: Timeline[]}>('dashboard/groups/' + encodeURIComponent(id) + '/timelines')
        if (Array.isArray(result?.channels)) data = result.channels
      }
    } catch { /* Missing rows are retryable, never a successful empty sample. */ }
    finally {
      active--
      if (pending.get(id) === token) {
        pending.delete(id)
        const rows = new Map(data.map(row => [row.accountId, row]))
        const complete = visible.value.filter(row => row.group.id === id).every(row => rows.has(row.id) && rows.get(row.id)?.loaded !== false)
        pages.set(id, { rows, expires: complete ? Date.now() + 30000 : 0 })
      }
      drain()
    }
  }
  function drain() {
    for (const id of queued) {
      if (closed || active >= 2) break
      queued.delete(id)
      if (groups.value.has(id) && !pending.has(id)) void read(id)
    }
  }
  function retry(id: string) {
    if (pending.has(id)) return
    pages.delete(id)
    queued.add(id)
    drain()
  }
  watch([dashboard, groups], ([current, ids], [previous]) => {
    queued.clear()
    if (previous !== current) {
      pages.clear()
      pending.clear()
    }
    for (const id of pending.keys()) if (!ids.has(id)) pending.delete(id)
    for (const id of ids) {
      if (pending.has(id) || (pages.get(id)?.expires ?? 0) > Date.now()) continue
      pages.delete(id)
      queued.add(id)
    }
    drain()
  }, { immediate: true })
  onScopeDispose(() => {
    closed = true
    pending.clear()
    queued.clear()
  })
  return { timeline, retry }
}
