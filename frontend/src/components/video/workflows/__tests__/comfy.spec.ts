import { afterEach, describe, expect, it, vi } from 'vitest'
import { fetchComfy, fetchComfySource, parseComfy, patchComfyPrompts, readComfyFile } from '../comfy'
import { parameterFormat, readParameters } from '../comfyCatalog'

const graph = {
  nodes: [
    { id: 1, type: 'LoadImage' },
    { id: 2, type: 'LoadImage' },
    { id: 3, type: 'CLIPTextEncode', widgets_values: ['winter'] },
    { id: 4, type: 'CLIPTextEncode', widgets_values: ['noise'] },
    {
      id: 5,
      type: 'WanFirstLastFrameToVideo',
      widgets_values: [832, 480, 81, 1],
      inputs: [
        { name: 'start_image', link: 8 },
        { name: 'end_image', link: 9 },
        { name: 'positive', link: 10 },
        { name: 'negative', link: 11 }
      ]
    },
    { id: 6, type: 'CreateVideo', widgets_values: [16] },
    { id: 7, type: 'KSamplerAdvanced', widgets_values: ['enable', 0, 'fixed', 20] },
    { id: 8, type: 'UNETLoader', widgets_values: ['wan.safetensors'] },
    { id: 9, type: 'CLIPTextEncode', mode: 4, widgets_values: ['inactive'] },
    { id: 10, type: 'MarkdownNote', widgets_values: ['hidden'] },
    { id: 11, type: 'CustomNode', widgets_values: ['ignored'] }
  ],
  links: [
    [8, 1, 0, 5, 0, 'IMAGE'],
    [9, 2, 0, 5, 1, 'IMAGE'],
    [10, 3, 0, 5, 2, 'CONDITIONING'],
    [11, 4, 0, 5, 3, 'CONDITIONING']
  ]
}
const api = {
  '2': { class_type: 'CLIPTextEncode', inputs: { text: 'pan left' } },
  '3': { class_type: 'CLIPTextEncode', inputs: { text: 'blur' } },
  '4': {
    class_type: 'KSampler',
    inputs: { positive: ['2', 0], negative: ['3', 0], steps: 32, seed: '18446744073709551615' }
  },
  '5': { class_type: 'EmptyHunyuanLatentVideo', inputs: { width: 1280, height: 720, length: 121 } },
  '6': { class_type: 'CreateVideo', inputs: { fps: 24 } },
  '7': { class_type: 'CheckpointLoaderSimple', inputs: { ckpt_name: 'demo.safetensors' } }
}

const nested = {
  nodes: [
    { id: 'a', type: 'LoadImage' },
    { id: 'b', type: 'blueprint', widgets_values: ['fog', 1280], inputs: [{ name: 'input', link: 1 }] },
    { id: 'c', type: 'SaveVideo', inputs: [{ name: 'video', link: 2 }] }
  ],
  links: [
    [1, 'a', 0, 'b', 0],
    [2, 'b', 0, 'c', 0]
  ],
  definitions: {
    subgraphs: [
      {
        id: 'blueprint',
        inputs: [
          { name: 'input', type: 'IMAGE' },
          { name: 'text', type: 'STRING' },
          { name: 'width', type: 'INT' }
        ],
        nodes: [
          {
            id: 10,
            type: 'CLIPTextEncode',
            inputs: [{ name: 'text', link: 21 }],
            widgets_values: ['default']
          },
          {
            id: 11,
            type: 'WanImageToVideo',
            inputs: [
              { name: 'start_image', link: 20 },
              { name: 'width', link: 22 },
              { name: 'positive', link: 23 }
            ],
            widgets_values: [640, 720, 121]
          },
          { id: 12, type: 'CreateVideo', inputs: [{ name: 'images', link: 24 }], widgets_values: [24] }
        ],
        links: [
          { id: 20, origin_id: -10, origin_slot: 0, target_id: 11, target_slot: 0 },
          { id: 21, origin_id: -10, origin_slot: 1, target_id: 10, target_slot: 0 },
          { id: 22, origin_id: -10, origin_slot: 2, target_id: 11, target_slot: 1 },
          { id: 23, origin_id: 10, origin_slot: 0, target_id: 11, target_slot: 2 },
          { id: 24, origin_id: 11, origin_slot: 0, target_id: 12, target_slot: 0 },
          { id: 25, origin_id: 12, origin_slot: 0, target_id: -20, target_slot: 0 }
        ]
      }
    ]
  }
}

