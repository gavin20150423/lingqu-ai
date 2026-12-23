import type { ModelPlazaGroup, PlazaModel } from '@/api/modelPlaza'
import { offerPrice, type OfferPrice } from './prices'

export const kinds = { chat: '对话', image: '图像', video: '视频', audio: '音频', other: '其他' }
export type Kind = keyof typeof kinds
export type Offer = { model: PlazaModel; group: ModelPlazaGroup; price: OfferPrice }
export type Entry = {
  id: string; title: string; kind: Kind; brand: string; color: string
  offers: Offer[]; offer: Offer; search: string
}

const brands: Array<[RegExp, string, string]> = [
  [/gpt|^o[134](?:-|$)|^codex|sora|dall-e|whisper|^text-embedding/, 'OpenAI', '#6adac5'],
  [/claude/, 'Anthropic', '#f89b67'],
  [/gemini|gemma|imagen|veo|nano[- ]?banana/, 'Google', '#74b8ff'],
  [/deepseek/, 'DeepSeek', '#749dff'],
  [/qwen|wan[x-]|tongyi/, '通义千问', '#a990ff'],
  [/grok/, 'xAI', '#b6c8ed'],
  [/kimi|moonshot/, 'Kimi', '#8eaaff'],
  [/doubao|seedance|seedream|seededit/, '豆包', '#74cee6'],
  [/^glm|^cogview|^cogvideo/, '智谱', '#7dadff'],
  [/minimax|hailuo/, 'MiniMax', '#fa93aa'],
  [/hunyuan/, '腾讯混元', '#83b7fa'],
  [/^kling/, '可灵', '#55ded1'],
  [/^flux/, 'Black Forest Labs', '#dfb88c'],
  [/^mistral|^codestral/, 'Mistral', '#fb965a'],
  [/llama/, 'Meta', '#82b0ff']
]

export function modelKind(model: PlazaModel): Kind {
  const name = model.name.split(/[/:]/).pop()?.toLowerCase().replace(/[\s_]+/g, '-') || ''
  if (model.video_tariffs?.length || model.pricing?.billing_mode === 'video' || model.platform === 'xiaoapi') return 'video'
  if (model.pricing?.billing_mode === 'image' || /^grok-imagine(?:-edit)?$/.test(name)) return 'image'
  if (/(?:^|-)(?:sora|wan|veo|kling|seedance|hailuo|cogvideo|video)(?:-|\d|$)/.test(name)) return 'video'
  if (/(?:^|-)(?:image|images|imagen|dall-e|seedream|seededit|cogview|flux|midjourney|nano-banana)(?:-|\d|$)/.test(name)) return 'image'
  if (/(?:^|-)(?:tts|whisper|transcribe|audio|speech|suno)(?:-|$)/.test(name)) return 'audio'
  if (/embed|rerank|moderation|^bge-|^ocr/.test(name)) return 'other'
  return 'chat'
}

export function groupLabel(group: ModelPlazaGroup) {
  const names: Record<string, string> = {
    '生产直连': '通用对话', '生产直连 · 真实计费': '智能体', '图工坊 · 生产直连': '图像创作', '本地体验': '体验分组'
  }
  return Object.prototype.hasOwnProperty.call(names, group.name) ? names[group.name] : group.name || '分组 ' + group.id
}

const words: Record<string, string> = {
  gpt: 'GPT', deepseek: 'DeepSeek', glm: 'GLM', tts: 'TTS', grok: 'Grok', minimax: 'MiniMax',
  qwen: 'Qwen', xai: 'xAI', ai: 'AI', coder: 'Coder', api: 'API'
}
function humanize(name: string) {
  return name.replace(/^claude-(opus|haiku|sonnet)-(\d)-(\d)(?=-|$)/, 'claude-$1-$2.$3')
    .split('-').map(s => Object.prototype.hasOwnProperty.call(words, s) ? words[s] : s.charAt(0).toUpperCase() + s.slice(1))
    .join(' ').replace(/^GPT (\d)/, 'GPT-$1')
}

