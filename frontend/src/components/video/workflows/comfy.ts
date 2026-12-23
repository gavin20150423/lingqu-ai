// ComfyUI workflows are untrusted data. Only read a small set of scalar fields.
// Never evaluate expressions, run nodes, resolve filenames, or follow URLs in the graph.
export type ComfyMode = 't2v' | 'i2v' | 'flf' | 'audio' | 'v2v' | 'unknown'
export type ComfyReference = 'image' | 'start' | 'end' | 'audio' | 'video'
export type PublishedText = {id:string; label:string; value:string}
export interface ComfyWorkflow {
  mode: ComfyMode
  prompt: string
  negative: string
  model: string
  width?: number
  height?: number
  frames?: number
  fps?: number
  seed?: string
  steps?: number
  references: ComfyReference[]
  nodes: { id: string; type: string; title: string; inputs: string[] }[]
  unsupported: string[]
  warnings: string[]
  excerpts?: PublishedText[]
}

const MAX_BYTES = 2 * 1024 * 1024
const MAX_NODES = 1024
const MAX_LINKS = 8192
const tooLarge = '文件过大，请选择不超过 2 MB 的工作流 JSON。'
const tooComplex = '工作流层级过深或节点与连线过多，请先导出单独的子流程。'
const invalid = '无法识别 ComfyUI 工作流。请导入画布 JSON 或 API 格式的提示词图。'
type Dict = Record<string, unknown>
type Source = { id: string; slot: number }
type Node = {
  id: string
  type: string
  title: string
  values: Map<string, unknown>
  links: Map<string, Source>
  cells: Map<string, Cell>
}
type Cell = { owner: Dict | unknown[]; key: string | number }
function assign(node: Node, name: string, value: unknown, cell: Cell) {
  node.values.set(name, value)
  if (typeof value === 'string') node.cells.set(name, cell)
}

function record(v: unknown): v is Dict {
  return !!v && typeof v === 'object' && !Array.isArray(v)
}

function list(v: unknown): unknown[] {
  return Array.isArray(v) ? v : []
}

function text(v: unknown, limit = 12000): string {
  return typeof v === 'string' ? v.trim().slice(0, limit) : ''
}

function id(v: unknown): string {
  if (typeof v === 'number' && Number.isSafeInteger(v)) return String(v)
  return typeof v === 'string' && /^[\w.:-]{1,96}$/.test(v) ? v : ''
}

function makeNode(key: string, kind: unknown, label: unknown): Node {
  const type = text(kind, 140)
  if (!key || !type) throw Error(invalid)
  return {
    id: key,
    type,
    title: text(label, 120) || type,
    values: new Map(),
    links: new Map(),
    cells: new Map()
  }
}

const textEncoder = /^(?:CLIPTextEncode|TextEncodeHunyuanVideo_ImageToVideo)$/
const animatedOutput = /^(?:SaveAnimatedWEBP|SaveAnimatedPNG)$/
const latentVideo = /^(?:Empty\w*LatentVideo|Wan\w*ToVideo(?:Latent)?|HunyuanImageToVideo|Cosmos(?:Predict2)?ImageToVideoLatent|LTXVImgToVideo)$/
const cameraOutputs = ['', 'width', 'height', 'length']

