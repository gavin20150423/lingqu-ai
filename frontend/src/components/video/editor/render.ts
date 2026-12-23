import { arrange, dimensions, fitRect, motionAt, type Clip, type Project } from './timeline'
import { drawWatermark } from './media'
import type { IClip } from '@webav/av-cliper'

const microseconds = (seconds: number) => Math.round(seconds * 1_000_000)

export function supported() {
  return (
    window.isSecureContext &&
    'VideoEncoder' in window &&
    'AudioEncoder' in window &&
    'OffscreenCanvas' in window &&
    !!navigator.storage?.getDirectory
  )
}

type Engine = typeof import('@webav/av-cliper')

async function readClip(engine: Engine, item: Clip): Promise<IClip> {
  if (item.image) return new engine.ImgClip(await createImageBitmap(item.blob))
  const clip = new engine.MP4Clip(item.blob.stream(), {
    audio: item.volume ? { volume: item.volume } : false
  })
  try {
    const meta = await clip.ready
    if (!meta.width || !meta.height) throw Error('视频文件没有画面')
    if (item.start <= 0) return clip
    const [head, tail] = await clip.split(microseconds(item.start))
    head.destroy()
    clip.destroy()
    return tail
  } catch (error) {
    clip.destroy()
    throw error
  }
}

// Keep the same timeline clock for source trims, playback rates, captions and music.
// WebAV durations and offsets are in microseconds, UI trim fields are in seconds.
export async function exportProject(
  project: Project,
  signal: AbortSignal,
  report: (progress: number) => void
) {
  if (!supported()) throw Error('请在 HTTPS 或本机地址用新版 Chrome 或 Edge 导出。')
  const engine = await import('@webav/av-cliper')
  const { width, height } = dimensions(project)
  const opts = {
    width,
    height,
    bgColor: project.background,
    fps: project.fps,
    bitrate: Math.round(width * height * 4.5)
  }
  if (!(await engine.Combinator.isSupported(opts))) {
    throw Error('此浏览器不支持当前 MP4 编码设置，请尝试较低的分辨率或使用新版 Chrome。')
  }
  const rows = arrange(project.clips)
  const maxTime = microseconds(rows[rows.length - 1].end)
  const frameTime = Math.round(1_000_000 / project.fps)
  const mixer = new engine.Combinator(opts)
  const abort = () => mixer.destroy()
  signal.addEventListener('abort', abort, { once: true })
  async function add(source: IClip, offset: number, duration: number, layer: number, item?: Clip) {
    const sprite = new engine.OffscreenSprite(source)
    try {
      await sprite.ready
      signal.throwIfAborted()
      sprite.time = { offset, duration, playbackRate: item?.speed ?? 1 }
      sprite.zIndex = layer
      if (item) {
        const { width: w, height: h } = source.meta
        Object.assign(sprite.rect, fitRect(width, height, w, h, item.fill))
        if (item.flip) sprite.flip = 'horizontal'
        if (item.motion && item.motion !== 'none') {
          const keyframe = (fraction: number) => {
            const { scale, opacity } = motionAt(item.motion, fraction)
            const w = sprite.rect.w * scale,
              h = sprite.rect.h * scale
            return { x: (width - w) / 2, y: (height - h) / 2, w, h, opacity }
          }
          sprite.setAnimation(
            {
              from: keyframe(0),
              '15%': keyframe(0.15),
              '85%': keyframe(0.85),
              to: keyframe(1)
            },
            { duration: microseconds(item.end - item.start), iterCount: 1 }
          )
        }
      }
      await mixer.addSprite(sprite)
    } finally {
      // Combinator owns a clone of each added sprite.
      sprite.destroy()
    }
  }
  try {
    for (const { clip, start, end, index } of rows) {
      signal.throwIfAborted()
      // WebAV 1.2.8 retires a sprite *after* drawing its first out-of-range frame.
      // Retire it on the final in-range frame to prevent bleed into the next clip.
      const visible = microseconds(end) - microseconds(start)
      const lifetime = index === rows.length - 1 ? visible : Math.max(1, visible - frameTime - 1)
      await add(await readClip(engine, clip), microseconds(start), lifetime, index, clip)
      report(((index + 1) / rows.length) * 0.12)
    }
    const captions = rows
      .filter((row) => row.clip.caption.trim())
      .map((row) => ({
        start: microseconds(row.start),
        end: microseconds(row.end) - 1,
        text: row.clip.caption.trim()
      }))
    if (captions.length) {
      const subs = new engine.EmbedSubtitlesClip(captions, {
        videoWidth: width,
        videoHeight: height,
        bottomOffset: Math.round(height * 0.08),
        fontFamily: 'sans-serif',
        fontWeight: 600,
        color: project.fontColor,
        fontSize: Math.round((Math.min(width, height) * project.fontSize) / 100)
      })
      await add(subs, 0, maxTime, rows.length)
    }
    if (project.watermark.trim() && project.opacity) {
      const canvas = document.createElement('canvas')
      drawWatermark(canvas, project)
      await add(new engine.ImgClip(await createImageBitmap(canvas)), 0, maxTime, rows.length + 1)
    }
    if (project.music?.volume) {
      const music = new engine.AudioClip(project.music.blob.stream(), { loop: project.music.loop })
      // Apply gain just once. A WebAV audio clone can share the source PCM buffers.
      await music.ready
      for (const channel of new Set(music.getPCMData())) {
        for (let i = 0; i < channel.length; i++) channel[i] *= project.music.volume
      }
      await add(music, 0, maxTime, rows.length + 2)
    }
    signal.throwIfAborted()
    mixer.on('OutputProgress', (n) => report(0.12 + n * 0.88))
    // Its frame loop includes maxTime and starts at t=0. Round to the nearest frame.
    const result = await new Response(mixer.output({ maxTime: maxTime - Math.floor(frameTime / 2) })).blob()
    signal.throwIfAborted()
    if (!result.size) throw Error('导出未完成，请检查片段并重试。')
    return new Blob([result], { type: 'video/mp4' })
  } finally {
    signal.removeEventListener('abort', abort)
    mixer.destroy()
  }
}
