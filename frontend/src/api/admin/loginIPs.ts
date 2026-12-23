import { apiClient } from '../client'

export type LoginIPStatus = 'blocked' | 'allowed' | 'released'
export type LoginIPAction = 'block' | 'allow' | 'unblock' | 'remove_allow'

export interface IPEntry {
  ip: string
  status: LoginIPStatus
  source: 'manual' | 'automatic'
  reason: string
  failures: number
  blocked_at: string | null
  updated_at: string
  operator_id: number | null
  note: string
}

export interface LoginIPPage {
  items: IPEntry[]
  total: number
  page: number
  page_size: number
  counts: Record<LoginIPStatus, number>
  threshold: number
  window_minutes: number
  client_ip: string
  auto_protected: boolean
}

export interface LoginIPQuery {
  status: LoginIPStatus
  search: string
  page: number
  page_size: number
}

export interface LoginIPChange {
  ip: string
  action: LoginIPAction
  note?: string
}

const path = '/admin/login-ips'

export async function listLoginIPs(params: LoginIPQuery, signal?: AbortSignal) {
  const { data } = await apiClient.get<LoginIPPage>(path, { params, signal })
  return data
}

export async function changeLoginIP(change: LoginIPChange) {
  const { data } = await apiClient.post<IPEntry>(path, change)
  return data
}
