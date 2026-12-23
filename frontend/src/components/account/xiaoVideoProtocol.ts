import type { Account } from '@/types'

export const VIDEO_ACCOUNT_PROTOCOL = 'openai_sora'

// Accounts created before protocol selection used the native wire format.
// Keep explicit historical IDs intact, even if a newer server adds another one.
export function videoAccountProtocol(account: Account): string {
  const value = account.credentials?.video_protocol
  return typeof value === 'string' && value.trim() ? value.trim().toLowerCase() : 'native'
}

export function isLegacyVideoAccount(account: Account | null) {
  return account?.platform === 'xiaoapi' && (
    videoAccountProtocol(account) !== VIDEO_ACCOUNT_PROTOCOL ||
    account.credentials?.video_adapter != null ||
    account.type !== 'apikey'
  )
}
