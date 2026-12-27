import { shallowRef, ref, onUnmounted } from 'vue'
import { connect, explain, ApiError, type Client } from './sdk/client'
import type { Session, Key, Summary, RequestRow, Page } from './sdk/types'

export interface Snapshot {
  session: Session
  keys: Key[]
  presetNames: ReadonlyMap<string, string>
  summary: Summary
  requests: Page<RequestRow>
  updated: Date
}

export function useSession(audience: Session['audience']) {
  const client = shallowRef<Client>()
  const data = shallowRef<Snapshot>()
  const error = ref('')
  const pending = ref(false)
  let generation = 0

  function signOut(message = '') {
    generation++
    client.value?.close()
    client.value = undefined
    data.value = undefined
    error.value = message
    pending.value = false
  }

  async function refresh(token?: string) {
    if (pending.value) return
    const version = ++generation
    if (token) {
      client.value = connect(token, () => signOut('凭证无效或已过期，请重新登录。'))
    }
    const api = client.value
    if (!api) return
    pending.value = true
    error.value = ''
    try {
      const session = await api.session()
      if (session.audience !== audience) throw new ApiError(403)
      const [keys, summary, requests, presets] = await Promise.all([
        api.keys(),
        api.summary(),
        api.requests(),
        audience === 'user' ? api.presets() : undefined,
      ])
      if (version !== generation) return
      const presetNames = new Map<string, string>()
      for (const item of presets?.items ?? []) {
        if (item.name) presetNames.set(item.id, item.name)
      }
      data.value = { session, keys: keys.items, presetNames, summary, requests, updated: new Date() }
    } catch (err) {
      if (version !== generation) return
      if (!data.value || (err instanceof ApiError && err.status === 403)) signOut(explain(err))
      else error.value = '刷新失败，正在显示上次读取的数据。' + explain(err)
    } finally {
      if (version === generation) pending.value = false
    }
  }

  function onPageHide(event: PageTransitionEvent) {
    if (event.persisted) signOut()
  }
  window.addEventListener('pagehide', onPageHide)
  onUnmounted(() => {
    window.removeEventListener('pagehide', onPageHide)
    signOut()
  })
  return { client, data, pending, error, refresh, signOut }
}
