export type OpsKind = 'account' | 'schedule' | 'notifications' | 'runtime'
export type OpsForm = Record<string, string | number | boolean>

export function opsMessage(e:unknown){
  const err = e as {status?:number;code?:string;message?:string}
  if (err?.code === 'STEP_UP_CANCELLED') return ''
  if (err?.status === 409) return '设置已发生变化，请关闭后重新核对。'
  if (err?.status && [400,403,404,422].includes(err.status) && err.message) return err.message
  return '未完成操作，请刷新后核对设置和服务连接。'
}