// API nodes can omit named widget ports. Only use layouts seen in the
// published workflows. Match model markers, field types and arity together:
// notably, Grok's reference node reverses its model and prompt fields.
const apiVideo = /^(?:GrokVideo(?:Reference)?Node|Kling4ImageToVideoNode|KlingVideoNode|PixverseV7(?:Image|Text)ToVideoNode|ByteDance2(?:ReferenceNodeV2|FirstLastFrameNode|TextToVideoNode)|Flux31ImageToVideoNode|GeminiVideoOmniV2|HappyHorseImageToVideoApi|MiniMaxH3ImageToVideo)$/
function apiVideoKeys(type: string, widgets: unknown[]): string[] {
  if (widgets.length > 13) return []
  const shape = widgets.map(v => typeof v === 'string' ? 's' : typeof v === 'number' ? 'n' : typeof v === 'boolean' ? 'b' : '?').join('')
  const [model, second] = widgets
  switch (type) {
    case 'GrokVideoNode':
      if (model === 'grok-imagine-video' && shape === 'ssssnns') return ['model', 'prompt']
      break
    case 'GrokVideoReferenceNode':
      if (second === 'grok-imagine-video' && shape === 'ssssnns') return ['prompt', 'model']
      break
    case 'Kling4ImageToVideoNode':
      if (model === 'kling-4.0' && shape === 'sssnnss') return ['model', 'prompt']
      break
    case 'KlingVideoNode':
      if (model === '2 storyboards' && widgets[6] === 'kling-v3' && shape === 'ssnsnbsssns')
        return ['', 'prompt', '', 'storyboard_2', '', '', 'model']
      break
    case 'PixverseV7TextToVideoNode':
    case 'PixverseV7ImageToVideoNode':
      if (model === 'PixVerse V7' && shape === (type === 'PixverseV7TextToVideoNode' ? 'ssssnbnss' : 'sssnbnss'))
        return ['model', 'model.prompt']
      break
    case 'ByteDance2ReferenceNodeV2':
      if ((model === 'Seedance 2.5' && shape === 'ssssnbssbbnsb') ||
          (model === 'Seedance 2.0' && shape === 'ssssnbbbnsb')) return ['model', 'prompt']
      break
    case 'ByteDance2TextToVideoNode':
    case 'ByteDance2FirstLastFrameNode':
      if (model === 'Seedance 2.0' && (shape === 'ssssnbnsb' ||
        (type === 'ByteDance2FirstLastFrameNode' && shape === 'ssssnbnsbss' && widgets[9] === '' && widgets[10] === '')))
        return ['model', 'prompt']
      break
    case 'Flux31ImageToVideoNode':
      if (second === 'quality' && shape === 'sssssnns' && typeof widgets[4] === 'string' && /^\d+p$/.test(widgets[4]))
        return ['prompt']
      break
    case 'GeminiVideoOmniV2':
      if (model === 'Omni Flash 1.1' && shape === 'sssssnss' && widgets[4] === 'image_to_video') return ['model', 'prompt']
      break
    case 'HappyHorseImageToVideoApi':
      if (model === 'happyhorse-1.0-i2v' && shape === 'sssnnsb') return ['model', 'prompt']
      break
    case 'MiniMaxH3ImageToVideo':
      if (shape === 'snnn') return ['prompt', 'width', 'height', 'length']
  }
  return []
}

function widgetKeys(type: string, widgets: unknown[]): string[] {
  if (apiVideo.test(type)) return apiVideoKeys(type, widgets)
  if (type === 'WanVideoTextEncodeCached' && widgets.length===7 && typeof widgets[0]==='string' &&
    widgets[0].endsWith('.safetensors')) return ['','','positive_prompt','negative_prompt']
  if (/^Primitive(?:Int|Float|Boolean|String|StringMultiline|Node)$/.test(type)) return ['value']
  if (textEncoder.test(type)) return ['text']
  if (animatedOutput.test(type)) return ['', 'fps']
  if (type === 'WanCameraEmbedding') return cameraOutputs
  if (/^(?:UNETLoader|CheckpointLoaderSimple|CheckpointLoader|LoadDiffusionModel|UNETLoaderGGUF)$/.test(type))
    return ['model_name']
  if (latentVideo.test(type) || type === 'EmptyLatentImage' || type === 'EmptySD3LatentImage')
    return ['width', 'height', 'length']
  if (type === 'KSamplerAdvanced') return ['add_noise', 'noise_seed', '', 'steps']
  if (type === 'KSampler') return typeof widgets[1] === 'number' ? ['seed', 'steps'] : ['seed', '', 'steps']
  if (type === 'RandomNoise') return ['noise_seed']
  if (type === 'ComfySwitchNode') return ['switch']
  if (type === 'ComfyMathExpression') return ['expression']
  if (type === 'LTXVAddGuide') return ['frame_idx']
  if (type === 'CreateVideo' || type === 'VHS_VideoCombine') return ['fps']
  return []
}

