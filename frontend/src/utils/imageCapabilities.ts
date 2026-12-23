export interface ImageCapability {
  family: 'GPT' | 'Grok' | 'Gemini' | 'Seedream' | 'Qwen'
  label: string
  sizes: Record<string, string>
  qualities: Record<string, string>
  defaultSize: string
  defaultQuality: string
  qualityLabel: string
  maxReferences: number
  mask: boolean
  requiresReference: boolean
  hint: string
  dimensions?: Record<string, string[]>
}

const ratios = ['1:1', '4:3', '3:4', '16:9', '9:16', '3:2', '2:3', '21:9']
const geminiRatios = [...ratios, '5:4', '4:5']
const panorama = ['1:4', '4:1', '1:8', '8:1']
const options = (ids: string[]): Record<string, string> => Object.fromEntries(ids.map(id => [id, id]))

// Capabilities narrow the model list returned by the selected key. Never use
// this catalog to populate a fallback model when the gateway returns none.
export function imageCapability(model: string, platform = 'openai'): ImageCapability | undefined {
  const id = model.toLowerCase()
  const compatible = platform === 'openai'
  const base = {
    sizes: options(ratios), defaultSize: '1:1', qualityLabel: '分辨率',
    mask: false, requiresReference: false
  }
  const gpt = id.match(/^gpt-image-(1(?:\.5|-mini)?|2(?:\.[56]-(?:flare|sunburst))?)(?:-\d{4}-\d{2}-\d{2})?$/)
  if (compatible && gpt) {
    const sizes: Record<string, string> = { '1024x1024': '1:1', '1536x1024': '3:2', '1024x1536': '2:3' }
    if (gpt[1].startsWith('2')) Object.assign(sizes, {
      '1536x864': '16:9', '864x1536': '9:16', '1536x1152': '4:3', '1152x1536': '3:4',
      '1280x1024': '5:4', '1024x1280': '4:5', '1792x768': '21:9'
    })
    const qualities: Record<string, string> = { low: '低', medium: '中', high: '高' }
    if (gpt[1].startsWith('2.5-')) Object.assign(qualities, { xhigh: '极高', max: '最高' })
    return {
      ...base, family: 'GPT', label: 'GPT Image ' + gpt[1].replace('-', ' '),
      sizes, defaultSize: '1024x1024', qualities, defaultQuality: 'medium', qualityLabel: '出图质量',
      maxReferences: 16, mask: true, hint: '蒙版作用于第一张图，其余图片可作为风格或内容参考。'
    }
  }
  if ((compatible || platform === 'grok') && /^grok-imagine(?:-edit|-image(?:-quality|-2\.0)?)?$/.test(id)) {
    const edit = id.endsWith('-edit')
    return {
      ...base, family: 'Grok', label: 'Grok Imagine' + (edit ? ' Edit' :
        id.endsWith('-quality') ? ' Quality' : id.endsWith('-2.0') ? ' 2.0' : ''),
      sizes: options([...ratios, '2:1', '1:2', '19.5:9', '9:19.5', '20:9', '9:20', '5:2']),
      qualities: { '1k': '1K', '2k': '2K' }, defaultQuality: '1k',
      maxReferences: 5, requiresReference: edit,
      hint: edit ? '请添加原图，并说明需要修改的内容。' : '可按图片顺序说明要保留的元素和风格。'
    }
  }
  const gemini = id.match(/^gemini-(2\.5-flash|3-pro|3\.1-flash(?:-lite)?)-image(?:-preview)?$/)
  if ((compatible || platform === 'gemini') && gemini) {
    const flash25 = gemini[1] === '2.5-flash'
    const flash31 = gemini[1] === '3.1-flash'
    const lite = gemini[1] === '3.1-flash-lite'
    const qualities = flash25 || lite ? {} : options(['1K', '2K', '4K'])
    if (flash31) Object.assign(qualities, { '512': '512 px' })
    return {
      ...base, family: 'Gemini', label: 'Gemini ' + gemini[1].replace('-flash', ' Flash').replace('-lite', ' Lite').replace('-pro', ' Pro') + ' Image',
      sizes: options(flash31 ? [...geminiRatios, ...panorama] : geminiRatios),
      qualities, defaultQuality: flash25 || lite ? '' : '1K', maxReferences: lite ? 1 : flash25 ? 3 : 14,
      dimensions: flash25 ? { '1K': gemini25Sizes } : lite ? { '1K': gemini3Sizes } : undefined,
      hint: lite ? '此处支持单图编辑，输出分辨率固定为 1K。' :
        flash25 ? '推荐使用不超过 3 张参考图，分辨率由模型决定。' : '可结合多张人物、物品或场景参考图生成画面。'
    }
  }
  const seedream = id.match(/^(?:doubao-)?seedream-(3[.-]0-t2i|4[.-][05]|5[.-]0(?:-(?:lite|pro|flash))?|5[.-]5)(?:-\d{6})?$/)
  if (compatible && seedream) {
    const version = seedream[1].replace(/^(\d)-/, '$1.').replace('-t2i', '')
    const textOnly = version === '3.0'
    const newerTiers = ['5.5','5.0-pro','5.0-flash'].includes(version)
    const choices = textOnly ? [] : version === '4.0' ? ['1K', '2K', '4K'] :
      newerTiers ? ['1K', '1.5K', '2K'] : version.startsWith('5.0') ? ['2K', '3K', '4K'] : ['2K', '4K']
    return {
      ...base, family: 'Seedream', label: '豆包 Seedream ' + version.replace('-lite', ' Lite').replace('-pro', ' Pro').replace('-flash', ' Flash'),
      qualities: options(choices), defaultQuality: textOnly ? '' : '2K',
      maxReferences: textOnly ? 0 : newerTiers ? 10 : 14,
      dimensions: newerTiers ? seedream55Sizes : seedreamSizes,
      hint: textOnly ? '此模型仅支持文字生成图片。' : '用“图 1”“图 2”指定要参考的主体、背景或风格。'
    }
  }
  const qwen = id.match(/^qwen-image-(2\.1-(?:pro|turbo)|3\.0(?:-pro)?)$/)
  if (compatible && qwen) {
    return {
      ...base, family: 'Qwen', label: '通义万相 Qwen Image ' + qwen[1].replace('-pro', ' Pro').replace('-turbo', ' Turbo'),
      qualities: options(['1K', '2K']), defaultQuality: '1K', maxReferences: qwen[1].startsWith('3') ? 3 : 10,
      hint: '可在提示词中按上传顺序指定每张图的用途。'
    }
  }
}

