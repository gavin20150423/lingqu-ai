import { readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

import { describe, expect, it } from 'vitest'
import { resolveConfiguredNav } from '@/constants/userMenu'

const testDirectory = dirname(fileURLToPath(import.meta.url))
const layoutSource = readFileSync(resolve(testDirectory, '../UserWorkspaceLayout.vue'), 'utf8')
const shell = readFileSync(resolve(testDirectory, '../StudioShell.vue'), 'utf8')
const header = readFileSync(resolve(testDirectory, '../AppHeader.vue'), 'utf8')
const dashboard = readFileSync(resolve(testDirectory, '../../../views/user/DashboardView.vue'), 'utf8')

describe('User workspace', () => {
  it('always renders the studio shell and overview regardless of legacy preferences', () => {
    expect(layoutSource).toContain('<StudioShell')
    expect(dashboard).toContain('<StudioOverview')
    for (const source of [layoutSource, dashboard, shell]) {
      expect(source).not.toMatch(/UserThemeSwitcher|userThemeStore|经典界面|lingqu-studio/)
    }
  })

  it('keeps configured navigation and billing links', () => {
    expect(layoutSource).toContain('resolveConfiguredNav(appStore.cachedPublicSettings)')
    expect(resolveConfiguredNav().map(item => item.path)).toEqual(
      expect.arrayContaining(['/usage', '/chat', '/subscription-plans'])
    )
    for (const path of ['/billing', '/orders', '/redeem']) expect(shell).toContain(path)
  })

  it('gates the two-way portal switch with the authenticated admin role', () => {
    expect(shell).toContain('v-if="auth.isAdmin" class="studio-foot"')
    expect(shell.match(/to="\/admin\/dashboard"/g)).toHaveLength(2)
    expect(header).toMatch(/v-if="authStore.isAdmin && !authStore.isSimpleMode && route.path.startsWith\('\/admin'\)"\s+to="\/dashboard"/)
  })
})
