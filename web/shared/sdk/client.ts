import type {
  Session,
  Summary,
  Key,
  Page,
  RequestRow,
  Binding,
  Schema,
  Bind,
  Draft,
  SaveDraft,
} from './types'

type Failure = Schema['Failure']['error']

export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly detail?: Failure,
  ) {
    super(description(status, detail))
  }
}

function description(status: number, detail?: Failure) {
  if (status === 401) return '凭证无效或已过期，请重新登录。'
  if (status === 403) return '当前身份没有这项权限，请检查站点和凭证。'
  if (status === 404) return '暂时找不到这条记录，请检查编号和访问范围。'
  if (status === 409)
    return (
      '版本发生冲突，请刷新并核对最新记录后再操作。' +
      (detail?.revision ? ' 当前版本 v' + detail.revision : '')
    )
  if (status === 429) return '操作过于频繁，请稍后再试。'
  if (status >= 400 && status < 500 && detail?.message)
    return [detail.field, detail.message].filter(Boolean).join(' · ')
  return '无法读取服务响应，请检查连接和接口配置。'
}

export function uncertainWrite(error: unknown) {
  return !(error instanceof ApiError) || error.status >= 500 || error.status === 408
}

// Reject incomplete or unrelated success envelopes before a component can
// mark an edit as saved. Versions are decimal strings, including beyond 2^53.
function receipt(path: string, payload: object, result: unknown) {
  if (!('operation_id' in payload)) return
  const input = payload as Record<string, unknown>
  const reply = result as Record<string, unknown> | null
  const next = (n: unknown) => String(BigInt(String(n)) + 1n)
  if (!reply) throw new ApiError(502)
  if (path === 'drafts') {
    const draft = payload as SaveDraft
    const saved = result as Draft
    if (
      saved.id !== draft.id ||
      saved.base_revision !== draft.expected_revision ||
      saved.version !== next(draft.expected_version) ||
      saved.policy?.id !== draft.policy.id ||
      !Array.isArray(saved.policy.rules) ||
      saved.policy.rules.length !== draft.policy.rules.length ||
      typeof saved.updated_at !== 'string' ||
      !Number.isFinite(Date.parse(saved.updated_at))
    )
      throw new ApiError(502)
    return
  }
  if (reply.revision !== next(input.expected_revision)) throw new ApiError(502)
  if (path === 'bindings' && (reply.key !== input.key || reply.policy !== input.policy))
    throw new ApiError(502)
  if (
    path === 'approve' &&
    (reply.name !== input.name ||
      typeof reply.policy !== 'string' ||
      !/^[A-Za-z0-9][A-Za-z0-9_.-]{0,95}$/.test(reply.policy))
  )
    throw new ApiError(502)
}

export function explain(error: unknown) {
  return error instanceof ApiError ? error.message : '连接异常，请检查网络后重试。'
}

export function query(path: string, filters: Record<string, string>) {
  const params = new URLSearchParams()
  for (const [key, value] of Object.entries(filters)) if (value) params.set(key, value)
  return path + '?' + params.toString()
}

// A client belongs to one sign-in. Disposing it cancels all outstanding reads.
export function connect(token: string, onExpired: () => void) {
  const lifetime = new AbortController()
  async function send<T>(path: string, data?: object): Promise<T> {
    const response = await fetch('/control/v1/' + path, {
      method: data ? 'POST' : 'GET',
      headers: {
        Accept: 'application/json',
        Authorization: 'Bearer ' + token,
        ...(data ? { 'Content-Type': 'application/json' } : {}),
      },
      body: data ? JSON.stringify(data) : undefined,
      signal: AbortSignal.any([lifetime.signal, AbortSignal.timeout(20000)]),
      mode: 'same-origin',
      redirect: 'error',
      credentials: 'omit',
      cache: 'no-store',
      referrerPolicy: 'same-origin',
    })
    if (response.status === 401 && !lifetime.signal.aborted) onExpired()
    if (!response.ok) throw new ApiError(response.status, (await response.json().catch(() => null))?.error)
    if (!response.headers.get('content-type')?.includes('application/json')) throw new ApiError(502)
    const result = await response.json()
    if (data) receipt(path, data, result)
    return result
  }
  return {
    send,
    close: () => {
      token = ''
      lifetime.abort()
    },
    session: () => send<Session>('session'),
    keys: () => send<Page<Key>>('keys'),
    presets: () => send<Page<Pick<Schema['Policy'], 'id' | 'name'>>>('policies'),
    summary: () => send<Summary>('summary'),
    requests: (cursor = '', key = '', state = '') =>
      send<Page<RequestRow>>(query('requests', { limit: '20', cursor, key, state })),
    request: <T extends RequestRow>(id: string) => send<T>('requests/' + encodeURIComponent(id)),
    bind: (expected_revision: string, key: string, policy: string, reason: string, operation_id: string) =>
      send<Binding>('bindings', { operation_id, expected_revision, key, policy, reason } satisfies Bind),
  }
}
export type Client = ReturnType<typeof connect>