function uiGraph(root: Dict): Node[] {
  const definitions = record(root.definitions) ? list(root.definitions.subgraphs) : []
  const groups = new Map(definitions.filter(record).map((item) => [id(item.id), item]))
  groups.delete('')
  const nodes: Node[] = []
  const outputs = new Map<string, Map<number, Source>>()
  const seen = new Set<string>()
  let links = 0
  let ports = 0

  // The two ComfyUI UI serializations use either tuple or object links.
  // Exposed subgraph widgets override defaults on inner nodes. A subgraph
  // instance gets a unique namespace even if several reuse the same definition.
  function expand(graph: Dict, prefix: string, depth: number, parent?: Node) {
    const entries = list(graph.nodes)
    const wires = list(graph.links)
    links += wires.length
    ports += list(graph.inputs).length
    if (depth > 8 || entries.length > MAX_NODES || links > MAX_LINKS || ports > MAX_LINKS)
      throw Error(tooComplex)
    const inputId = record(graph.inputNode) ? id(graph.inputNode.id) : '-10'
    const outputId = record(graph.outputNode) ? id(graph.outputNode.id) : '-20'
    const incoming = new Map<string, Map<number, Source>>()
    const byLink = new Map<string, Source>()
    const exposed = new Map<number, Source>()
    const exposedValues = new Map<number, { value: unknown; cell: Cell }>()
    if (parent) {
      let index = 0
      const values = list(parent.values.get('widgets'))
      list(graph.inputs).forEach((entry, slot) => {
        if (!record(entry)) return
        const name = text(entry.name)
        const origin = parent.links.get(name)
        if (origin) exposed.set(slot, origin)
        if (/^(INT|FLOAT|STRING|BOOLEAN|COMBO)$/.test(text(entry.type))) {
          const value = values[index++]
          if (value != null) exposedValues.set(slot, { value, cell: { owner: values, key: index - 1 } })
        }
      })
    }

    for (const wire of wires) {
      const parts = Array.isArray(wire)
        ? wire
        : record(wire)
          ? [wire.id, wire.origin_id, wire.origin_slot, wire.target_id, wire.target_slot]
          : []
      const from = id(parts[1])
      const to = id(parts[3])
      if (!from || !to || !Number.isInteger(parts[2]) || !Number.isInteger(parts[4])) continue
      const source =
        from === inputId
          ? (exposed.get(parts[2]) ?? { id: '', slot: parts[2] })
          : { id: prefix + from, slot: parts[2] }
      if (id(parts[0])) byLink.set(id(parts[0]), source)
      const inputs = incoming.get(to) ?? new Map<number, Source>()
      inputs.set(parts[4], source)
      incoming.set(to, inputs)
    }
    if (parent) outputs.set(parent.id, incoming.get(outputId) ?? new Map())
    for (const entry of entries) {
      if (!record(entry) || !id(entry.id)) throw Error(invalid)
      const key = prefix + id(entry.id)
      if (seen.has(key)) throw Error(invalid)
      seen.add(key)
      if (seen.size > MAX_NODES) throw Error(tooComplex)
      if (entry.mode === 2 || entry.mode === 4 || entry.type === 'Note' || entry.type === 'MarkdownNote')
        continue
      const node = makeNode(key, entry.type, entry.title)
      const widgets = entry.widgets_values
      if (record(widgets)) {
        ports += Object.keys(widgets).length
        if (ports > MAX_LINKS) throw Error(tooComplex)
        for (const [name, value] of Object.entries(widgets))
          assign(node, name, value, { owner: widgets, key: name })
      } else if (Array.isArray(widgets)) {
        const keys = widgetKeys(node.type, widgets)
        keys.forEach((name, index) => {
          if (name && widgets[index] != null && !node.values.has(name))
            assign(node, name, widgets[index], { owner: widgets, key: index })
        })
        node.values.set('widgets', widgets)
        if (node.type === 'RandomNoise' || node.type === 'KSampler' || node.type === 'KSamplerAdvanced') {
          node.values.set('randomize', widgets[1] === 'randomize' || widgets[2] === 'randomize')
        }
      }
      const inputs = list(entry.inputs)
      ports += inputs.length
      if (inputs.length > MAX_NODES || ports > MAX_LINKS) throw Error(tooComplex)
      inputs.forEach((input, slot) => {
        if (!record(input)) return
        const name = text(input.name, 120) || 'port_' + slot
        const source = byLink.get(id(input.link)) ?? incoming.get(id(entry.id))?.get(slot)
        if (source?.id) node.links.set(name, source)
        else if (source) {
          const external = exposedValues.get(source.slot)
          if (external) assign(node, name, external.value, external.cell)
        }
      })
      for (const [slot, source] of incoming.get(id(entry.id)) ?? []) {
        if (!inputs[slot] && source.id) node.links.set('port_' + slot, source)
      }
      const group = groups.get(node.type)
      if (group) expand(group, key + '/', depth + 1, node)
      else nodes.push(node)
    }
  }
  expand(root, '', 0)
  for (const node of nodes) {
    for (const [port, source] of node.links) {
      let origin = source
      for (let depth = 0; depth < 8 && outputs.has(origin.id); depth++) {
        const out = outputs.get(origin.id)?.get(origin.slot)
        if (!out) break
        origin = out
      }
      node.links.set(port, origin)
    }
  }
  return nodes
}

