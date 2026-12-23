export const probeLabels = {
  healthy: '正常',
  warning: '波动',
  critical: '异常',
  unknown: '待检测',
}

// The latest status can be an empty string before the first probe.
export function probeState(status: string): keyof typeof probeLabels {
  switch (status) {
    case 'operational': return 'healthy'
    case 'degraded': return 'warning'
    case 'failed':
    case 'error': return 'critical'
    default: return 'unknown'
  }
}

export function probeLatency(ms: number | null) {
  if (ms == null || !Number.isFinite(ms)) return { value: '—', unit: '' }
  return ms >= 1000
    ? { value: (ms / 1000).toFixed(2), unit: '秒' }
    : { value: String(Math.round(ms)), unit: '毫秒' }
}
