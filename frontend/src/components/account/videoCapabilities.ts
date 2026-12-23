import type { UpstreamModelSpec } from '@/api/admin/accounts'
import type { XiaoVideoModelMapping, XiaoVideoPricingRule } from './xiaoVideoPricing'

const capabilityFlags = [
  'supports_audio',
  'supports_guidances',
  'supports_start_frame',
  'requires_start_frame',
  'supports_end_frame'
] as const

export type VideoCapabilities = Pick<
  UpstreamModelSpec,
  (typeof capabilityFlags)[number] | 'durations' | 'aspect_ratios' | 'default_aspect_ratio' | 'max_references'
>

function isRecord(value: unknown): value is Record<string, unknown> {
  return !!value && typeof value === 'object' && !Array.isArray(value)
}

// These saved fields are read by the Go fallback catalog even though the
// admin pricing preview does not include them in UpstreamModelSpec.
const storedMetadata = ['display_name', 'generation_modes', 'qualities', 'default_quality', 'supports_watermark', 'resolutions']

// Each resolution may carry part of the same model's metadata. Keep pricing
// and the default billable duration out of the list of supported inputs.
function collectCapabilities(rows: (UpstreamModelSpec | Record<string, unknown>)[]): VideoCapabilities {
  const result: VideoCapabilities = {}
  const durations = new Set<number>()
  const ratios = new Set<string>()
  for (const row of rows) {
    if (Array.isArray(row.durations)) {
      for (const seconds of row.durations) {
        if (Number.isInteger(seconds) && seconds > 0 && seconds <= 3600) durations.add(seconds)
      }
    }
    if (Array.isArray(row.aspect_ratios)) {
      for (const ratio of row.aspect_ratios) {
        if (typeof ratio === 'string' && ratio.trim()) ratios.add(ratio.trim())
      }
    }
    if (typeof row.default_aspect_ratio === 'string' && row.default_aspect_ratio.trim()) {
      result.default_aspect_ratio = row.default_aspect_ratio.trim()
    }
    for (const key of capabilityFlags) {
      const value = row[key]
      if (typeof value === 'boolean') result[key] = value
    }
    if (isRecord(row.max_references)) {
      for (const key of ['image', 'video', 'audio']) {
        const limit = row.max_references[key]
        if (typeof limit === 'number' && Number.isSafeInteger(limit) && limit >= 0) {
          result.max_references ??= {}
          result.max_references[key] = limit
        }
      }
    }
  }
  if (durations.size) result.durations = [...durations].sort((a, b) => a - b)
  if (ratios.size) result.aspect_ratios = [...ratios]
  return result
}

// Match resolveVideoUpstreamModel in xiao_video.go for legacy bare mappings.
// An explicit channel must never pick up a sibling channel's limits.
function resolveUpstreamId(ids: string[], model: string): string {
  if (model.includes(':')) return model
  let preferred: string | undefined
  for (const id of ids) {
    if (id.slice(id.indexOf(':') + 1).trim() !== model) continue
    if (id.startsWith('47:')) return id
    if (!preferred || id < preferred) preferred = id
  }
  return preferred ?? model
}

export function getVideoCapabilities(
  map: Record<string, VideoCapabilities>,
  publicId: string,
  upstreamId: string
): VideoCapabilities | undefined {
  const model = upstreamId.trim() || publicId.trim()
  const id = model.includes(':') ? model : resolveUpstreamId(Object.keys(map), model)
  if (Object.prototype.hasOwnProperty.call(map, id)) return map[id]
  if (Object.prototype.hasOwnProperty.call(map, publicId.trim())) return map[publicId.trim()]
}

export function buildVideoCapabilities(
  previous: unknown,
  specs: UpstreamModelSpec[],
  mappings: XiaoVideoModelMapping[],
  pricing: XiaoVideoPricingRule[]
): Record<string, VideoCapabilities> {
  const configured = new Map<string, string>()
  for (const { from, to } of mappings) {
    if (from.trim() && to.trim()) configured.set(from.trim(), to.trim())
  }
  // Unmapped pricing rows address the upstream model directly. A wildcard
  // already selects its target and must not also import the public alias.
  const prefixes = [...configured.keys()].filter(key => key.endsWith('*')).map(key => key.slice(0, -1))
  for (const rule of pricing) {
    const id = rule.model.trim()
    if (id && !configured.has(id) && !prefixes.some(prefix => id.startsWith(prefix))) configured.set(id, id)
  }

  const saved = new Map<string, VideoCapabilities>()
  if (isRecord(previous)) {
    for (const [key, value] of Object.entries(previous)) {
      if (!key.trim() || !isRecord(value)) continue
      const metadata = Object.fromEntries(Object.entries(value).filter(([name]) => storedMetadata.includes(name)))
      saved.set(key.trim(), { ...metadata, ...collectCapabilities([value]) })
    }
  }
  const catalog = new Map<string, UpstreamModelSpec[]>()
  for (const spec of specs) {
    const id = spec.id.trim()
    if (!id) continue
    const rows = catalog.get(id) ?? []
    rows.push(spec)
    catalog.set(id, rows)
  }
  const savedIds = [...saved.keys()]
  const catalogIds = [...catalog.keys()]
  const result = new Map<string, VideoCapabilities>()
  for (const [publicId, target] of configured) {
    // A catalog refresh must not silently switch an existing bare mapping
    // to a newly listed channel with the same model suffix.
    const savedId = resolveUpstreamId(savedIds, target)
    const id = savedId.includes(':') ? savedId : resolveUpstreamId(catalogIds, target)
    if (result.has(id)) continue
    const stored = saved.get(id) ?? saved.get(target) ?? saved.get(publicId)
    const current = collectCapabilities(catalog.get(id) ?? [])
    const merged = { ...stored, ...current }
    if (merged.default_aspect_ratio && merged.aspect_ratios && !merged.aspect_ratios.includes(merged.default_aspect_ratio)) {
      delete merged.default_aspect_ratio
    }
    if (Object.keys(merged).length) result.set(id, merged)
  }
  return Object.fromEntries(result)
}