function apiGraph(root: Dict): Node[] {
  const entries = Object.entries(root).filter(
    ([, value]) => record(value) && typeof value.class_type === 'string'
  )
  if (entries.length > MAX_NODES) throw Error(tooComplex)
  let inputs = 0
  return entries.map(([key, item]) => {
    if (!record(item) || !record(item.inputs)) throw Error(invalid)
    const node = makeNode(id(key), item.class_type, record(item._meta) ? item._meta.title : '')
    for (const [name, value] of Object.entries(item.inputs)) {
      if (++inputs > MAX_LINKS) throw Error(tooComplex)
      if (Array.isArray(value) && value.length === 2 && id(value[0]) && Number.isInteger(value[1])) {
        node.links.set(name, { id: id(value[0]), slot: value[1] })
      } else assign(node, name, value, { owner: item.inputs, key: name })
    }
    return node
  })
}

type PromptTarget = { cell?: Cell; raw: string; ambiguous?: boolean }
function findPrompts(nodes: Node[]) {
  const positive: PromptTarget[] = []
  const negative: PromptTarget[] = []
  const uses = new Map<string, Set<string>>()
  for (const node of nodes) {
    for (const [port, link] of node.links) {
      if (!uses.has(link.id)) uses.set(link.id, new Set())
      uses.get(link.id)?.add(port.toLowerCase())
    }
  }

  function collect(node: Node, key: string, sign?: 'positive' | 'negative') {
    const raw = node.values.get(key)
    if (typeof raw !== 'string' || node.links.has(key)) return
    const used = uses.get(node.id)
    const neg = sign === 'negative' || used?.has('negative') || /negative|反向|负向/i.test(node.title)
    const pos = sign === 'positive' || used?.has('positive') || /positive|正向/i.test(node.title)
    const candidate = { raw, cell: node.cells.get(key), ambiguous: !!neg && !!pos }
    if (neg) negative.push(candidate)
    if (!neg || pos) positive.push(candidate)
  }

  for (const node of nodes) {
    if (textEncoder.test(node.type)) collect(node, 'text')
    if (/^Primitive(?:String|StringMultiline|Node)$/.test(node.type) && /prompt|提示词/i.test(node.title)) {
      collect(node, 'value')
    }
    if (/video|2v/i.test(node.type) || apiVideo.test(node.type)) {
      if (!node.links.has('model.prompt') && !node.links.has('prompt')) {
        collect(node, 'prompt', 'positive')
        if (apiVideo.test(node.type)) collect(node, 'model.prompt', 'positive')
      }
      if (node.type === 'KlingVideoNode') collect(node, 'storyboard_2', 'positive')
      collect(node, 'positive_prompt', 'positive')
      collect(node, 'negative_prompt', 'negative')
    }
  }
  return { positive, negative }
}

