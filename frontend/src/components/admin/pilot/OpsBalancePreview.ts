import type { OpsBalances } from './OpsData'

// Loaded only in development, when the local pilot is isolated. Keep this
// fixture in memory and never pass its IDs to the editor or to an API.
export function createBalancePreview() {
  const now = () => Math.floor(Date.now() / 1000)
  const sources: [string, string, number, number, boolean, number][] = [
    ['星河智能', 'sub2api', 2356.84, 300, true, 64],
    ['云杉推理', 'newapi', 32.47, 100, true, 135],
    ['北辰网关', 'sub2api', 802.16, 200, true, 746],
    ['微光图像', 'newapi', 0, 100, true, 0],
    ['青屿视频', 'newapi', 15.02, 50, false, 729],
    ['天际云', 'sub2api', 842.69, 100, false, 415],
    ['海岸智算', 'newapi', 418.75, 100, true, 322],
    ['备用线路', 'sub2api', 61.5, 50, false, 96400]
  ]
  const items = sources.map(([name, type, balance, threshold, alert_enabled, age], i) => ({
    id: i + 101, type, name, balance, threshold, alert_enabled, unit: 'USD',
    enabled: i !== 7, converted_balance: balance, low_balance: balance < threshold,
    balance_updated_time: age ? now() - age : 0
  }))
  function overview(): OpsBalances {
    return {
      items: items.map(row => ({ ...row })),
      settings: { auto_refresh_minutes: 20 },
      summary: {
        total: items.length,
        monitored: items.filter(row => row.enabled).length,
        low_balance: items.filter(row => row.enabled && row.balance_updated_time && row.low_balance).length,
        alert_enabled: items.filter(row => row.alert_enabled).length,
        last_refresh_time: Math.max(...items.map(row => row.balance_updated_time))
      }
    }
  }
  async function refresh(id?: number) {
    await new Promise(resolve => setTimeout(resolve, 1100))
    const results = items.filter(row => row.enabled && (!id || row.id === id)).map(row => {
      const success = row.name !== '北辰网关'
      if (success) {
        row.balance_updated_time = now()
        row.balance = row.converted_balance = row.balance || 680.08
        row.low_balance = row.converted_balance < row.threshold
      }
      return { id: row.id, success }
    })
    const succeeded = results.filter(result => result.success).length
    return { results, success: !id || succeeded === 1, succeeded, failed: results.length - succeeded, skipped: 0 }
  }
  return { overview, refresh }
}
