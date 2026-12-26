import type { Schema } from '../../shared/sdk/types'
export type Scope = Schema['Scope']
export type Scopes = Schema['Scopes']
export type Impact = Schema['Impact']
export type Publication = Schema['Publication']
export type KeySource = Scopes['keys'][number]['source']
export type Target = { policy: string; scope?: Scope; rollback?: Publication }
export interface Published {
  revision: string
}

export const sources: Record<KeySource, string> = {
  site: '站点默认',
  group: '分组指定',
  key: '单独指定',
  initial: '初始配置',
}
export const outcomes = {
  change: '将变更',
  preserved: '保留例外',
  unchanged: '不变',
  blocked: '有冲突',
}
export function groupName(scopes: Scopes, id: string) {
  return scopes.groups.find((g) => g.id === id)?.name || id || '未分组'
}
export function scopeName(scopes: Scopes, scope: Scope) {
  if (scope.kind === 'site') return '站点默认'
  if (scope.kind === 'group') return '分组 · ' + groupName(scopes, scope.group ?? '')
  if (scope.keys?.length === 1) return 'Key · ' + scope.keys[0]
  return '指定的 ' + (scope.keys?.length ?? 0) + ' 把 Key'
}
export function explanation(reason?: string) {
  const readable: Record<string, string> = {
    key_override: '保留原有的单独指定',
    group_override: '保留原有分组策略',
    policy_not_allowed: '超出策略授权',
    policy_incompatible: '策略与这把 Key 不兼容',
    incompatible: '不兼容当前授权',
    no_eligible_target: '没有可用线路，无法发送',
    delegated: '委托权限受限',
  }
  return reason ? (readable[reason] ?? reason) : ''
}
