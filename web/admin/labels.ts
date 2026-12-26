import type { Rule } from '../shared/sdk/types'
export const signals: Record<Rule['order'][number], string> = {
  strategy: '综合排序',
  affinity: '会话优先',
  priority: '优先级',
  cost: '采购上限',
}
export const conditions: Record<Rule['when'], string> = {
  text: '无工具请求',
  tools: '含工具请求',
  stream: '流式请求',
  always: '默认分支',
}
const reasons: Record<string, string> = {
  premium_exceeded: '沿用会话超过价差上限，已取消优先',
  full: '容量已满',
  saturated: '负载过高',
  outside_top_k: '未入选前列',
  ranked: '按排名',
  overflow: '扩展候选',
  previous: '上次线路',
  affinity: '会话线路',
  affinity_fallback: '回到会话线路',
  region: '超出授权区域',
  tools: '不支持工具',
  streaming: '不支持流式',
  suspended: '连接已暂停',
  single_delegation: '委托请求仅允许一次尝试',
  attempt_limit: '策略只允许一次尝试',
  no_alternative: '没有合格的备选目标',
  no_eligible_target: '没有符合条件的目标',
  verified_decline: '已确认执行前未受理',
  unclaimed_timeout: '未领取许可，等待超时',
  unconfirmed_send: '未能确认发送结果',
  transport: '传输异常',
  invalid_upstream_response: '响应格式不合规',
  unverified_response: '未能验证上游响应',
  unverified_usage: '用量未核实',
  delivery_timeout: '写出超时',
}
export function reason(value?: string) {
  return value ? (reasons[value] ?? value) : '—'
}
export function order(names: string[]) {
  return names.map((n) => signals[n as keyof typeof signals] ?? n).join(' → ')
}
