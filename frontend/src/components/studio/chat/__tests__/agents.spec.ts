import { describe, expect, it } from 'vitest'
import { categoryTheme, customCard, findAgents, nameError, presets } from '../agents/catalog'
import { categories } from '../agents/types'

describe('agent presets', () => {
  it('has 64 distinct presets in eight equally sized categories', () => {
    expect(presets).toHaveLength(64)
    expect(presets.every(Boolean)).toBe(true)
    expect(new Set(presets.map(card => card.id)).size).toBe(64)
    expect(new Set(presets.map(card => card.name.trim().toLowerCase())).size).toBe(64)
    expect(new Set(categories).size).toBe(8)
    for (const category of categories) {
      expect(presets.filter(card => card.category === category), category).toHaveLength(8)
      expect(categoryTheme[category].icon).toBeTruthy()
      expect(categoryTheme[category].color).toBeTruthy()
    }
  })

  it('provides all fields needed to browse, preview and apply each preset', () => {
    for (const card of presets) {
      expect(card.id).not.toMatch(/^custom:/)
      for (const field of ['id', 'name', 'icon', 'summary', 'example', 'prompt', 'keywords'] as const) {
        expect(card[field]?.trim(), card.id + '.' + field).toBeTruthy()
      }
    }
  })
})

describe('agent discovery', () => {
  const saved = customCard({ name: '报表助手', prompt: '整理每月 SQL 查询结果。' })
  const cards = [...presets, saved]

  it('matches all terms across fields, independent of case and whitespace', () => {
    const results = findAgents(cards, '数据分析', '  mysql\t窗口函数  复购率\n', [])
    expect(results.map(card => card.id)).toContain('data-sql')
    expect(findAgents(cards, '写作表达', 'mysql 窗口函数 复购率', [])).toEqual([])
    expect(findAgents(cards, '数据分析', 'MySQL 不存在的检索词', [])).toEqual([])
  })

  it('prioritizes name matches without reordering the original collection', () => {
    const named = customCard({ name: 'SQL 顾问', prompt: '编写业务查询。' })
    const local = [saved, named]
    expect(findAgents(local, '全部', 'sql', [])).toEqual([named, saved])
    expect(findAgents(local, '全部', '  ', [])).toEqual([saved, named])
    expect(local).toEqual([saved, named])
  })

  it('intersects favorites with search and skips deleted favorites', () => {
    const favorites = ['data-sql', saved.id, 'custom:已删除']
    const results = findAgents(cards, '收藏', '', favorites)
    expect(results.map(card => card.id)).toEqual(['data-sql', saved.id])
    expect(findAgents(cards, '收藏', '每月 sql', favorites)).toContainEqual(saved)
    expect(findAgents(cards, '收藏', '整理每月', favorites)).toEqual([saved])
    expect(findAgents(cards, '收藏', '', [])).toEqual([])
    expect(findAgents(cards, '自定义', '', [])).toEqual([saved])
  })
})

describe('custom agents', () => {
  const local = customCard({ name: 'My Agent', prompt: '第一行\n  第二行\t' + '细节'.repeat(50) })
  const cards = [...presets, local]

  it('keeps the full saved prompt and creates a compact single-line preview', () => {
    expect(local).toMatchObject({ id: 'custom:My Agent', category: '自定义', name: 'My Agent' })
    expect(local.summary).toBe(('第一行 第二行 ' + '细节'.repeat(50)).slice(0, 65))
    expect(local.prompt).toBe('第一行\n  第二行\t' + '细节'.repeat(50))
  })

  it('checks the trimmed name and the 24-character limit', () => {
    expect(nameError(' \t ', cards)).toBeTruthy()
    expect(nameError('  ' + '名'.repeat(24) + '  ', cards)).toBe('')
    expect(nameError('名'.repeat(25), cards)).toBeTruthy()
  })

  it('rejects collisions with presets and saved agents but permits editing the same agent', () => {
    expect(nameError(' 开发工程师 ', cards)).toBeTruthy()
    expect(nameError(' my AGENT ', cards)).toBeTruthy()
    expect(nameError(' my AGENT ', cards, local.id)).toBe('')
    expect(nameError('新助手', cards, local.id)).toBe('')
    expect(nameError(' 开发工程师 ', cards, local.id)).toBeTruthy()
  })
})
