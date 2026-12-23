import apiClient from '@/api/client'

export interface PilotStatus {
  configured: boolean
  isolated: boolean
  writable: boolean
  probeAllowed: boolean
  reportsAllowed: boolean
  manage?: boolean
  membership?: boolean
  embedded?: boolean
  gatewayDispatch?: boolean
  background?: boolean
}

export interface PilotTaskRun {
  manual?: boolean
  started_at: number
  finished_at: number
  status: 'success' | 'partial' | 'failed' | 'skipped'
  checked: number
  attempted: number
  succeeded: number
  failed: number
  skipped: number
  message: string
}

export interface PilotTask {
  id: string
  label: string
  description: string
  enabled: boolean
  running: boolean
  available: boolean
  reason: string
  interval_seconds?: number
  interval_minutes: number
  can_run: boolean
  can_toggle: boolean
  can_edit_interval: boolean
  min_minutes: number
  max_minutes: number
  next_at: number
  last?: PilotTaskRun
  history: PilotTaskRun[]
  href?: string
}

export interface PilotTaskCenter {
  isolated: boolean
  embedded: boolean
  gateway_dispatch: boolean
  background: boolean
  tasks: PilotTask[]
}

const root = '/admin/pilot/'
export async function pilotDelete<T>(path: string, data?: object): Promise<T> {
  return (await apiClient.delete<T>(root + path, { data, timeout: 30000 })).data
}
export async function pilotGet<T>(path: string, params?: object): Promise<T> {
  return (await apiClient.get<T>(root + path, { params, timeout: 35000 })).data
}

export async function pilotPut<T>(path: string, data?: object): Promise<T> {
  return (await apiClient.put<T>(root + path, data, { timeout: 30000 })).data
}

export async function pilotPost<T>(path: string, data?: object): Promise<T> {
  return (await apiClient.post<T>(root + path, data ?? {}, { timeout: 125000 })).data
}