// Compatible Images gateways expect dimensions in pixels, not native
// aspect_ratio or imageSize. Each row follows the ratio order above.
const seedreamSizes: Record<string, string[]> = {
  '1K': ['1024x1024','1152x864','864x1152','1280x720','720x1280','1248x832','832x1248','1512x648'],
  '2K': ['2048x2048','2304x1728','1728x2304','2848x1600','1600x2848','2496x1664','1664x2496','3136x1344'],
  '3K': ['3072x3072','3456x2592','2592x3456','4096x2304','2304x4096','3744x2496','2496x3744','4704x2016'],
  '4K': ['4096x4096','4704x3520','3520x4704','5504x3040','3040x5504','4992x3328','3328x4992','6240x2656']
}
const seedream55Sizes: Record<string, string[]> = {
  '1K': ['1024x1024','1152x864','864x1152','1424x800','800x1424','1248x832','832x1248','1568x672'],
  '1.5K': ['1536x1536','1792x1344','1344x1792','2048x1152','1152x2048','1872x1248','1248x1872','2352x1008'],
  '2K': ['2048x2048','2368x1776','1776x2368','2816x1584','1584x2816','2496x1664','1664x2496','3136x1344']
}
const gemini25Sizes = ['1024x1024','1184x864','864x1184','1344x768','768x1344','1248x832','832x1248','1536x672','1152x896','896x1152']
const gemini3Sizes = ['1024x1024','1200x896','896x1200','1376x768','768x1376','1264x848','848x1264','1584x672',
  '1152x928','928x1152','512x2048','2048x512','384x3072','3072x384']

export function imageDimensions(cap: ImageCapability, size: string, quality: string): string {
  if (cap.family === 'GPT' || cap.family === 'Grok') return size
  if (cap.dimensions) return cap.dimensions[quality || '1K'][Object.keys(cap.sizes).indexOf(size)]
  const pixels = cap.family === 'Qwen' ? seedreamSizes['1K'][ratios.indexOf(size)]
    : gemini3Sizes[[...geminiRatios, ...panorama].indexOf(size)]
  const factor = quality === '512' ? 0.5 : parseInt(quality, 10)
  return pixels.split('x').map(value => Number(value) * factor).join('x')
}
