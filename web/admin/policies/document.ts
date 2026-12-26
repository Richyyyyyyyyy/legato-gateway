import { parseTree, type Node, type ParseError } from 'jsonc-parser'
import type { Policy, Rule } from '../../shared/sdk/types'
import { conditions, signals } from '../labels'
import { weights } from './behavior'

export const identifier = /^[A-Za-z0-9][A-Za-z0-9_.-]{0,95}$/
const attributes = new Set([
  'id',
  'when',
  'attempts',
  'order',
  'distinct_domain',
  'max_affinity_premium',
  'strategy',
])
const strategyFields = new Set([
  'mode',
  'top_k',
  'prefer_rate',
  'weights',
  'prefer_subscription',
  'weighted_affinity',
  'escape_error_rate',
  'escape_ttft_ms',
])

function object(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === 'object' && !Array.isArray(value)
}
function finite(value: unknown) {
  return typeof value === 'number' && Number.isFinite(value)
}
function knownStrategy(value: unknown) {
  if (!object(value) || Object.keys(value).some((k) => !strategyFields.has(k))) return false
  if (value.mode !== 'weighted' && value.mode !== 'least_loaded') return false
  for (const k of ['prefer_rate', 'weighted_affinity', 'prefer_subscription']) {
    if (value[k] !== undefined && typeof value[k] !== 'boolean') return false
  }
  for (const k of ['escape_error_rate', 'escape_ttft_ms', 'top_k']) {
    if (value[k] !== undefined && !finite(value[k])) return false
  }
  return (
    value.weights === undefined ||
    (object(value.weights) &&
      Object.entries(value.weights).every(([k, n]) => Object.hasOwn(weights, k) && finite(n)))
  )
}
function supported(rule: unknown): rule is Rule {
  return (
    object(rule) &&
    Object.keys(rule).every((k) => attributes.has(k)) &&
    typeof rule.id === 'string' &&
    typeof rule.when === 'string' &&
    Object.hasOwn(conditions, rule.when) &&
    Array.isArray(rule.order) &&
    rule.order.every((s) => typeof s === 'string' && Object.hasOwn(signals, s)) &&
    (rule.attempts === 1 || rule.attempts === 2) &&
    (rule.distinct_domain === undefined || typeof rule.distinct_domain === 'boolean') &&
    (rule.max_affinity_premium === undefined || Number.isSafeInteger(rule.max_affinity_premium)) &&
    (rule.strategy === undefined || knownStrategy(rule.strategy))
  )
}

function ambiguous(node: Node, raw: string): string {
  if (node.type === 'object') {
    const names = new Set<string>()
    for (const property of node.children ?? []) {
      const key = property.children?.[0].value
      if (names.has(key)) return '重复字段 ' + key + '。请删除重复项。'
      names.add(key)
    }
  }
  if (node.type === 'number') {
    const key = node.parent?.children?.[0].value
    if (
      ['attempts', 'top_k', 'max_affinity_premium'].includes(key) &&
      !/^(0|[1-9]\d*)$/.test(raw.slice(node.offset, node.offset + node.length))
    ) {
      return '尝试次数、候选数量和价差上限须为非负整数。'
    }
  }
  for (const child of node.children ?? []) {
    const message = ambiguous(child, raw)
    if (message) return message
  }
  return ''
}

export function inspect(raw: string): { policy?: Policy; error?: string } {
  try {
    if (raw.length > 65536) return { error: '文档过长，编辑器最多读取 65,536 个字符。' }
    const errors: ParseError[] = []
    const tree = parseTree(raw, errors, { disallowComments: true })
    if (!tree || errors.length)
      return { error: 'JSON 格式错误，请检查第 ' + ((errors[0]?.offset ?? 0) + 1) + ' 个字符附近。' }
    const issue = ambiguous(tree, raw)
    if (issue) return { error: issue }
    const input: unknown = JSON.parse(raw)
    if (
      !object(input) ||
      Object.keys(input).some((k) => k !== 'id' && k !== 'rules') ||
      typeof input.id !== 'string' ||
      !Array.isArray(input.rules) ||
      !input.rules.every(supported)
    )
      return { error: '含未知字段或不支持的规则结构。已保留原文，无法保存或发布。' }
    return { policy: { id: input.id, rules: input.rules } }
  } catch {
    return { error: '无法解析当前 JSON，请检查文档结构和嵌套深度。' }
  }
}
// The host omits zero-value strategy fields. For a premium limit, absence
// and zero are distinct. Preserve rule order and the order of sort criteria.
function normalized(rule: Rule) {
  const s = rule.strategy
  return [
    rule.id,
    rule.when,
    rule.order,
    rule.attempts,
    rule.distinct_domain ?? false,
    rule.max_affinity_premium,
    s && [
      s.mode,
      s.top_k ?? 0,
      s.prefer_rate ?? false,
      s.prefer_subscription ?? false,
      s.weighted_affinity ?? false,
      s.escape_ttft_ms ?? 0,
      s.escape_error_rate ?? 0,
      (Object.keys(weights) as (keyof typeof weights)[]).map((name) => s.weights?.[name] ?? 0),
    ],
  ]
}

export function sameRules(sent: Policy, received: unknown) {
  return (
    Array.isArray(received) &&
    received.length === sent.rules.length &&
    received.every(supported) &&
    JSON.stringify(received.map(normalized)) === JSON.stringify(sent.rules.map(normalized))
  )
}

export function serialize(policy: Policy) {
  return JSON.stringify(policy, null, 2)
}
