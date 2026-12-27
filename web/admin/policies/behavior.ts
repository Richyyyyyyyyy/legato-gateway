import type { Policy, Rule, Schema } from '../../shared/sdk/types'

export type CatalogPolicy = Policy & Pick<Schema['Policy'], 'name'>
export const scenarios = [
  { label: '普通文本', tools: false, stream: false },
  { label: '流式文本', tools: false, stream: true },
  { label: '工具调用', tools: true, stream: false },
  { label: '流式工具', tools: true, stream: true },
]
export const options = {
  affinity: '优先沿用会话',
  priority: '按线路优先级',
  cost: '采购上限较低',
  strategy: '综合排序',
}
export function firstChoice(rule: Rule) {
  if (rule.strategy?.mode === 'weighted') return '综合评分'
  if (rule.strategy?.mode === 'least_loaded') return '优先级与负载'
  return options[rule.order[0]] ?? '尚未设置'
}
export function fallback(rule: Rule) {
  if (rule.attempts === 1) return '不切换'
  return rule.distinct_domain ? '换到其他故障域' : '可换一条线路'
}
export function branch(rule: Rule, index: number) {
  if (rule.when === 'always') return index === 0 ? '所有请求' : '其余请求'
  return { tools: '工具调用', stream: '流式输出', text: '不含工具' }[rule.when]
}
export function title(policy: CatalogPolicy) {
  if (policy.name) return policy.name
  const main = policy.rules.at(-1)
  if (!main) return '未配置规则'
  const ordinary = firstChoice(main)
  const tools = policy.rules.find((r) => r.when === 'tools')
  if (tools?.attempts === 1 && main.attempts === 2) return ordinary + '，工具仅一次'
  return ordinary + (main.attempts === 2 ? '，允许切换' : '，仅一次')
}
export function names(catalog: CatalogPolicy[]) {
  const seen = new Map<string, number>()
  const titles = new Map<string, string>()
  for (const policy of catalog) {
    const label = title(policy)
    const n = (seen.get(label) ?? 0) + 1
    seen.set(label, n)
    titles.set(policy.id, n === 1 ? label : label + ' · ' + n)
  }
  return (id: string) => titles.get(id) ?? (id ? '历史策略 · ' + id : '未指定')
}
export type PolicyName = ReturnType<typeof names>

export const weights = {
  priority: '线路优先级',
  load: '剩余容量',
  queue: '短队列',
  error_rate: '低错误率',
  ttft: '更快首字',
  reset: '配额更早重置',
  quota_headroom: '配额余量',
  upstream_cost: '更低费率',
  previous: '上次线路',
  affinity: '会话线路',
}
export function ordering(rule: Rule) {
  const s = rule.strategy
  if (s?.mode === 'weighted') {
    const top = Object.entries(s.weights ?? {})
      .filter(([, value]) => value > 0)
      .sort((a, b) => b[1] - a[1])
      .slice(0, 2)
    return (
      '综合评分' + (top.length ? ' · ' + top.map(([k]) => weights[k as keyof typeof weights]).join('、') : '')
    )
  }
  if (s?.mode === 'least_loaded') return (s.prefer_rate ? '费率 → ' : '') + '优先级 → 负载 → 最久未用'
  return (
    rule.order
      .map((v, i) =>
        i === 0
          ? options[v]
          : { affinity: '原会话', priority: '优先级', cost: '采购上限', strategy: '综合排序' }[v],
      )
      .join(' → ') || '尚未选择排序依据'
  )
}
export function describe(rule: Rule) {
  if (rule.strategy?.mode === 'weighted') return '从评分靠前的 ' + rule.strategy.top_k + ' 条线路中选择。'
  if (rule.strategy?.mode === 'least_loaded') return '先考虑已有会话，再比较线路优先级、负载和空闲时间。'
  if (rule.max_affinity_premium != null)
    return '沿用会话最多多花 ' + rule.max_affinity_premium + ' 个采购单位，超出时取消会话优先。'
  if (rule.order.length > 1) return '按顺序比较，上一项相同时再看下一项。'
  return '仅从授权且满足请求条件的线路中选择。'
}
