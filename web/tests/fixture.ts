import { scopeFixture, weighted } from './policy-fixture'
import type { Schema } from '../shared/sdk/types'
import type { Page } from '@playwright/test'
import { expect } from '@playwright/test'
import type {
  Bind,
  Change,
  Decision,
  Draft,
  Key,
  Policy,
  Preview,
  Receipt,
  RequestRow,
  Resources,
  SaveDraft,
  Session,
  Summary,
} from '../shared/sdk/types'

const at = (minutes: number) => new Date(Date.UTC(2026, 4, 12, 4, -minutes)).toISOString()
const baseline: Policy = {
  id: 'session-first',
  rules: [
    { id: 'tools-once', when: 'tools', order: ['priority'], attempts: 1 },
    { id: 'warm', when: 'always', order: ['affinity', 'priority'], attempts: 2, distinct_domain: true },
  ],
}
const once: Policy = {
  id: 'single-pass',
  rules: [{ id: 'once', when: 'always', order: ['priority'], attempts: 1 }],
}
const decision: Decision = {
  policy: baseline.id,
  rule: 'warm',
  order: ['affinity', 'priority'],
  first: 'edge-a',
  on_decline: 'edge-b',
}
const evidence: RequestRow['evidence'] = {
  state: 'verified',
  units: { input: '1327', cached: '291', output: '84' },
}
const facts: Receipt['facts'] = {
  stream: true,
  tools: false,
  delegated: false,
  affinity: 'edge-a',
  candidates: [
    { id: 'edge-a', priority: 1, domain: 'north', cost: '4200' },
    { id: 'edge-b', priority: 2, domain: 'south', cost: '3200' },
    { id: 'edge-c', priority: 3, domain: 'west', cost: '2500', excluded: 'region' },
  ],
}
const resources: Resources = {
  targets: facts.candidates.map((c, i) => ({
    id: c.id,
    model: 'lumen-text',
    connector: 'stream-' + (i + 1),
    region: c.domain,
    domain: 'zone-' + c.domain,
    priority: c.priority,
    concurrency: 16,
    suspended: i === 2,
  })),
  models: ['lumen-text', 'lumen-fast'].map((id) => ({
    id,
    protocol: 'text-v1',
    max_input: '8000',
    max_output: '1000',
  })),
  procurement: {
    ceiling: '9007199254740993',
    pending: '18931',
    confirmed: '91127',
    purchases_stopped: false,
    excess: '0',
    pool: 'default',
    currency: 'TEST',
    scale: 0,
    permits: '17',
    attempt_limit: '0',
  },
  pending: 17,
  pending_limit: 200,
}
const counts = [
  22, 35, 34, 40, 64, 47, 49, 63, 92, 74, 67, 32, 29, 18, 25, 24, 31, 46, 52, 53, 87, 95, 80, 104,
]
const hours = counts.map((n, i) => ({
  created_at: at((24 - i) * 60),
  requests: String(n),
  written: String(n - (i % 7) - 2),
  unknown: String(i % 5 === 1 ? 1 : 0),
  input: String(n * 48),
  cached: String(((n % 7) + 7) * 49),
  output: String(n * 24),
}))
const total = (field: keyof (typeof hours)[number]) =>
  String(hours.reduce((sum, h) => sum + Number(h[field]), 0))
const summary: Summary = {
  hours,
  requests: total('requests'),
  written: total('written'),
  unknown: total('unknown'),
  open: '12',
  input: total('input'),
  output: total('output'),
  cached: total('cached'),
}

