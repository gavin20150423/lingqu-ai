import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import VideoEditor from '../VideoEditor.vue'
import { newProject, type Project } from '../timeline'

const mocks = vi.hoisted(() => ({
  readDraft: vi.fn(),
  readMedia: vi.fn(),
  saveDraft: vi.fn()
}))
vi.mock('../media', () => ({
  ...mocks,
  deleteDraft: vi.fn(),
  drawWatermark: vi.fn(),
  validateMusic: vi.fn()
}))
vi.mock('../render', () => ({ supported: () => true, exportProject: vi.fn() }))

const image = new Blob(['test'], { type: 'image/png' })
const rows = [
  { name: '远山', blob: image, caption: '黎明之前', motion: 'fade' as const, seconds: 2 },
  { name: '雪峰', blob: image, caption: '第一缕光', motion: 'zoomIn' as const, seconds: 6 }
]
function clip(blob: Blob, name: string) {
  return {
    blob, name, id: crypto.randomUUID(), start: 0, end: 4, speed: 1, volume: 1,
    caption: '', image: true, length: 30, thumbnail: '', flip: false, fill: false
  }
}

describe('editor workflow transfer', () => {
  beforeEach(() => {
    vi.resetAllMocks()
    vi.stubGlobal('URL', class extends URL {
      static createObjectURL = vi.fn(() => 'blob:test')
      static revokeObjectURL = vi.fn()
    })
    mocks.readMedia.mockImplementation(clip)
  })
  afterEach(() => vi.unstubAllGlobals())

  it('imports all frames with their settings and reverses the entire operation in one step', async () => {
    const editor = mount(VideoEditor, { props: { owner: 7 } })
    expect(await editor.vm.importSequence(rows, '9:16')).toBe(true)
    expect(editor.findAll('.media-item')).toHaveLength(2)
    await editor.get('button[aria-label="撤销"]').trigger('click')
    expect(editor.findAll('.media-item')).toHaveLength(0)
    expect(editor.get('.ratios button[aria-pressed="true"]').text()).toBe('16:9')
    await editor.get('button[aria-label="重做"]').trigger('click')
    await editor.findAll('.actions .subtle').find(el => el.text() === '保存草稿')!.trigger('click')
    expect(mocks.saveDraft).toHaveBeenCalledWith(7, expect.objectContaining({
      ratio: '9:16',
      clips: rows.map(row => expect.objectContaining({
        name: row.name, motion: row.motion, caption: row.caption, end: row.seconds, fill: true
      }))
    }))
    editor.unmount()
  })

  it('waits for restoration, appends after a draft and preserves its aspect ratio', async () => {
    let resolve!: (project: Project) => void
    mocks.readDraft.mockReturnValueOnce(new Promise<Project>(done => { resolve = done }))
    const editor = mount(VideoEditor, { props: { owner: 7 } })
    const transfer = editor.vm.importSequence(rows, '9:16')
    await flushPromises()
    expect(mocks.readMedia).not.toHaveBeenCalled()
    resolve({ ...newProject(), ratio: '4:3', clips: [clip(image, '原图')] })
    expect(await transfer).toBe(true)
    expect(editor.findAll('.media-item b').map(el => el.text())).toEqual(['原图', '远山', '雪峰'])
    await editor.get('.tabs button').trigger('click')
    expect(editor.get('.ratios button[aria-pressed="true"]').text()).toBe('4:3')
    await editor.get('button[aria-label="撤销"]').trigger('click')
    expect(editor.get('.media-item b').text()).toBe('原图')
    expect(editor.vm.dirty).toBe(false)
    editor.unmount()
  })

  it('aborts the batch without history changes if any image is unreadable or timing is invalid', async () => {
    const editor = mount(VideoEditor, { props: { owner: 7 } })
    mocks.readMedia.mockResolvedValueOnce(clip(image, '有效')).mockRejectedValueOnce(Error('decode'))
    expect(await editor.vm.importSequence(rows, '1:1')).toBe(false)
    expect(editor.get('.problem').text()).toContain('镜头 2')
    expect(await editor.vm.importSequence([{ ...rows[0], seconds: 31 }], '1:1')).toBe(false)
    expect(await editor.vm.importSequence(rows, 'invalid')).toBe(false)
    expect(await editor.vm.importSequence([], '1:1')).toBe(false)
    expect(editor.findAll('.media-item')).toHaveLength(0)
    expect(editor.get('button[aria-label="撤销"]').attributes('disabled')).toBeDefined()
    editor.unmount()
  })

  it('never appends an in-flight import after switching accounts', async () => {
    let resolve!: (value: ReturnType<typeof clip>) => void
    mocks.readMedia.mockReturnValueOnce(new Promise(done => { resolve = done }))
    const editor = mount(VideoEditor, { props: { owner: 7 } })
    const transfer = editor.vm.importSequence(rows, '1:1')
    await flushPromises()
    await editor.setProps({ owner: 8 })
    resolve(clip(image, '原账号图片'))
    expect(await transfer).toBe(false)
    expect(editor.findAll('.media-item')).toHaveLength(0)
    editor.unmount()
  })
})
