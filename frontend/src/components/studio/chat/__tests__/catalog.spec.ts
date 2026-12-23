import { describe, expect, it } from 'vitest'
import { canSetReasoning, isChatModel, reasoningLevels } from '../catalog'

describe('chat model selection', () => {
  it('limits choices by model capability and account group', () => {
    expect(reasoningLevels('gpt-6.2-sol')).toEqual(['low','medium','high','xhigh','max'])
    expect(reasoningLevels('gpt-5.6-terra','medium')).toEqual(['low','medium'])
    expect(reasoningLevels('gpt-5.3-codex')).not.toContain('max')
    expect(reasoningLevels('o3-mini')).toEqual(['low','medium','high'])
    expect(reasoningLevels('gpt-4o')).toEqual([])
    expect(reasoningLevels('gpt-6.3-astra','none')).toEqual([])
  })
  it.each([
    '', '   ', 'codex-auto-review', 'openai/CODEX_AUTO_REVIEW', 'api:Codex Auto Review',
    'gpt-5.6-sol-openai-compact', 'gpt-5.6-terra-openai-compact',
    ' route/openai/GPT_6.2_sol__OPENAI_COMPACT ', 'gpt-image-2', 'openai/GPT_IMAGE_1.5',
  ])('omits %j from chat and its reasoning menu', (id) => {
    expect(isChatModel(id)).toBe(false)
    expect(canSetReasoning(id)).toBe(false)
  })

  it.each([
    'gpt-5', 'gpt-5.6-sol', 'gpt-5.6-terra', 'gpt-6', 'gpt-6.3-astra', 'OpenAI/GPT_6.2_SOL',
    'gpt-5.3-codex-spark', 'codex-mini-latest', 'openai:o1', 'o3-mini', 'o4-mini',
  ])('keeps %j available with adjustable reasoning', (id) => {
    expect(isChatModel(id)).toBe(true)
    expect(canSetReasoning(id)).toBe(true)
  })

  it.each([
    'gpt-4o', 'gpt-4.1-mini', 'o1-preview', 'o1-mini', 'gpt-oss-120b',
    'claude-opus-4-6', 'deepseek-reasoner', 'vendor/qwen-compact', 'my-codex-helper',
  ])('keeps %j visible without offering unsupported effort settings', (id) => {
    expect(isChatModel(id)).toBe(true)
    expect(canSetReasoning(id)).toBe(false)
  })
})