function sampleKeys(): Key[] {
  const standalone: Key = {
    id: 'workspace-a',
    mode: 'standalone',
    policy: baseline.id,
    can_bind: true,
    allowed_policies: [baseline.id, once.id],
    regions: ['north', 'south'],
    models: ['lumen-text', 'lumen-fast'],
    balance: { available: '9007199254740993', spent: '1000', held: '500', opening: '9007199254742493' },
  }
  return [
    standalone,
    { ...standalone, id: 'workspace-b', can_bind: false, allowed_policies: [baseline.id] },
    {
      id: 'delegated-group',
      mode: 'delegated',
      policy: 'fixed',
      allowed_policies: ['fixed'],
      can_bind: false,
      models: ['lumen-text'],
      regions: ['north'],
    },
  ]
}
function row(i: number): RequestRow {
  const unknown = i % 5 === 1
  return {
    request_id: 'req-' + (841250 - i) + '-a31bcd2948767',
    key: i % 3 === 2 ? 'workspace-b' : 'workspace-a',
    model: i % 4 === 3 ? 'lumen-fast' : 'lumen-text',
    state: unknown ? 'unknown' : 'succeeded',
    delivery: unknown ? 'none' : i === 3 ? 'interrupted' : 'written',
    settlement: unknown || i === 3 ? 'open' : 'captured',
    posted: unknown || i === 3 ? null : '123',
    evidence: unknown ? undefined : evidence,
    created_at: at(2 + i * 4),
  }
}
function receipt(r: RequestRow, declineReason: string): Receipt {
  const unknown = r.state === 'unknown'
  const first: Receipt['attempts'][number] = {
    id: 'a-4512',
    target: 'edge-a',
    state: unknown ? 'unknown' : 'declined',
    reason: unknown ? 'transport' : 'verified_decline',
    max_cost: '4200',
    cost: unknown ? null : '0',
    permit_at: r.created_at,
    finished_at: r.created_at,
  }
  if (r.state === 'declined') {
    return {
      ...r,
      mode: 'delegated',
      revision: '17',
      generation: '12',
      facts: { ...facts, delegated: true, affinity: undefined },
      decision: { ...decision, on_decline: undefined, stop: 'single_delegation' },
      attempts: [{ ...first, reason: declineReason }],
      retail_max: '0',
      expires_at: at(-5),
    }
  }
  const next: Receipt['attempts'][number] = {
    id: 'a-8905',
    target: 'edge-b',
    state: 'succeeded',
    max_cost: '3200',
    cost: '96',
    http_status: 200,
    permit_at: r.created_at,
    finished_at: r.created_at,
    evidence: r.evidence,
  }
  const image = r.evidence && 'image' in r.evidence.units
  return {
    ...r,
    mode: 'standalone',
    revision: '17',
    generation: '12',
    facts: image ? { ...facts, unit: 'image', stream: false } : facts,
    decision: image ? { ...decision, first: next.target, on_decline: undefined } : decision,
    attempts: unknown ? [first] : image ? [next] : [first, next],
    retail_max: '7000',
    expires_at: at(-5),
  }
}

