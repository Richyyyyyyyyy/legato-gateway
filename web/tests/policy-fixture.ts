import type { Schema, Policy, Key, Session } from '../shared/sdk/types'

export const weighted: Policy = {
  id: 'capacity',
  rules: [
    {
      id: 'peak',
      when: 'always',
      order: ['strategy'],
      attempts: 1,
      strategy: {
        mode: 'weighted',
        top_k: 2,
        prefer_subscription: true,
        weighted_affinity: true,
        escape_ttft_ms: 1800,
        escape_error_rate: 0.08,
        weights: {
          load: 2,
          priority: 1,
          queue: 0.3,
          error_rate: 1,
          ttft: 0.6,
          reset: 0.15,
          quota_headroom: 0.5,
          upstream_cost: 0.7,
          previous: 0.8,
          affinity: 0.4,
        },
      },
    },
  ],
}

export function scopeFixture(session: Session, keys: Key[]) {
  const base: Schema['Scopes'] = {
    revision: session.revision,
    generation: session.generation,
    site: session.site,
    default_policy: 'session-first',
    groups: [{ id: 'text', name: '文本组', effective: 'session-first', policy: '' }],
    keys: keys.map((k) => ({
      id: k.id,
      effective: k.policy,
      group: 'text',
      mode: k.mode,
      source: k.mode === 'standalone' ? 'site' : 'key',
      policy: k.mode === 'standalone' ? '' : 'fixed',
    })),
  }
  const publications: Schema['Publication'][] = []
  const original = new Map<string, Schema['Scopes']>()
  const state = { current: base, publications, blocked: false }
  function impact(input: Schema['ImpactRequest']) {
    const rollback = 'rollback_revision' in input
    const past = rollback ? publications.find((p) => p.revision === input.rollback_revision)! : null
    const scope = rollback ? past!.scope : input.scope
    const policy = rollback ? '' : input.policy
    const selected = state.current.keys.filter(
      (k) =>
        scope.kind === 'site' ||
        (scope.kind === 'group' ? k.group === scope.group : scope.keys?.includes(k.id)),
    )
    const rows = selected.map((k): Schema['ImpactItem'] => {
      const row: Schema['ImpactItem'] = {
        key: k.id,
        group: k.group,
        source_before: k.source,
        source_after: k.source,
        before: k.effective,
        after: k.effective,
        status: 'unchanged',
      }
      if (rollback) {
        const item = original.get(input.rollback_revision)!.keys.find((before) => before.id === k.id)!
        row.source_after = item.source
        row.after = item.effective
      } else if (scope.kind !== 'keys' && k.source === 'key') row.status = 'preserved'
      else {
        row.after = policy || state.current.default_policy
        row.source_after =
          scope.kind === 'keys' && policy ? 'key' : scope.kind === 'group' && policy ? 'group' : 'site'
      }
      if (row.before !== row.after || row.source_before !== row.source_after) row.status = 'change'
      if (state.blocked && row.status === 'change') {
        row.status = 'blocked'
        row.reason = 'policy_incompatible'
      }
      return row
    })
    return {
      scope,
      policy,
      revision: session.revision,
      generation: session.generation,
      items: rows,
      allowed: !state.blocked && rows.some((k) => k.status === 'change'),
    } satisfies Schema['Impact']
  }
  function publish(input: Schema['Publish'] | Schema['Rollback']) {
    const result = impact(input)
    if (!result.allowed) throw new Error('Unexpected publication')
    session.revision = String(Number(session.revision) + 1)
    original.set(session.revision, structuredClone(state.current))
    state.current.revision = session.revision
    for (const row of result.items) {
      const item = state.current.keys.find((k) => k.id === row.key)!
      item.effective = row.after
      item.source = row.source_after
      item.policy = row.source_after === 'key' ? row.after : ''
      keys.find((k) => k.id === row.key)!.policy = row.after
    }
    publications.unshift({
      scope: result.scope,
      policy: result.policy,
      revision: session.revision,
      generation: session.generation,
      actor: session.subject,
      created_at: new Date().toISOString(),
      changed: result.items.filter((row) => row.status === 'change').length,
      reason: input.reason,
    })
    return { revision: session.revision }
  }
  return { state, impact, publish }
}