function readGraph(value: unknown) {
  let source = value
  if (typeof source === 'string') {
    if (source.length > MAX_BYTES || new TextEncoder().encode(source).length > MAX_BYTES)
      throw Error(tooLarge)
    try {
      source = JSON.parse(source.replace(/^\uFEFF/, ''))
    } catch {
      throw Error('文件不是有效的 JSON。')
    }
  }
  if (!record(source)) throw Error(invalid)
  const graph = Array.isArray(source.nodes)
    ? source
    : record(source.workflow) && Array.isArray(source.workflow.nodes)
      ? source.workflow
      : record(source.prompt)
        ? source.prompt
        : source
  const nodes = Array.isArray(graph.nodes) ? uiGraph(graph) : apiGraph(graph)
  if (!nodes.length) throw Error(invalid)
  return { source, nodes }
}

export function patchComfyPrompts(source: unknown, positive: string, negative: string): Dict {
  let copy: unknown
  try {
    copy = structuredClone(source)
  } catch {
    throw Error('原文件无法复制，请重新选择工作流 JSON。')
  }
  const graph = readGraph(copy)
  // Large JSON integers (e.g. unsigned 64-bit seeds) may have been rounded
  // by JSON.parse. Don't claim a lossless round trip in that case.
  let unsafe = false
  JSON.stringify(graph.source, (_key, value) => {
    if (
      typeof value === 'number' &&
      (!Number.isFinite(value) || (Number.isInteger(value) && !Number.isSafeInteger(value)))
    )
      unsafe = true
    return value
  })
  if (unsafe) throw Error('工作流包含超出精度范围的数字，请在 ComfyUI 中修改原文件。')
  if (record(graph.source.workflow) && record(graph.source.prompt))
    throw Error('文件同时包含画布和 API 工作流，请单独导入需要编辑的版本。')
  const fields = findPrompts(graph.nodes)
  for (const [key, value, label] of [
    ['positive', positive, '正向'],
    ['negative', negative, '负向']
  ] as const) {
    const list = fields[key]
    if (typeof value !== 'string' || value.length > 12000) throw Error('每段提示词最多 12,000 字。')
    if (value === text(list[0]?.raw)) continue
    const [{ cell, ambiguous } = {}] = list
    const targets = [...fields.positive, ...fields.negative].filter(
      (t) => t.cell?.owner === cell?.owner && t.cell?.key === cell?.key
    )
    if (list.length !== 1 || !cell || ambiguous || targets.length !== 1) {
      throw Error('无法唯一定位' + label + '提示词。请在 ComfyUI 中编辑原工作流。')
    }
    if (Array.isArray(cell.owner)) cell.owner[Number(cell.key)] = value
    else cell.owner[String(cell.key)] = value
  }
  return graph.source
}

function number(v: unknown, limit = 65536) {
  const n = typeof v === 'string' && /^\d+(?:\.\d+)?$/.test(v) ? Number(v) : v
  return typeof n === 'number' && Number.isFinite(n) && n > 0 && n <= limit ? n : undefined
}

// Unknown nodes remain visible in the graph and in the exported JSON. They
// have no execution path or automatic parameter mapping in the API generator.
const mapped =
  /^(?:LoadImage|LoadVideo|LoadAudio|Primitive(?:Node|Int|Float|Boolean|String|StringMultiline)|KSampler(?:Advanced)?|CheckpointLoader(?:Simple)?|UNETLoader|RandomNoise|CreateVideo|SaveVideo|VHS_VideoCombine|WanCameraEmbedding|ComfySwitchNode|LTXVAddGuide|LTXVConditioning|Reroute)$/