export async function site(page: Page, audience: Session['audience']) {
  const credential = crypto.randomUUID()
  const admin = audience === 'admin'
  const origin = 'http://127.0.0.1:' + (admin ? 4780 : 4781)
  const session: Session = {
    audience,
    site: 'garden-lab',
    subject: admin ? 'operator' : 'reader',
    revision: '17',
    generation: '12',
    permissions: admin ? ['read', 'draft', 'approve', 'bind'] : ['read', 'bind'],
  }
  const keys = sampleKeys()
  const changes: Change[] = []
  const requests = Array.from({ length: 43 }, (_, i) => row(i))
  const { state, impact, publish } = scopeFixture(session, keys)
  const policies: (Policy & { name?: string })[] = [
    { ...baseline, name: '优先沿用会话' },
    { ...once, name: '仅尝试一次' },
    { ...weighted, name: '兼顾负载与速度' },
    { ...once, id: 'fixed', name: '固定委托线路' },
  ]
  const api = {
    summary: structuredClone(summary),
    resources: structuredClone(resources),
    sharing: {
      generation: session.generation,
      models: [],
      wallets: [],
      capacity_pools: [],
    } as Schema['Sharing'],
    trialGeneration: '',
    declineReason: 'dispatch_withheld',
    state,
    policies,
    presets: [{ id: baseline.id }, { id: once.id }] as Pick<Schema['Policy'], 'id' | 'name'>[],
    previews: [] as (Schema['Replay'] | Schema['Scenario'])[],
    keys,
    session,
    changes,
    requests,
    conflict: false,
    drafts: [] as Draft[],
    writes: [] as string[],
    calls: [] as string[],
    expired: false,
  }
  await page.route('**/control/v1/**', async (route) => {
    const req = route.request()
    const url = new URL(req.url())
    expect(url.origin).toBe(origin)
    expect(req.headers().authorization).toBe('Bearer ' + credential)
    expect(req.headers().cookie).toBeUndefined()
    const path = url.pathname.slice('/control/v1/'.length)
    api.calls.push(path)
    const send = (json: unknown, status = 200) =>
      route.fulfill({ status, json, headers: { 'cache-control': 'no-store' } })
    if (api.expired) return send({ error: { code: 'unauthorized', message: 'unauthorized' } }, 401)
    if (req.method() === 'POST') {
      expect(req.headers().origin).toBe(origin)
      api.writes.push(path)
    }
    if (path === 'session') return send(session)
    if (path === 'keys') return send({ items: keys })
    if (!admin && path === 'policies') return send({ items: api.presets })
    if (path === 'summary') return send(api.summary)
    if (path === 'requests') {
      const filtered = requests.filter((r) =>
        ['key', 'state'].every(
          (k) => !url.searchParams.get(k) || r[k as 'key' | 'state'] === url.searchParams.get(k),
        ),
      )
      const start = Number(url.searchParams.get('cursor') ?? 0)
      return send({
        items: filtered.slice(start, start + 20),
        next_cursor: start + 20 < filtered.length ? String(start + 20) : undefined,
      })
    }
    if (path.startsWith('requests/')) {
      const item = requests.find((r) => r.request_id === path.slice(9))
      if (!item) return send({ error: { code: 'missing', message: 'missing' } }, 404)
      return send(admin ? receipt(item, api.declineReason) : item)
    }
    if (path === 'bindings') {
      const b = req.postDataJSON() as Bind
      expect(b.operation_id).toBeTruthy()
      const target = keys.find((k) => k.id === b.key)
      if (!target?.can_bind || !target.allowed_policies.includes(b.policy))
        return send({ error: { code: 'denied', message: 'denied' } }, 403)
      if (api.conflict || session.revision !== b.expected_revision)
        return send({ error: { code: 'conflict', message: 'conflict', revision: '18' } }, 409)
      session.revision = String(Number(session.revision) + 1)
      changes.unshift({
        key: b.key,
        revision: session.revision,
        previous_policy: target.policy,
        policy: b.policy,
        generation: session.generation,
        reason: b.reason,
        actor: session.subject,
        created_at: at(0),
      })
      target.policy = b.policy
      return send({ key: b.key, policy: b.policy, revision: session.revision })
    }
    if (!admin) throw new Error('Unexpected user endpoint ' + path)
    if (path === 'resources') return send(api.resources)
    if (path === 'sharing') {
      expect(req.method()).toBe('GET')
      expect(url.search).toBe('')
      return send(api.sharing)
    }
    if (path === 'policies') return send({ items: policies })
    if (path === 'scopes') return send(state.current)
    if (path === 'publications') return send({ items: state.publications })
    if (['impact', 'publish', 'rollback', 'approve'].includes(path)) {
      const input = req.postDataJSON()
      if (input.expected_revision !== session.revision || (api.conflict && path === 'publish'))
        return send({ error: { code: 'conflict', message: 'conflict', revision: session.revision } }, 409)
      if (path === 'impact') return send(impact(input))
      expect(input.operation_id).toBeTruthy()
      if (path === 'approve') {
        policies.push({ ...input.document, id: 'approved-new', name: input.name })
        session.revision = String(Number(session.revision) + 1)
        state.current.revision = session.revision
        return send({ name: input.name, revision: session.revision, policy: 'approved-new' })
      }
      return send(publish(input))
    }
    if (path === 'history') return send({ items: changes })
    if (path === 'drafts') {
      if (req.method() === 'GET') return send({ items: api.drafts })
      const d = req.postDataJSON() as SaveDraft
      const latest = api.drafts.find((item) => item.id === d.id)
      if ((latest?.version ?? '0') !== d.expected_version)
        return send({ error: { code: 'conflict', message: 'conflict' } }, 409)
      const saved: Draft = {
        id: d.id,
        policy: d.policy,
        version: String(Number(d.expected_version) + 1),
        base_revision: d.expected_revision,
        updated_at: at(0),
      }
      api.drafts = [saved]
      return send(saved)
    }
    if (path === 'preview') {
      const input = req.postDataJSON()
      const { policy } = input as { policy: Policy }
      api.previews.push(input)
      if (policy.id === 'invalid')
        return send({ error: { code: 'invalid', message: 'invalid policy', field: 'policy.id' } }, 422)
      const sample = {
        ...facts,
        stream: input.stream ?? true,
        tools: input.tools ?? false,
        ...(api.trialGeneration ? { delegated: true, trial_generation: api.trialGeneration } : {}),
      }
      const hit = policy.rules.find(
        (r) =>
          r.when === 'always' ||
          (r.when === 'tools' && sample.tools) ||
          (r.when === 'stream' && sample.stream) ||
          (r.when === 'text' && !sample.tools),
      )!
      if (!hit) return send({ error: { code: 'invalid', message: 'invalid rule' } }, 422)
      const preview: Preview = {
        predicted: true,
        facts: sample,
        current: decision,
        decision: {
          policy: policy.id,
          order: hit.order,
          rule: hit.id,
          first: 'edge-a',
          ...(hit.attempts === 1 ? { stop: 'attempt_limit' } : { on_decline: 'edge-b' }),
        },
      }
      return send(preview)
    }
    throw new Error('Unexpected control endpoint ' + path)
  })
  await page.goto(origin)
  async function login(accepted = true) {
    await page.locator('#token').fill(credential)
    await page.getByRole('button', { name: '登录', exact: true }).click()
    if (accepted)
      await expect(page.getByRole('heading', { name: admin ? '运营概览' : '用量概览' })).toBeVisible()
  }
  return { api, login }
}