afterEach(() => {
  vi.unstubAllGlobals()
  vi.useRealTimers()
})

describe('ComfyUI imports', () => {
  it.each([
    ['GrokVideoNode', ['grok-imagine-video', 'walk', '720p', 'auto', 6, 42, 'randomize']],
    ['GrokVideoReferenceNode', ['walk', 'grok-imagine-video', '720p', '16:9', 6, 0, 'randomize']],
    ['Kling4ImageToVideoNode', ['kling-4.0', 'walk', '720p', 5, 42, 'randomize', 'fixed']],
    ['PixverseV7TextToVideoNode', ['PixVerse V7', 'walk', '16:9', '720p', 8, true, 4, 'randomize', 'randomize']],
    ['PixverseV7ImageToVideoNode', ['PixVerse V7', 'walk', '720p', 10, true, 4, 'randomize', 'randomize']],
    ['ByteDance2ReferenceNodeV2', ['Seedance 2.5', 'walk', '1080p', 'adaptive', 5, true, 'reference', 'mp4', true, false, 0, 'randomize', false]],
    ['ByteDance2ReferenceNodeV2', ['Seedance 2.0', 'walk', '720p', 'adaptive', 7, true, true, false, 0, 'randomize', false]],
    ['ByteDance2FirstLastFrameNode', ['Seedance 2.0', 'walk', '720p', '16:9', 7, true, 1, 'randomize', false]],
    ['ByteDance2TextToVideoNode', ['Seedance 2.0', 'walk', '720p', '16:9', 5, true, 2, 'randomize', false]],
    ['Flux31ImageToVideoNode', ['walk', 'quality', '1:1', '5', '720p', 4, 42, 'randomize']],
    ['GeminiVideoOmniV2', ['Omni Flash 1.1', 'walk', '720p', '16:9', 'image_to_video', 4, 'randomize', 'randomize']],
    ['HappyHorseImageToVideoApi', ['happyhorse-1.0-i2v', 'walk', '720P', 5, 12, 'randomize', false]],
    ['MiniMaxH3ImageToVideo', ['walk', 1280, 704, 243]]
  ] as const)('reads only known layouts for %s and preserves other fields when patching', (type, widgets) => {
    const source = { nodes: [{ id: 1, type, widgets_values: widgets }] }
    expect(parseComfy(source).prompt).toBe('walk')
    expect(patchComfyPrompts(source, 'run', '')).toEqual({
      nodes: [{ id: 1, type, widgets_values: widgets.map(v => v === 'walk' ? 'run' : v) }]
    })
    const newer = { nodes: [{ id: 1, type, widgets_values: ['extra', ...widgets] }] }
    expect(parseComfy(newer).prompt).toBe('')
    expect(parseComfy(newer).excerpts).toEqual([])
    expect(() => patchComfyPrompts(newer, 'run', '')).toThrow(/唯一定位/)
  })
  it('does not patch multiple Kling storyboard prompts or expose stale values behind prompt links', () => {
    const clip = { nodes: [{ id: 1, type: 'KlingVideoNode', widgets_values: [
      '2 storyboards', 'first shot with a wide view', 2, 'second shot in close-up', 3, true, 'kling-v3', '1080p', '16:9', 0, 'randomize'
    ] }] }
    expect(parseComfy(clip).excerpts?.map(item => item.value)).toEqual(['first shot with a wide view', 'second shot in close-up'])
    expect(() => patchComfyPrompts(clip, 'change one shot', '')).toThrow(/唯一定位/)
    const linked = {
      nodes: [
        { id: 1, type: 'LoadImage' },
        { id: 2, type: 'PixverseV7ImageToVideoNode', inputs: [{ name: 'model.prompt', link: 1 }],
          widgets_values: ['PixVerse V7', 'stale text behind the wire', '720p', 10, true, 4, 'randomize', 'randomize'] }
      ],
      links: [[1, 1, 0, 2, 0]]
    }
    expect(parseComfy(linked)).toMatchObject({ prompt: '', excerpts: [] })
  })
  it('reads the Hunyuan image prompt and WebP output frame rate from the published UI graph format', () => {
    const source = {
      nodes: [
        { id: 1, type: 'LoadImage' },
        { id: 2, type: 'TextEncodeHunyuanVideo_ImageToVideo', widgets_values: ['original walking motion'] },
        { id: 3, type: 'HunyuanImageToVideo', widgets_values: [720, 720, 57, 1, 'v2 (replace)'],
          inputs: [{ name: 'start_image', link: 1 }, { name: 'positive', link: 2 }] },
        { id: 4, type: 'SaveAnimatedWEBP', widgets_values: ['ComfyUI', 24, false, 90, 'default'] }
      ],
      links: [[1, 1, 0, 3, 0], [2, 2, 0, 3, 1]]
    }
    expect(parseComfy(source)).toMatchObject({
      mode: 'i2v', prompt: 'original walking motion', references: ['start'], width: 720, height: 720,
      frames: 57, fps: 24, unsupported: [], excerpts: [{ value: 'original walking motion' }]
    })
    expect(parseComfy(patchComfyPrompts(source, 'new movement', '')).prompt).toBe('new movement')
    expect(parseComfy(source).prompt).toBe('original walking motion')
  })
  it.each(['CosmosImageToVideoLatent', 'CosmosPredict2ImageToVideoLatent', 'LTXVImgToVideo'])(
    'parses dimensions from %s and reads the output fps independently of the conditioning node', type => {
      expect(parseComfy({ nodes: [
        { id: 1, type: 'LTXVConditioning', widgets_values: [25] },
        { id: 2, type, widgets_values: [768, 512, 97, 1] },
        { id: 3, type: 'SaveAnimatedWEBP', widgets_values: ['ComfyUI', 24, false, 90, 'default'] }
      ] })).toMatchObject({ width: 768, height: 512, frames: 97, fps: 24, unsupported: [] })
    }
  )
  it('keeps the three linked Wan camera output values distinct from each other and from stale widgets', () => {
    const source = {
      nodes: [
        { id: 1, type: 'WanCameraEmbedding', widgets_values: ['Zoom Out', 512, 384, 81, 1] },
        { id: 2, type: 'WanCameraImageToVideo', widgets_values: [832, 480, 33, 1],
          inputs: [{ name: 'width', link: 1 }, { name: 'height', link: 2 }, { name: 'length', link: 3 }] },
        { id: 3, type: 'SaveAnimatedWEBP', widgets_values: ['ComfyUI', 16, false, 90, 'default'] }
      ],
      links: [[1, 1, 1, 2, 0], [2, 1, 2, 2, 1], [3, 1, 3, 2, 2]]
    }
    expect(parseComfy(source)).toMatchObject({ width: 512, height: 384, frames: 81, fps: 16, unsupported: [] })
  })
  it('restores reusable camera parameters with safe limits and ignores third-party node fields', () => {
    const original = { mode:'i2v', model:'Wan', references:['start'], nodes: [{ type: 'unknown' }] }
    const file = {
      format: parameterFormat,

      title: '镜头',
      prompt: '新描述',
      negative: '负向',
      seconds: 8,
      ratio: '9:16',
      original
    }
    expect(readParameters(file)).toMatchObject({
      title: '镜头',
      seconds: 8,
      ratio: '9:16',
      flow: { prompt: '新描述', negative: '负向', nodes: [], references: ['start'] }
    })
    expect(() => readParameters({ ...file, seconds: 31 })).toThrow(/文件/)
    expect(() => readParameters({ ...file, original: { ...original, references: ['bad'] } })).toThrow(/文件/)
    expect(readParameters(api)).toBeUndefined()
  })
  it('reads LiteGraph links, ignores bypassed branches and reports unmatched nodes', () => {
    const flow = parseComfy(JSON.stringify(graph))
    expect(flow).toMatchObject({
      mode: 'flf',
      prompt: 'winter',
      negative: 'noise',
      model: 'wan.safetensors',
      width: 832,
      height: 480,
      references: ['start', 'end'],
      frames: 81,
      fps: 16,
      steps: 20,
      seed: '0',
      unsupported: ['CustomNode']
    })
    expect(flow.nodes).toHaveLength(9)
    expect(flow.nodes.find((x) => x.id === '5')?.inputs).toEqual(['1', '2', '3', '4'])
    expect(patchComfyPrompts(graph, 'summer', 'flicker')).toMatchObject({
      nodes: graph.nodes.map((n) =>
        n.id === 3
          ? { ...n, widgets_values: ['summer'] }
          : n.id === 4
            ? { ...n, widgets_values: ['flicker'] }
            : n
      )
    })
    expect(graph.nodes[2].widgets_values).toEqual(['winter'])
  })
  it('round-trips bare and wrapped API graphs with untouched extension fields', () => {
    const value = { prompt: api, extra_data: { a: 'b' } }
    expect(parseComfy(api)).toMatchObject({
      mode: 't2v',
      prompt: 'pan left',
      negative: 'blur',
      width: 1280,
      height: 720,
      fps: 24,
      frames: 121,
      steps: 32,
      seed: '18446744073709551615',
      model: 'demo.safetensors'
    })
    const edited = patchComfyPrompts(value, 'dolly zoom', '')
    expect(parseComfy(edited)).toMatchObject({ prompt: 'dolly zoom', negative: '' })
    expect(edited.extra_data).toEqual({ a: 'b' })
    expect(parseComfy(api).negative).toBe('blur')
  })
  it('expands subgraphs, connects outer edges and changes the instance prompt only', () => {
    const parsed = parseComfy(nested)
    expect(parsed).toMatchObject({
      mode: 'i2v',
      width: 1280,
      height: 720,
      frames: 121,
      fps: 24,
      prompt: 'fog'
    })
    expect(parsed.nodes.find((n) => n.id === 'b/11')?.inputs).toEqual(['a', 'b/10'])
    expect(parsed.nodes.find((n) => n.id === 'c')?.inputs).toEqual(['b/12'])
    const patched = patchComfyPrompts(nested, 'ocean', '')
    expect(patched.definitions).toEqual(nested.definitions)
    expect(parseComfy(patched).prompt).toBe('ocean')
  })
  it('does not guess when prompt sources are ambiguous or unavailable', () => {
    expect(() => patchComfyPrompts({ ...api, '8': api['2'] }, 'new', 'blur')).toThrow(/唯一定位/)
    expect(() => patchComfyPrompts(nested, 'fog', 'new')).toThrow(/唯一定位/)
    expect(() =>
      patchComfyPrompts(
        { ...api, '8': { class_type: 'KSampler', inputs: { negative: ['2', 0] } } },
        'new',
        'pan left'
      )
    ).toThrow(/唯一定位/)
  })
  it('refuses lossy JSON re-export for rounded 64-bit seeds or duplicate graph formats', () => {
    const rounded = JSON.stringify(api).replace('"18446744073709551615"', '18446744073709551615')
    expect(parseComfy(rounded).seed).toBeUndefined()
    expect(() => patchComfyPrompts(rounded, 'new', 'blur')).toThrow(/精度/)
    expect(() => patchComfyPrompts({ prompt: api, workflow: graph }, 'new', 'blur')).toThrow(/单独/)
  })
  it('does not evaluate expressions and handles disabled image sources and primitive switches', () => {
    const fetch = vi.fn()
    vi.stubGlobal('fetch', fetch)
    const parsed = parseComfy({
      nodes: [
        { id: 1, type: 'LoadImage', mode: 4 },
        {
          id: 2,
          type: 'Wan22ImageToVideoLatent',
          inputs: [
            { name: 'start_image', link: 1 },
            { name: 'length', link: 2 }
          ],
          widgets_values: [640, 640, 81]
        },
        { id: 3, type: 'ComfyMathExpression', widgets_values: ['fetch("https://example.org")'] },
        { id: 4, type: 'PrimitiveInt', widgets_values: [20] },
        { id: 5, type: 'ComfySwitchNode', inputs: [{ name: 'on_false', link: 3 }], widgets_values: [false] },
        {
          id: 6,
          type: 'KSampler',
          inputs: [{ name: 'steps', link: 4 }],
          widgets_values: [123, 'randomize', 4]
        }
      ],
      links: [
        [1, 1, 0, 2, 0],
        [2, 3, 0, 2, 1],
        [3, 4, 0, 5, 0],
        [4, 5, 0, 6, 0]
      ]
    })
    expect(parsed).toMatchObject({ mode: 't2v', references: [], steps: 20 })
    expect(parsed.frames).toBeUndefined()
    expect(fetch).not.toHaveBeenCalled()
  })
  it('rejects malformed, oversized and recursive inputs', async () => {
    expect(() => parseComfy('not json')).toThrow(/JSON/)
    expect(() => parseComfy({ name: 'unrelated' })).toThrow(/ComfyUI/)
    expect(() =>
      parseComfy({
        nodes: [{ id: 1, type: 'a' }],
        definitions: { subgraphs: [{ id: 'a', nodes: [{ id: 1, type: 'a' }] }] }
      })
    ).toThrow(/层级/)
    expect(() => parseComfy({ nodes: Array(1025).fill({}) })).toThrow(/节点/)
    await expect(readComfyFile(new File([' '.repeat(2097153)], 'large.json'))).rejects.toThrow(/2 MB/)
    const file = { name: 'graph.json', size: 200, text: async () => JSON.stringify(api) }
    expect((await readComfyFile(file as File)).prompt).toBe('pan left')
  })
})

