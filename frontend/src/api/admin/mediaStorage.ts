import { apiClient } from '../client'

export interface StoragePolicy {
  enabled: boolean
  bucket: string
  region: string
  internal: boolean
  origins: string[]
  ttl_seconds: number
  user_per_minute: number
  ip_per_minute: number
  user_daily_gb: number
  revision: number
}

export interface StorageStatus extends StoragePolicy {
  source: 'environment' | 'admin'
  has_credentials: boolean
  env_credentials: boolean
  locked: boolean
  local_count: number
  tos_count: number
  issued_today: number
  blocked_today: number
  ready: boolean
}

export interface StorageInput extends StoragePolicy {
  access_key_id: string
  secret_access_key: string
}

const endpoint = '/admin/media-library/storage'
export const adminMediaStorage = {
  async status(signal: AbortSignal) {
    return (await apiClient.get<StorageStatus>(endpoint, { signal })).data
  },
  async test(input: StorageInput, signal: AbortSignal) {
    return (await apiClient.post<{ ok: boolean }>(endpoint + '/test', input, { signal, timeout: 120000 })).data
  },
  async save(input: StorageInput, signal: AbortSignal) {
    return (await apiClient.put<StorageStatus>(endpoint, input, { signal, timeout: 120000 })).data
  },
}

export function siteOrigin(input: string): string {
  const value = input.trim().replace(/\/$/, '')
  if (!value || /[\s*?@#\\]/.test(value)) return ''
  try {
    const url = new URL(value)
    if (url.origin !== value.toLowerCase() || url.username || url.password) return ''
    const loopback = ['127.0.0.1', 'localhost', '[::1]'].includes(url.hostname)
    return url.protocol === 'https:' || (loopback && url.protocol === 'http:') ? url.origin : ''
  } catch {
    return ''
  }
}
