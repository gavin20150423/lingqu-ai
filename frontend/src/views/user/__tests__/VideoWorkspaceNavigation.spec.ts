import { readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'
import shellSource from '@/components/layout/StudioShell.vue?raw'
import layoutSource from '@/constants/userMenu.ts?raw'
import routerSource from '@/router/index.ts?raw'
import studioSource from '../VideoStudioView.vue?raw'
import generatorSource from '@/components/video/generator/VideoGenerator.vue?raw'
import historySource from '../VideoHistoryView.vue?raw'
import docsSource from '../VideoAPIDocsView.vue?raw'
import librarySource from '@/components/video/history/TaskLibrary.vue?raw'
import inspectorSource from '@/components/video/history/TaskInspector.vue?raw'
import apiSource from '@/api/videoHistory.ts?raw'
import referenceSource from '@/components/video/videoApiReference.ts?raw'
import tabsSource from '@/components/video/VideoWorkspaceTabs.vue?raw'

const testDirectory = dirname(fileURLToPath(import.meta.url))
const themeSource = readFileSync(resolve(testDirectory, '../../../styles/studio-pages.css'), 'utf8')

describe('video user workspace navigation', () => {
  it('keeps one video workspace entry directly after the image workshop', () => {
    const expectedOrder = /path: '\/images'[\s\S]*?path: '\/videos'[\s\S]*?path: '\/monitor'/g
    expect(layoutSource.match(expectedOrder)).toHaveLength(1)
    expect(layoutSource.match(/label: '视频创作', icon: 'play'/g)).toHaveLength(1)
    expect(layoutSource).not.toContain("path: '/ai-creation'")
    expect(layoutSource).toContain("label: '智能体'")
    expect(layoutSource).toContain("label: '图像创作'")
    expect(shellSource).toContain("if (route.path === '/videos/history') return '历史任务'")
  })

  it('registers authenticated user routes for all three pages', () => {
    expect(routerSource).toMatch(/path: '\/videos'[\s\S]*?requiresAuth: true[\s\S]*?requiresAdmin: false/)
    expect(routerSource).toMatch(/path: '\/videos\/history'[\s\S]*?requiresAuth: true[\s\S]*?requiresAdmin: false/)
    expect(routerSource).toMatch(/path: '\/docs\/video-api'[\s\S]*?requiresAuth: true[\s\S]*?requiresAdmin: false/)
  })

  it('uses the user workspace shell, shared tabs and current platform origin', () => {
    expect(studioSource).toMatch(/<template>\s*<UserWorkspaceLayout hide-announcement>/)
    expect(historySource).toMatch(/<template>\s*<UserWorkspaceLayout hide-announcement>/)
    expect(docsSource).toMatch(/<template>\s*<UserWorkspaceLayout hide-announcement>/)
    expect(studioSource).toContain('<VideoGenerator ')
    expect(studioSource).toContain('<Storyboard ')
    expect(studioSource).toContain('<VideoEditor ')
    expect(studioSource).toContain('<VideoWorkspaceNav ')
    expect(tabsSource).toContain('to="/videos/history"')
    expect(tabsSource).toContain('to="/docs/video-api"')
    expect(inspectorSource).toContain('title="加入剪辑"')
    expect(historySource).toContain('<VideoWorkspaceNav active="history"')
    expect(docsSource).toContain('<VideoWorkspaceNav active="docs"')
    expect(docsSource).toContain('window.location.origin')
    expect(docsSource).not.toContain('sub2.pokexiao.com')
    expect(docsSource).not.toMatch(/XiaoAPI|原生协议|seedance-2\.0|"audio": true/)
    expect(referenceSource).toContain('YOUR_MODEL_ID')
    expect(referenceSource).toContain('max_references')
  })

  it('keeps studio layout rules outside scoped page styles', () => {
    expect(studioSource).not.toContain(':global(.user-workspace')
    expect(docsSource).not.toContain(':global(.user-workspace')
    expect(themeSource).not.toContain('.video-workspace-tabs')
  })

  it('keeps the Key above a directly visible model matrix', () => {
    expect(generatorSource.indexOf('class="video-key-bar"')).toBeLessThan(generatorSource.indexOf('class="video-model-shelf"'))
    expect(generatorSource).toContain('class="video-model-grid"')
    expect(generatorSource).toContain('role="radiogroup"')
    expect(generatorSource).toContain('class="video-model-card"')
    expect(generatorSource).not.toContain('role="combobox"')
    expect(generatorSource).not.toContain('class="video-model-menu"')
    expect(generatorSource).not.toContain('aria-label="最近任务"')
  })

  it('moves jobs to history and warns that output is not permanent storage', () => {
    expect(librarySource).toContain('videoHistory.list(')
    expect(apiSource).toContain("'/video/history'")
    expect(inspectorSource).toContain('videoHistory.result(')
    expect(inspectorSource).not.toContain('videoHistory.content(')
    expect(inspectorSource).toContain('成片保留24小时')
    expect(inspectorSource).not.toMatch(/上游|渠道|供应商|直链/)
    expect(librarySource).not.toMatch(/上游|渠道|供应商|直链/)
    expect(inspectorSource).toContain('请及时下载')
    expect(referenceSource).toMatch(/24\s*小时内下载或保存到素材库/)
  })

  it('shows model limits before generation and includes the task inspector', () => {
    expect(generatorSource).toContain('模型限制与素材要求')
    expect(generatorSource).toContain('selectedCapability.maxReferences.image')
    expect(generatorSource).toContain('selectedCapability.maxReferences.video')
    expect(generatorSource).toContain('selectedCapability.maxReferences.audio')
    expect(generatorSource).toContain('!selectedCapability.supportsUploads')
    expect(generatorSource).toContain('请从素材库引用，或使用外部 HTTP(S) 链接')
    expect(generatorSource).toContain('参考音频需搭配参考图片或视频。')
    expect(librarySource).toContain('<TaskInspector ')
    expect(inspectorSource).toContain('copyDiagnostics')
  })
})