export function parseComfy(value: unknown): ComfyWorkflow {
  const { nodes } = readGraph(value)
  const byId = new Map(nodes.map((n) => [n.id, n]))
  const warnings: string[] = []
  const { positive, negative } = findPrompts(nodes)
  if (!positive[0]?.raw.trim()) warnings.push('未找到可直接使用的正向提示词，请补充画面描述。')
  if (positive.length > 1 || negative.length > 1) warnings.push('存在多组提示词，预览仅展示第一组。')
  if ([...positive, ...negative].some((p) => p.raw.length > 12000))
    warnings.push('提示词预览最多显示 12,000 字。')

  // Resolve common primitive links and switches with bounded recursion. Math
  // nodes use a fixed whitelist of video length patterns, never a JS evaluator.
  const cache = new Map<Node, unknown>()
  function read(node: Node, port: string, depth = 0): unknown {
    const link = node.links.get(port)
    const prev = link && byId.get(link.id)
    if (!prev) return node.values.get(port)
    if (depth > 20) return
    // Wan exposes the camera tensor and three different scalar outputs.
    // Read each scalar separately before the single-value node cache.
    if (prev.type === 'WanCameraEmbedding' && link) {
      const key = cameraOutputs[link.slot]
      return key ? read(prev, key, depth + 1) : undefined
    }
    if (cache.has(prev)) return cache.get(prev)
    cache.set(prev, undefined)
    const get = (name: string) => read(prev, name, depth + 1)
    let result: unknown
    if (prev.type.startsWith('Primitive')) result = get('value')
    if (prev.type === 'ComfySwitchNode') result = get(get('switch') === true ? 'on_true' : 'on_false')
    if (prev.type === 'Reroute') result = get(prev.links.keys().next().value ?? '')
    if (prev.type === 'ComfyMathExpression') {
      const expr = text(get('expression'), 120).replace(/\s+/g, '')
      const a = number(get('values.a') ?? get('a'))
      const b = number(get('values.b') ?? get('b'))
      if (a && expr === 'a') result = a
      if (a && b && ['a*b+1', 'floor(a*b)+1', 'floor(a*b+1)'].includes(expr)) result = Math.floor(a * b) + 1
    }
    cache.set(prev, result)
    return result
  }

  let width: number | undefined,
    height: number | undefined,
    frames: number | undefined,
    fps: number | undefined
  let stagedWidth: number | undefined, stagedHeight: number | undefined
  let model = '',
    seed: string | undefined,
    steps: number | undefined
  let seedPriority = -1
  let video = false,
    image = false,
    audio = false,
    start = false,
    end = false,
    videoInput = false
  const unsupported = new Set<string>()
  const edges = nodes.map((node) => {
    const { type, title } = node
    if (!mapped.test(type) && !textEncoder.test(type) && !latentVideo.test(type) && !animatedOutput.test(type))
      unsupported.add(type)
    const get = (port: string) => read(node, port)
    if (/^Primitive(?:Int|Float|Node)$/.test(type)) {
      if (/^width$/i.test(title)) stagedWidth ??= number(get('value'))
      if (/^height$/i.test(title)) stagedHeight ??= number(get('value'))
      if (/fps|frame rate/i.test(title)) fps ??= number(get('value'), 1000)
    }
    if (/video|2v/i.test(type) || animatedOutput.test(type) || apiVideo.test(type)) {
      video = true
      width ??= number(get('width'))
      height ??= number(get('height'))
      frames ??= number(get('length') ?? get('num_frames') ?? get('frames') ?? get('video_length'), 1_000_000)
      fps ??= number(get('fps') ?? get('frame_rate'), 1000)
      model ||= text(get('model'), 240)
    }
    if (/^(?:UNETLoader|UNETLoaderGGUF|CheckpointLoader(?:Simple)?|LoadDiffusionModel)$/.test(type)) {
      model ||= text(get('unet_name') ?? get('ckpt_name') ?? get('model_name'), 240)
    }
    if (type === 'KSampler' || type === 'KSamplerAdvanced' || type === 'RandomNoise') {
      const n = get('seed') ?? get('noise_seed')
      if (typeof n === 'number' && !Number.isSafeInteger(n))
        warnings.push('种子超出安全整数范围，未自动提取。')
      if (
        (typeof n === 'string' && /^\d{1,20}$/.test(n)) ||
        (typeof n === 'number' && Number.isSafeInteger(n))
      ) {
        const priority = node.links.has('noise_seed') || get('randomize') === true ? 1 : 0
        if (get('add_noise') !== 'disable' && priority > seedPriority) {
          seed = String(n)
          seedPriority = priority
        }
      }
      steps ??= number(get('steps'), 10000)
    }
    if (/^LoadImage|^ImageLoader/.test(type)) {
      image = true
      start ||= /first frame|start frame|首帧/i.test(title)
      end ||= /last frame|end frame|尾帧/i.test(title)
    }
    if (/^(?:LoadVideo|VHS_LoadVideo)/.test(type)) videoInput = true
    if (/^(?:LoadAudio|RecordAudio|VHS_LoadAudio)/.test(type)) audio = true
    if (/firstlastframe|flf2v/i.test(type)) {
      start = true
      end = true
    }
    if (type === 'LTXVAddGuide') {
      start ||= get('frame_idx') === 0
      end ||= get('frame_idx') === -1
    }
    const connected = (port: string) => byId.has(node.links.get(port)?.id ?? '')
    start ||= connected('start_image') || connected('first_frame')
    end ||= connected('end_image') || connected('last_frame')
    const inputs = Array.from(node.links.values())
      .map((src) => src.id)
      .filter((key) => byId.has(key) && key !== node.id)
    return { id: node.id, type, title, inputs: [...new Set(inputs)] }
  })
  width = stagedWidth ?? width
  height = stagedHeight ?? height
  const references: ComfyReference[] = []
  if (start) references.push('start')
  if (end) references.push('end')
  if (!start && !end && image) references.push('image')
  if (videoInput) references.push('video')
  if (audio) references.push('audio')
  const mode = !video
    ? 'unknown'
    : videoInput
      ? 'v2v'
      : audio
        ? 'audio'
        : end
          ? 'flf'
          : start || image
            ? 'i2v'
            : 't2v'
  if (mode === 'unknown') warnings.push('没有识别出视频节点，可手动复用提示词。')
  if (references.length) warnings.push('参考素材不会随 JSON 导入，生成前请重新指定。')
  if (unsupported.size) warnings.push('仅解析可复用参数，未适配节点保留在原始工作流中。')
  // These are author-provided instructions at different stages, not necessarily
  // a final video prompt. Do not send or patch any of them automatically.
  const excerpts: PublishedText[]=[]
  for(const node of nodes){
    if(!apiVideo.test(node.type) && !textEncoder.test(node.type) && !/^(?:Gemini\w*|OpenAIChatNode\w*|WanVideoTextEncodeCached|PrimitiveString\w*)$/.test(node.type))continue
    const values=apiVideo.test(node.type)
      ? ['prompt', 'model.prompt', 'positive_prompt', 'storyboard_2']
          .filter(key => !node.links.has(key) && !node.links.has('model.prompt') && !node.links.has('prompt'))
          .map(key => node.values.get(key))
      : [...list(node.values.get('widgets')),node.values.get('text'),node.values.get('prompt'),node.values.get('positive_prompt')]
    for(const value of values){
      if(excerpts.length>=24 || typeof value!=='string'||value.length<20||value.length>12000)continue
      if(negative.some(other=>other.raw===value)||excerpts.some(other=>other.value===value))continue
      if(/(?:\bsk-|api[_-]?key|bearer\s|https?:\/\/|\.safetensors)/i.test(value))continue
      excerpts.push({id:node.id,label:node.title,value})
    }
  }
  return {
    mode,
    excerpts,
    prompt: text(positive[0]?.raw),
    negative: text(negative[0]?.raw),
    model,
    width,
    height,
    frames,
    fps,
    seed,
    steps,
    references,
    nodes: edges,
    unsupported: [...unsupported],
    warnings: [...new Set(warnings)]
  }
}

