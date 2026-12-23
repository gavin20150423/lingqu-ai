import { describe, expect, it } from 'vitest'
import type { PlazaModel } from '@/api/modelPlaza'
import { apiGuide } from '../apiGuide'

const origin = 'https://example.org'
function guide(name: string, platform: string, configured = '', group = platform) {
  const model: PlazaModel = { name, platform, pricing: null, official_pricing: null }
  return apiGuide(model, { platform: group }, configured, origin)
}

describe('模型中心接入示例', () => {
  it('保留公开 ID 和网关前缀，去重版本路径，排除 URL 参数和内嵌身份信息', () => {
    const result = guide('public/model.v2', 'deepseek', 'https://api.example.org/public/v1/?token=private#value')
    expect(result.endpoint).toBe('https://api.example.org/public/v1/chat/completions')
    expect(result.code).toContain('"model": "public/model.v2"')
    expect(result.code).toContain('Authorization: Bearer $API_KEY')
    expect(result.code).not.toContain('private')
    expect(guide('model', 'openai', 'https://user:private@api.example.org').endpoint).toBe(origin + '/v1/chat/completions')
  })

  it('对模型名和 URL 中的单引号执行 Bash 字面量转义', () => {
    const result = guide("a'$(whoami)'b", 'openai', "/a'b")
    expect(result.code).toContain(String.raw`a'\''$(whoami)'\''b`)
    expect(result.code).toContain(String.raw`/a'\''b/v1/chat/completions`)
  })

  it.each([
    ['anthropic', 'claude-sonnet', '/v1/messages', 'anthropic-version'],
    ['gemini', 'gemini-3-pro-image', '/v1beta/models/gemini-3-pro-image:generateContent', 'responseModalities'],
    ['openai', 'text-embedding-3-large', '/v1/embeddings', '"input"'],
    ['openai', 'gemini-3-pro-image', '/v1/images/generations', '"prompt"'],
    ['grok', 'grok-imagine-edit', '/v1/images/edits', 'image_url'],
    ['openai', 'doubao-seedance-2.0', '/v1/contents/generations/tasks', '"content"'],
    ['xiaoapi', 'doubao-seedance-2.0', '/v1/videos/generations', 'Idempotency-Key: $REQUEST_ID'],
    ['grok', 'grok-imagine-video', '/v1/videos/generations', '"prompt"']
  ])('根据 %s 分组选择 %s 的协议', (platform, id, path, marker) => {
    const result = guide(id, platform)
    expect(result.endpoint).toBe(origin + path)
    expect(result.code).toContain(marker)
    expect(result.method).toBe('POST')
  })

  it('合成分组使用模型对应协议，不为未知协议伪造请求', () => {
    expect(guide('claude', 'anthropic', '', 'composite').endpoint).toBe(origin + '/v1/messages')
    for (const result of [
      guide('gpt-4o-realtime', 'openai'), guide('sora-2', 'openai'), guide('model', 'custom'),
      guide('model?injected', 'gemini'), guide('whisper-1', 'openai'), guide('flux-1', 'openai')
    ]) {
      expect(result.method).toBe('GET')
      expect(result.endpoint).toBe(origin + '/v1/models')
      expect(result.code).not.toContain('--data')
    }
  })
})
