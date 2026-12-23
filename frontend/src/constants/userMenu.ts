import type { PublicSettings } from '@/types'

// This list drives both the settings editor and the desktop/mobile workspace.
export const userMenuEntries = [
  { id: 'dashboard', path: '/dashboard', activePaths: ['/dashboard'], label: '工作台', icon: 'home', en: 'Dashboard', section: '工作空间' },
  { id: 'model-center', path: '/model-center', activePaths: ['/model-center'], label: '模型中心', icon: 'cube', en: 'Model Center', section: '工作空间' },
  { id: 'chat', path: '/chat', activePaths: ['/chat'], label: '智能体', icon: 'chatBubble', en: 'Agents', section: '工作空间' },
  { id: 'images', path: '/images', activePaths: ['/images', '/batch-image'], label: '图像创作', icon: 'image', en: 'Image Studio', section: '工作空间' },
  { id: 'videos', path: '/videos', activePaths: ['/videos', '/docs/video-api'], label: '视频创作', icon: 'play', en: 'Video Studio', section: '工作空间' },
  { id: 'media-library', path: '/media-library', activePaths: ['/media-library'], label: '素材库', icon: 'grid', en: 'Media Library', section: '工作空间' },
  { id: 'keys', path: '/keys', activePaths: ['/keys'], label: 'API 密钥', icon: 'key', en: 'API Keys', section: '开发者' },
  { id: 'usage', path: '/usage', activePaths: ['/usage'], label: '使用记录', icon: 'chart', en: 'Usage', section: '开发者' },
  { id: 'monitor', path: '/monitor', activePaths: ['/monitor', '/available-channels'], label: '服务状态', icon: 'server', en: 'Status', section: '开发者' },
  { id: 'purchase', path: '/purchase', activePaths: ['/purchase'], label: '余额充值', icon: 'dollar', en: 'Recharge', section: '财务管理' },
  { id: 'subscription-plans', path: '/subscription-plans', activePaths: ['/subscription-plans'], label: '订阅套餐', icon: 'badge', en: 'Subscription Plans', section: '财务管理' },
  { id: 'subscriptions', path: '/subscriptions', activePaths: ['/subscriptions'], label: '我的订阅', icon: 'calendar', en: 'My Subscriptions', section: '财务管理' },
  { id: 'billing', path: '/billing', activePaths: ['/billing', '/orders', '/redeem'], label: '账单中心', icon: 'creditCard', en: 'Billing', section: '财务管理' },
  { id: 'affiliate', path: '/affiliate', activePaths: ['/affiliate'], label: '邀请返利', icon: 'users', en: 'Affiliate', section: '更多服务' },
  { id: 'store', path: '/store', activePaths: ['/store'], label: '发卡商城', icon: 'gift', en: 'Store', section: '更多服务' },
  { id: 'conversations', path: '/conversations', activePaths: ['/conversations'], label: '工单服务', icon: 'chat', en: 'Support', section: '更多服务' },
] as const

type Entry = typeof userMenuEntries[number]
const byId = new Map<string, Entry>(userMenuEntries.map(item => [item.id, item]))

export function orderedUserMenu(saved?: readonly string[]): Entry[] {
  const ids = Array.isArray(saved) ? [...new Set<string>(saved.filter(id => byId.has(id)))] : []
  if (!ids.length) return [...userMenuEntries]

  // Insert newer items next to their related page only for legacy orders.
  for (const [anchor, id] of [['dashboard', 'model-center'], ['videos', 'media-library'], ['purchase', 'subscription-plans']]) {
    if (!ids.includes(id) && ids.includes(anchor)) ids.splice(ids.indexOf(anchor) + 1, 0, id)
  }
  const ordered = ids.map(id => byId.get(id)!)
  return [...ordered, ...userMenuEntries.filter(item => !ids.includes(item.id))]
}

// Older settings can disable both creative workspaces without knowing about the library.
export function isUserMenuVisible(visibility: Record<string, boolean> | undefined, id: string): boolean {
  if (id === 'media-library' && visibility?.[id] == null) {
    return visibility?.images !== false || visibility?.videos !== false
  }
  return visibility?.[id] !== false
}

type FeatureSettings = Partial<Pick<PublicSettings, 'affiliate_enabled' | 'payment_enabled' | 'subscription_enabled' | 'channel_monitor_enabled'>>
type MenuSettings = FeatureSettings & Partial<Pick<PublicSettings, 'user_menu_config' | 'custom_menu_items'>>

// Keep a saved menu preference independent of the corresponding feature flag.
export function isUserMenuAvailable(settings: FeatureSettings | null | undefined, id: string): boolean {
  switch (id) {
    case 'affiliate': return settings?.affiliate_enabled === true
    case 'purchase': return settings?.payment_enabled !== false
    case 'subscriptions': return settings?.subscription_enabled !== false
    case 'subscription-plans': return settings?.payment_enabled !== false && settings?.subscription_enabled !== false
    case 'monitor': return settings?.channel_monitor_enabled !== false
    default: return true
  }
}

export function resolveConfiguredNav(settings?: MenuSettings | null) {
  const config = settings?.user_menu_config
  const native = orderedUserMenu(config?.order).filter(item =>
    isUserMenuVisible(config?.visibility, item.id) && isUserMenuAvailable(settings, item.id)
  )
  const custom = (settings?.custom_menu_items ?? [])
    .filter(item => item.visibility === 'user' && item.id && item.label)
    .sort((a, b) => a.sort_order - b.sort_order)
    .map(item => {
      const path = '/custom/' + encodeURIComponent(item.id)
      return { id: 'custom:' + item.id, label: item.label, icon: 'link' as const, path, activePaths: [path], section: '更多服务' }
    })
  return [...native, ...custom]
}
