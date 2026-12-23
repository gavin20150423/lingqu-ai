import { computed, onBeforeUnmount, onMounted, reactive, ref, shallowRef, watch } from 'vue'
import { useAppStore, useAuthStore } from '@/stores'
import { getModelCenter, getCenterMetrics, type CenterMetric } from '@/api/modelCenter'
import type { ModelPlazaGroup } from '@/api/modelPlaza'
import { buildCatalog, byInput, byOutput, groupLabel, normalize, type Kind, type Offer } from './catalog'

type Sampling = 'pending' | 'empty' | 'off' | 'failed' | 'ready'
type Sample = { state: Sampling; point?: CenterMetric }
const sampleKey = (id: number, name: string) => id + ':' + name

export function useModelCenter() {
  const auth = useAuthStore()
  const app = useAppStore()
  const groups = shallowRef<ModelPlazaGroup[]>([])
  const samples = reactive(new Map<string, Sample>())
  const busy = ref(false)
  const failed = ref(false)
  const now = ref(new Date())
  const group = ref(0)
  const query = ref('')
  const kind = ref<Kind | 'all' | 'liked'>('all')
  const vendor = ref('')
  const sort = ref<'default' | 'input' | 'output' | 'name'>('default')
  const unit = ref(1e6)
  const compact = ref(false)
  const favorites = ref<string[]>([])
  const zone = computed(() => app.cachedPublicSettings?.server_timezone || app.cachedPublicSettings?.server_utc_offset || 'Asia/Shanghai')
  const items = computed(() => buildCatalog(groups.value, now.value, zone.value, group.value))
  const brands = computed(() => {
    const unique = new Map<string, string>()
    for (const item of items.value) if (!unique.has(item.brand)) unique.set(item.brand, item.id)
    return Array.from(unique, ([name, id]) => ({ name, id }))
  })
  const searched = computed(() => {
    const words = query.value.toLowerCase().trim().split(/\s+/).map(normalize)
    return items.value.flatMap(m => {
      if (vendor.value && vendor.value !== m.brand) return []
      const remaining = words.filter(word => !m.search.includes(word))
      if (!remaining.length) return [m]
      const offer = m.offers.find(o => remaining.every(word => normalize(groupLabel(o.group)).includes(word)))
      return offer ? [{ ...m, offer }] : []
    })
  })
  const counts = computed(() => {
    const c = { all: searched.value.length, liked: 0, chat: 0, image: 0, video: 0, audio: 0, other: 0 }
    for (const m of searched.value) {
      c[m.kind]++
      if (favorites.value.includes(m.id)) c.liked++
    }
    return c
  })
  const results = computed(() => {
    const rows = searched.value.filter(m => kind.value === 'all' || m.kind === kind.value ||
      (kind.value === 'liked' && favorites.value.includes(m.id)))
    if (sort.value === 'name') rows.sort((a, b) => a.title.localeCompare(b.title, 'en', { numeric: true }))
    if (sort.value === 'input') rows.sort((a, b) => byInput(a.offer, b.offer))
    if (sort.value === 'output') rows.sort((a, b) => byOutput(a.offer, b.offer))
    return rows
  })

  function clear() {
    group.value = 0
    kind.value = 'all'
    vendor.value = query.value = ''
    sort.value = 'default'
  }
  function toggle(id: string) {
    favorites.value = favorites.value.includes(id) ? favorites.value.filter(i => i !== id) : [...favorites.value, id]
  }
  function sample(offer: Offer): Sample {
    return samples.get(sampleKey(offer.group.id, offer.model.name)) || { state: 'pending' }
  }

  // Fetch only the quotes currently rendered. Share a bounded queue between grid and drawer.
  let pending: Array<{id: number; names: string[]}> = []
  let active = 0
  let controller: AbortController | undefined
  async function drain() {
    if (active >= 2 || !controller) return
    const signal = controller.signal
    active++
    try {
      while (pending.length && !signal.aborted) {
        const { id, names } = pending.shift()!
        try {
          const data = await getCenterMetrics(id, names, signal)
          if (signal.aborted) return
          if (data.group_id !== id || data.window_hours !== 24) throw new Error('Invalid metric scope')
          const lookup = new Map(data.models.map(m => [m.model, m]))
          for (const name of names) {
            const point = lookup.get(name)
            const state = !data.errors_enabled ? 'off' : point?.success_rate == null ? 'empty' : 'ready'
            samples.set(sampleKey(id, name), { state, point })
          }
        } catch {
          if (!signal.aborted) for (const name of names) samples.set(sampleKey(id, name), { state: 'failed' })
        }
      }
    } finally {
      active--
      if (pending.length) void drain()
    }
  }
  function requestSamples(offers: Offer[]) {
    const requests = new Map<number, string[]>()
    for (const { group, model } of offers) {
      const key = sampleKey(group.id, model.name)
      if (samples.has(key)) continue
      samples.set(key, { state: 'pending' })
      if (!requests.has(group.id)) requests.set(group.id, [])
      requests.get(group.id)!.push(model.name)
    }
    for (const [id, names] of requests) {
      while (names.length) pending.push({ id, names: names.splice(0, 40) })
    }
    void drain()
    void drain()
  }

  async function refresh() {
    controller?.abort()
    controller = new AbortController()
    const signal = controller.signal
    busy.value = true
    failed.value = false
    pending = []
    samples.clear()
    groups.value = []
    try {
      const data = await getModelCenter(signal)
      if (signal.aborted) return
      now.value = new Date()
      groups.value = data.groups || []
      if (!groups.value.some(g => g.id === group.value)) group.value = 0
      if (!brands.value.some(b => b.name === vendor.value)) vendor.value = ''
    } catch {
      if (!signal.aborted) failed.value = true
    } finally {
      if (!signal.aborted) busy.value = false
    }
  }

  const prefs = computed(() => 'model-center:v1:' + auth.user?.id)
  watch(() => auth.user?.id, id => {
    clear()
    favorites.value = []
    compact.value = false
    unit.value = 1e6
    if (!id) {
      controller?.abort()
      groups.value = []
      samples.clear()
      pending = []
      return
    }
    try {
      const data = JSON.parse(localStorage.getItem(prefs.value) || '{}')
      if (Array.isArray(data.favorites)) favorites.value = data.favorites.filter((v: unknown) => typeof v === 'string')
      compact.value = data.compact === true
      unit.value = data.unit === 1e3 ? 1e3 : 1e6
    } catch { /* Storage may be blocked by browser policy. */ }
    void refresh()
  }, { immediate: true })
  watch([favorites, compact, unit], () => {
    if (!auth.user?.id) return
    try { localStorage.setItem(prefs.value, JSON.stringify({ favorites: favorites.value, compact: compact.value, unit: unit.value })) }
    catch { /* The current session remains usable. */ }
  })
  watch(group, () => {
    if (!brands.value.some(b => b.name === vendor.value)) vendor.value = ''
  })
  let timer: number
  const tick = () => { if (!document.hidden) now.value = new Date() }
  onMounted(() => {
    timer = window.setInterval(tick, 15000)
    document.addEventListener('visibilitychange', tick)
  })
  onBeforeUnmount(() => {
    controller?.abort()
    pending = []
    window.clearInterval(timer)
    document.removeEventListener('visibilitychange', tick)
  })
  return { groups, busy, failed, now, zone, group, query, kind, vendor, sort, unit, compact, favorites, items,
    brands, counts, results, clear, toggle, refresh, requestSamples, sample }
}