function githubRawUrl(input: string) {
  const error = '请使用公开 GitHub 仓库中 JSON 文件的完整 HTTPS 地址。'
  // Rebuild the path using only validated segments. Do not pass credentials,
  // query parameters, or user-provided schemes and ports through to fetch.
  const match = /^https:\/\/(github\.com|raw\.githubusercontent\.com)\/([^?#\\]+)$/i.exec(input.trim())
  if (!match || input.length > 2048) throw Error(error)
  let parts: string[]
  try {
    parts = match[2].split('/').map((part) => decodeURIComponent(part))
  } catch {
    throw Error(error)
  }
  if (match[1].toLowerCase() === 'github.com') {
    if (parts[2] !== 'blob') throw Error(error)
    parts.splice(2, 1)
  }
  if (
    parts.length < 4 ||
    parts.some(
      (s) => !/^[\p{L}\p{N} _.()+-]+$/u.test(s) || !s.trim() || s.trim() === '.' || s.trim() === '..'
    ) ||
    !/\.json$/i.test(parts[parts.length - 1])
  )
    throw Error(error)
  return 'https://raw.githubusercontent.com/' + parts.map(encodeURIComponent).join('/')
}

export async function readComfySource(file: File): Promise<unknown> {
  if (file.size > MAX_BYTES) throw Error(tooLarge)
  if (!/\.json$/i.test(file.name)) throw Error(invalid)
  const content = await file.text()
  try {
    return JSON.parse(content.replace(/^\uFEFF/, ''))
  } catch {
    throw Error('文件不是有效的 JSON。')
  }
}

export async function readComfyFile(file: File): Promise<ComfyWorkflow> {
  return parseComfy(await readComfySource(file))
}

export async function fetchComfySource(url: string, signal?: AbortSignal, onOriginal?: (file:File)=>void): Promise<unknown> {
  const raw = githubRawUrl(url)
  const controller = new AbortController()
  const abort = () => controller.abort()
  if (signal?.aborted) throw new DOMException('已取消读取。', 'AbortError')
  signal?.addEventListener('abort', abort, { once: true })
  const timer = setTimeout(abort, 15000)
  try {
    const response = await fetch(raw, {
      credentials: 'omit',
      redirect: 'error',
      referrerPolicy: 'no-referrer',
      signal: controller.signal
    })
    if (!response.ok || !response.body) throw Error('GitHub 未返回可用文件，请检查地址和访问权限。')
    if (Number(response.headers.get('content-length')) > MAX_BYTES) throw Error(tooLarge)
    const reader = response.body.getReader()
    const decoder = new TextDecoder()
    let size = 0
    let data = ''
    while (true) {
      const { value, done } = await reader.read()
      if (done) break
      size += value.byteLength
      if (size > MAX_BYTES) throw Error(tooLarge)
      data += decoder.decode(value, { stream: true })
    }
    const content=data+decoder.decode()
    const graph=readGraph(content)
    onOriginal?.(new File([content],raw.split('/').pop()||'workflow.json',{type:'application/json'}))
    return graph.source
  } catch (e) {
    if (signal?.aborted) throw new DOMException('已取消读取。', 'AbortError')
    if (controller.signal.aborted) throw Error('GitHub 读取超时，可先下载 JSON 再从本地导入。')
    if (e instanceof Error && e.name === 'Error') throw e
    throw Error('无法读取 GitHub 文件，可先下载 JSON 再从本地导入。')
  } finally {
    clearTimeout(timer)
    signal?.removeEventListener('abort', abort)
    controller.abort()
  }
}

export async function fetchComfy(url: string, signal?: AbortSignal): Promise<ComfyWorkflow> {
  return parseComfy(await fetchComfySource(url, signal))
}
