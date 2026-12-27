const group = new Intl.NumberFormat('zh-CN')
export function count(value?: string | bigint | number | null) {
  return value == null ? '—' : group.format(BigInt(value))
}
export function purchaseAmount(units: string, scale: number) {
  if (!scale) return count(units)
  const padded = units.padStart(scale + 1, '0')
  return count(padded.slice(0, -scale)) + '.' + padded.slice(-scale)
}
export function ratio(part: string, all: string) {
  if (BigInt(all) === 0n) return '—'
  return (Number((BigInt(part) * 1000n + BigInt(all) / 2n) / BigInt(all)) / 10).toFixed(1) + '%'
}
export function stamp(value: string | Date, kind: 'time' | 'short' | 'full' | 'minute' = 'short') {
  const date = new Date(value)
  const day = [date.getMonth() + 1, date.getDate()].map((n) => String(n).padStart(2, '0')).join('-')
  const time = [date.getHours(), date.getMinutes(), date.getSeconds()]
    .map((n) => String(n).padStart(2, '0'))
    .join(':')
  if (kind === 'minute') return time.slice(0, 5)
  if (kind === 'time') return time
  return (kind === 'full' ? date.getFullYear() + '-' : '') + day + ' ' + time
}
export function modeName(mode: string) {
  return mode === 'delegated' ? '委托' : '独立'
}
export type Tone = 'ok' | 'fail' | 'warn' | 'info' | ''
export const states: Record<string, [string, Tone]> = {
  planned: ['准备中', 'info'],
  sent: ['已获发送许可', 'info'],
  declined: ['未受理', 'warn'],
  succeeded: ['已完成', 'ok'],
  unknown: ['待核实', 'warn'],
  canceled: ['已取消', ''],
  none: ['无写出证据', ''],
  pending: ['待确认', 'info'],
  written: ['已写出', 'ok'],
  interrupted: ['写出中断', 'fail'],
  open: ['待结算', 'warn'],
  captured: ['已核销', 'ok'],
  released: ['已释放', ''],
  delegated: ['外部结算', 'info'],
  verified: ['已核实', 'ok'],
  missing: ['缺少用量', 'warn'],
  conflict: ['用量冲突', 'fail'],
  absent: ['暂无记录', ''],
}
export function stateText(s: string) {
  return states[s]?.[0] ?? '未识别'
}