export function money(n: number | null, unit = 1) {
  if (n == null || !Number.isFinite(n)) return '—'
  const value = n * unit
  if (value > 0 && value < 1e-8) return '<$0.00000001'
  return '$' + Number(value.toFixed(8)).toLocaleString('en-US', { maximumFractionDigits: 8 })
}
export function contextLabel(n?: number | null) {
  if (!n) return ''
  if (n >= 1000000) return +(n / 1000000).toFixed(2) + 'M'
  return n % 1024 === 0 ? n / 1024 + 'K' : n % 1000 === 0 ? n / 1000 + 'K' : n.toLocaleString('en-US')
}
export function success(n?: number | null) {
  if (n == null) return '—'
  if (n > .999 && n < 1) return '>99.9%'
  if (n > 0 && n < .001) return '<0.1%'
  return +(100 * n).toFixed(1) + '%'
}
export function latency(ms?: number | null) {
  if (ms == null) return '—'
  return ms >= 1000 ? +(ms / 1000).toFixed(2) + ' s' : Math.round(ms) + ' ms'
}

export function displayPrice({ price, model }: Offer, unit: number) {
  const tariffs = model.video_tariffs
  if (tariffs?.length) {
    const first = tariffs.reduce((a, b) => a.billing_unit === b.billing_unit && b.unit_price < a.unit_price ? b : a)
    const same = tariffs.every(t => t.billing_unit === first.billing_unit)
    return { label: same ? '视频生成' : first.resolution, value: money(first.unit_price), suffix: (first.billing_unit === 'per_second' ? '/ 秒' : '/ 次') + (same && tariffs.length > 1 ? ' 起' : '') }
  }
  if (price.perRequest != null) return { label: price.mode === 'image' ? '图像生成' : '调用单价', value: money(price.perRequest), suffix: (price.mode === 'image' ? '/ 张' : '/ 次') + (price.tiered ? ' 起' : '') }
  if (price.input == null && price.output == null) return null
  return { label: '输入', value: money(price.input, unit), output: money(price.output, unit), suffix: unit === 1e6 ? '/ 1M' : '/ 1K' }
}

export const normalize = (s: string) => s.toLowerCase().replace(/[\s_.-]+/g, '')
export const byInput = (a: Offer, b: Offer) => (a.price.input ?? Infinity) - (b.price.input ?? Infinity)
export const byOutput = (a: Offer, b: Offer) => (a.price.output ?? Infinity) - (b.price.output ?? Infinity)

function compare(a: Offer, b: Offer) {
  const known = (x: Offer) => x.price.input != null || x.price.perRequest != null || !!x.model.video_tariffs?.length
  if (known(a) !== known(b)) return known(a) ? -1 : 1
  if (a.price.mode !== b.price.mode) return 0
  return byInput(a, b) || byOutput(a, b) || (a.price.perRequest ?? Infinity) - (b.price.perRequest ?? Infinity) || 0
}

// Keep each quote, multiplier, availability sample and launch target bound to one group.
export function buildCatalog(groups: ModelPlazaGroup[], now: Date, zone: string, groupId = 0) {
  const entries = new Map<string, Entry>()
  for (const group of groups) {
    if (groupId && group.id !== groupId) continue
    for (const model of group.models || []) {
      const id = model.name
      const name = id.split(/[/:]/).pop()?.toLowerCase().replace(/[\s_]+/g, '-')
      if (!name || /^codex-auto-review(?:-|$)|(?:^|-)openai-compact$/.test(name) || /[*?]/.test(id)) continue
      const offer = { group, model, price: offerPrice(model, group, now, zone) }
      let entry = entries.get(id)
      if (!entry) {
        const [, brand, color] = brands.find(([pattern]) => pattern.test(name)) || [null, '其他', '#98a9ee']
        const title = humanize(name)
        const kind = modelKind(model)
        entry = { id, title, kind, brand, color, offer, offers: [], search: normalize([id, title, brand, kinds[kind]].join('|')) }
        entries.set(id, entry)
      }
      if (!entry.offers.some(o => o.group.id === group.id)) entry.offers.push(offer)
    }
  }
  // Round robin across providers within each modality, newest version first.
  const sections = new Map<string, Entry[]>()
  for (const entry of entries.values()) {
    entry.offers.sort(compare)
    entry.offer = entry.offers[0]
    const key = entry.kind + '/' + entry.brand
    if (!sections.has(key)) sections.set(key, [])
    sections.get(key)!.push(entry)
  }
  const result: Entry[] = []
  const collator = new Intl.Collator('en', { numeric: true })
  for (const kind of Object.keys(kinds)) {
    const rows = Array.from(sections.values()).filter(a => a[0].kind === kind)
    for (const row of rows) row.sort((a, b) => collator.compare(b.title, a.title))
    for (let i = 0; rows.some(r => r.length > i); i++) {
      for (const row of rows) if (row[i]) result.push(row[i])
    }
  }
  return result
}
