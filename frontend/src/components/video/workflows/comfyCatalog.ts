import type { ComfyWorkflow } from './comfy'
import { ratios } from './plan'

export const parameterFormat = 'lingqu.comfy.v1'
export function readParameters(data: unknown) {
  if (!data || typeof data !== 'object' || !('format' in data) || data.format !== parameterFormat) return
  const file = data as Record<string, unknown>
  const original = file.original as ComfyWorkflow | undefined
  const seconds = file.seconds
  const ratio = file.ratio
  if (
    !original ||
    typeof original !== 'object' ||
    typeof file.title !== 'string' ||
    file.title.length > 255 ||
    typeof seconds !== 'number' ||
    !Number.isInteger(seconds) ||
    seconds < 1 ||
    seconds > 30 ||
    typeof ratio !== 'string' ||
    !ratios.includes(ratio) ||
    typeof original.mode !== 'string' ||
    !['t2v', 'i2v', 'flf', 'v2v', 'audio', 'unknown'].includes(original.mode) ||
    typeof original.model !== 'string' ||
    original.model.length > 240 ||
    typeof file.prompt !== 'string' ||
    file.prompt.length > 12000 ||
    typeof file.negative !== 'string' ||
    file.negative.length > 12000 ||
    (original.seed !== undefined &&
      (typeof original.seed !== 'string' || !/^-?\d{1,20}$/.test(original.seed))) ||
    !Array.isArray(original.references) ||
    original.references.length > 5 ||
    !original.references.every((ref) => ['image', 'start', 'end', 'video', 'audio'].includes(ref)) ||
    [original.frames, original.fps, original.width, original.height, original.steps].some(
      (value) =>
        value !== undefined &&
        (typeof value !== 'number' || !Number.isFinite(value) || value <= 0 || value > 1_000_000)
    )
  ) {
    throw Error('参数文件格式有误，请重新导出。')
  }
  const { mode, model, seed, steps, frames, fps, width, height, references } = original
  const flow: ComfyWorkflow = {
    mode,
    model,
    seed,
    steps,
    frames,
    fps,
    width,
    height,
    references,
    prompt: file.prompt,
    negative: file.negative,
    nodes: [],
    unsupported: [],
    warnings: []
  }
  return { title: file.title, seconds, ratio, flow }
}
