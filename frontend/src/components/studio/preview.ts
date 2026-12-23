export const localPreview = import.meta.env.DEV && (import.meta.env.MODE === 'studio' || import.meta.env.VITE_STUDIO_PREVIEW === '1')
  && ['127.0.0.1', 'localhost'].includes(window.location.hostname)

// The local demo fixture names describe the deployment, not the user-facing product.
export function displayWorkspaceName(name: string) {
  if (!localPreview) return name
  switch (name) {
    case '生产直连 · 真实计费': return '智能体'
    case '生产直连': return '通用对话'
    case '图工坊 · 生产直连': return '图像创作'
    default: return name
  }
}
