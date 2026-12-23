import { describe, expect, it } from 'vitest'
import {
  arrange,
  captions,
  clock,
  dimensions,
  duration,
  fitRect,
  motionAt,
  newProject,
  reorder,
  split,
  type Clip
} from '../timeline'

function makeClip(id: string): Clip {
  return {
    id,
    blob: new Blob(),
    name: id,
    thumbnail: '',
    image: false,
    length: 10,
    start: 1,
    end: 9,
    speed: 2,
    volume: 0.8,
    caption: '',
    flip: false,
    fill: false
  }
}

describe('video editor timeline', () => {
  it('splits in playback seconds while preserving source positions and clip options', () => {
    const original = makeClip('a')
    const result = split([original], 0, 1.25, 'b')
    expect(result.map((clip) => [clip.id, clip.start, clip.end])).toEqual([
      ['a', 1, 3.5],
      ['b', 3.5, 9]
    ])
    expect(result.map(duration)).toEqual([1.25, 2.75])
    expect(result[1].volume).toBe(0.8)
    expect(original.end).toBe(9)
    expect(split(result, 1, 2.74, 'c')).toBe(result)
  })
  it('gives each half of a split still its own editable duration', () => {
    const original = { ...makeClip('a'), image: true, start: 0, end: 4, speed: 1 }
    const halves = split([original], 0, 1.2, 'b')
    expect(halves.map((clip) => [clip.start, clip.end])).toEqual([
      [0, 1.2],
      [0, 2.8]
    ])
  })
  it('reorders without mutating previous drafts and recomputes offsets', () => {
    const clips = [makeClip('a'), { ...makeClip('b'), speed: 1 }, makeClip('c')]
    const result = reorder(clips, 1, 0)
    expect(arrange(result).map((row) => [row.clip.id, row.start, row.end])).toEqual([
      ['b', 0, 8],
      ['a', 8, 12],
      ['c', 12, 16]
    ])
    expect(clips[0].id).toBe('a')
    expect(reorder(clips, 0, -1)).toBe(clips)
  })
  it('exports captions at the right offsets when earlier clips have no subtitle', () => {
    const clips = [
      makeClip('a'),
      { ...makeClip('b'), caption: '字幕' },
      { ...makeClip('c'), caption: '结束' }
    ]
    expect(captions(clips)).toBe(
      '1\n00:00:04,000 --> 00:00:08,000\n字幕\n\n2\n00:00:08,000 --> 00:00:12,000\n结束'
    )
    expect(clock(65.8)).toBe('01:05.80')
  })
  it('matches motion and opacity at the start, middle and end of a clip', () => {
    expect(motionAt('zoomIn', 0).scale).toBe(1)
    expect(motionAt('zoomIn', 0.5).scale).toBeCloseTo(1.1)
    expect(motionAt('zoomOut', 0).scale).toBeCloseTo(1.2)
    expect(motionAt('fade', 0.075).opacity).toBeCloseTo(0.5)
    expect(motionAt('fade', 0.5).opacity).toBe(1)
    expect(motionAt('fade', 1.02).opacity).toBe(0)
  })
  it('keeps both output dimensions even and centers contain and cover crops', () => {
    expect(dimensions(newProject())).toEqual({ width: 1280, height: 720 })
    expect(dimensions({ ...newProject(), ratio: '9:16', size: 1080 })).toEqual({ width: 1080, height: 1920 })
    expect(dimensions({ ...newProject(), ratio: '16:9', size: 480 }).width % 2).toBe(0)
    expect(fitRect(100, 100, 200, 100, false)).toEqual({ x: 0, y: 25, w: 100, h: 50 })
    expect(fitRect(100, 100, 200, 100, true)).toEqual({ x: -50, y: 0, w: 200, h: 100 })
  })
})
