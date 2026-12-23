import { beforeEach, describe, expect, it, vi } from 'vitest'

const { post } = vi.hoisted(() => ({ post: vi.fn() }))
vi.mock('@/api/client', () => ({ apiClient: { post } }))

import { testAccount } from '@/api/admin/accounts'

describe('admin account connection test', () => {
  beforeEach(() => {
    post.mockReset()
  })

  it.each([true, false])('keeps legacy JSON responses with success=%s', async (success) => {
    const data = { success, message: 'Probe result', latency_ms: 42 }
    post.mockResolvedValueOnce({ data })

    await expect(testAccount(17)).resolves.toEqual(data)
    expect(post).toHaveBeenCalledWith('/admin/accounts/17/test')
  })

  it('reads the video model probe message and requires explicit completion', async () => {
    post.mockResolvedValueOnce({
      data: 'data: {"type":"test_start","model":"public-video"}\n\n' +
        'data: {"type":"content","text":"Connected; 2 video models available"}\n\n' +
        'data: {"type":"test_complete","success":true}\n\n'
    })

    await expect(testAccount(17)).resolves.toEqual({
      success: true,
      message: 'Connected; 2 video models available'
    })
  })

  it('supports CRLF, comments and multiple data lines', async () => {
    post.mockResolvedValueOnce({
      data: ': keepalive\r\n\r\ndata: {"type":"content",\r\ndata: "text":"OK"}\r\n\r\n' +
        'data:{"type":"test_complete","success":true}\r\n\r\n'
    })

    await expect(testAccount(17)).resolves.toEqual({ success: true, message: 'OK' })
  })

  it('gives errors precedence over a success event, even on HTTP 200', async () => {
    post.mockResolvedValueOnce({
      data: 'data: {"type":"test_complete","success":true}\n\n' +
        'data: {"type":"error","error":"API returned 403"}\n\n'
    })

    await expect(testAccount(17)).resolves.toEqual({ success: false, message: 'API returned 403' })
  })

  it.each([
    '',
    'data: {"type":"content","text":"Connected"}\n\n',
    'data: [DONE]\n\n',
    'data: {"type":"test_complete","success":false}\n\n',
    'data: {"type":"test_complete","success":"true"}\n\n',
    'data: {"type":"test_complete"}\n\n',
    'data: {"type":"test_complete","success":tr',
    'data: null\n\n',
    null,
    { success: 'false' }
  ])('fails closed on incomplete or invalid response %#', async (data) => {
    post.mockResolvedValueOnce({ data })
    await expect(testAccount(17)).resolves.toEqual({ success: false, message: '' })
  })

  it('preserves HTTP client rejections', async () => {
    post.mockRejectedValueOnce(new Error('Network error'))
    await expect(testAccount(17)).rejects.toThrow('Network error')
  })
})