describe('GitHub workflow transport', () => {
  const raw = 'https://raw.githubusercontent.com/owner/repo/main/project.json'
  it('preserves prompt sources separately from script instructions and model filenames', () => {
    const graph=parseComfy({nodes:[
      {id:1,type:'WanVideoTextEncodeCached',widgets_values:['text-model.safetensors','bf16','positive description from video','negative description from video','disabled',false,'gpu']},
      {id:2,type:'GeminiNodeV3',widgets_values:['write a script for three scenes']},
    ],links:[]})
    expect(graph.prompt).toBe('positive description from video')
    expect(graph.negative).toBe('negative description from video')
    expect(graph.excerpts?.map(row=>row.value)).toEqual(['positive description from video','write a script for three scenes'])
  })
  it('offers the source text unchanged for original downloads with large numeric seeds', async () => {
    const content=JSON.stringify(api,null,2).replace(/"pan left"/,'"pan left","seed":1234567890123456789')
    vi.stubGlobal('fetch', vi.fn().mockImplementation(() => new Response(content)))
    const receive=vi.fn()
    await fetchComfySource(raw,undefined,receive)
    const reader=new FileReader()
    const actual=new Promise(resolve=>{reader.onload=()=>resolve(reader.result)})
    reader.readAsText(receive.mock.calls[0][0])
    expect(await actual).toBe(content)
  })
  it('fetches only public raw files without credentials, redirects or a referrer', async () => {
    const fetch = vi.fn().mockImplementation(() => Response.json(api))
    vi.stubGlobal('fetch', fetch)
    expect((await fetchComfy('https://github.com/owner/repo/blob/main/project.json')).prompt).toBe('pan left')
    expect(await fetchComfySource(raw)).toEqual(api)
    expect(fetch).toHaveBeenCalledWith(
      raw,
      expect.objectContaining({ credentials: 'omit', redirect: 'error', referrerPolicy: 'no-referrer' })
    )
  })
  it('rejects invalid hosts, ports, auth, traversal, tokens and pre-cancelled requests before fetching', async () => {
    const fetch = vi.fn()
    vi.stubGlobal('fetch', fetch)
    for (const url of [
      raw.replace('https', 'http'),
      raw.replace('.com', '.com.evil.com'),
      raw.replace('.com', '.com:3128'),
      raw.replace('raw.', 'user:pass@raw.'),
      raw + '?secret=abc',
      raw + '#hash',
      raw.replace('main', '%2e%2e'),
      raw.replace('main', 'foo%2F..'),
      raw + '.html',
      'https://github.com/owner/repo/tree/main/project.json'
    ]) {
      await expect(fetchComfy(url)).rejects.toThrow(/GitHub/)
    }
    const controller = new AbortController()
    controller.abort()
    await expect(fetchComfy(raw, controller.signal)).rejects.toMatchObject({ name: 'AbortError' })
    expect(fetch).not.toHaveBeenCalled()
  })
  it('limits both streaming and declared byte sizes and times out', async () => {
    const fetch = vi
      .fn()
      .mockResolvedValueOnce(new Response('small', { headers: { 'Content-Length': '3200000' } }))
      .mockResolvedValueOnce(new Response(new Uint8Array(2097153)))
      .mockImplementationOnce(
        (_: string, init: RequestInit) =>
          new Promise((_, reject) =>
            init.signal?.addEventListener('abort', () => reject(new Error('timeout')))
          )
      )
    vi.stubGlobal('fetch', fetch)
    await expect(fetchComfy(raw)).rejects.toThrow(/2 MB/)
    await expect(fetchComfy(raw)).rejects.toThrow(/2 MB/)
    vi.useFakeTimers()
    const timeout = expect(fetchComfy(raw)).rejects.toThrow(/超时/)
    await vi.advanceTimersByTimeAsync(15001)
    await timeout
  })
})
