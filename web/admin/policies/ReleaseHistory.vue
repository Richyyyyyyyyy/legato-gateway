<script setup lang="ts">
import { ref, shallowRef, watch, computed } from 'vue'
import { RotateCcw, History } from '@lucide/vue'
import { type Client, query, explain } from '../../shared/sdk/client'
import { stamp } from '../../shared/format'
import type { Page } from '../../shared/sdk/types'
import type { Snapshot } from '../../shared/useSession'
import ApplyDialog from './ApplyDialog.vue'
import { names, type CatalogPolicy } from './behavior'
import { scopeName, type Publication, type Scopes, type Published } from './range'

const props = defineProps<{ api: Client; data: Snapshot; pending: boolean }>()
const emit = defineEmits<{ published: [binding: Published]; refresh: [] }>()
const busy = ref(false)
const error = ref('')
const items = ref<Publication[]>([])
const catalog = shallowRef<CatalogPolicy[]>([])
const label = computed(() => names(catalog.value))
const scopes = shallowRef<Scopes>()
const cursor = ref('')
const action = shallowRef<Publication>()
let generation = 0
async function load(next = '') {
  const version = ++generation
  error.value = ''
  busy.value = true
  if (!next) {
    cursor.value = ''
    items.value = []
  }
  try {
    const [page, policies, scope] = await Promise.all([
      props.api.send<Page<Publication>>(query('publications', { limit: '20', cursor: next })),
      props.api.send<Page<CatalogPolicy>>('policies'),
      props.api.send<Scopes>('scopes'),
    ])
    if (version === generation) {
      items.value.push(...page.items)
      cursor.value = page.next_cursor ?? ''
      catalog.value = policies.items
      scopes.value = scope
    }
  } catch (e) {
    if (version === generation) error.value = explain(e)
  } finally {
    if (version === generation) busy.value = false
  }
}
function published(v: Published) {
  action.value = undefined
  emit('published', v)
}
function refresh() {
  action.value = undefined
  emit('refresh')
}
watch(
  () => props.data,
  () => {
    action.value = undefined
    load()
  },
  { immediate: true },
)
</script>
<template>
  <section class="panel">
    <div class="panel-title">
      <h2>范围变更</h2>
      <span class="tag accent">当前版本 v{{ data.session.revision }}</span>
    </div>
    <template v-if="scopes">
      <article v-for="event in items" :key="event.revision" class="entry">
        <History />
        <div class="grow tight">
          <div class="between">
            <div class="actions">
              <strong>v{{ event.revision }}</strong>
              <span class="tag">{{ scopeName(scopes, event.scope) }}</span>
              <b class="wrap">
                {{
                  event.rollback_revision
                    ? '回滚 v' + event.rollback_revision + ' 的变更'
                    : event.policy
                      ? label(event.policy)
                      : '恢复继承'
                }}
              </b>
            </div>
            <time>{{ stamp(event.created_at, 'full') }}</time>
          </div>
          <div class="between">
            <div class="wrap">
              <p>{{ event.actor }} · {{ event.reason }}</p>
              <small>变更 {{ event.changed }} 把 Key</small>
              <details v-if="event.scope.kind === 'keys' && event.scope.keys.length > 1">
                <summary>查看目标</summary>
                {{ event.scope.keys.join('、') }}
              </details>
            </div>
            <button
              v-if="data.session.permissions.includes('bind') && event.generation === data.session.generation"
              :disabled="pending || busy"
              @click="action = event"
            >
              <RotateCcw />
              回滚 v{{ event.revision }}
            </button>
          </div>
        </div>
      </article>
    </template>
    <div v-if="error" role="alert" class="empty">
      {{ error }}
      <button @click="load(cursor)">重试</button>
    </div>
    <div class="empty" role="status" v-else-if="busy">正在读取发布记录…</div>
    <div class="empty" v-else-if="items.length === 0">
      <History />
      暂无范围变更
    </div>
    <div class="more" v-else-if="cursor"><button @click="load(cursor)">加载更多</button></div>
  </section>
  <ApplyDialog
    v-if="action && scopes"
    :api="api"
    :catalog="catalog"
    :scopes="scopes"
    :target="{ rollback: action, policy: '' }"
    @refresh="refresh"
    @close="action = undefined"
    @published="published"
  />
</template>
<style scoped>
.entry {
  display: flex;
  gap: 16px;
  align-items: flex-start;
  padding: 22px;
  border-top: 1px solid var(--line);
}
.entry > .lucide {
  margin-top: 2px;
  color: var(--accent);
}
time {
  font-size: 12px;
  color: var(--muted);
}
p,
details {
  font-size: 13px;
}
summary {
  cursor: pointer;
  color: var(--accent);
}
.more {
  text-align: center;
  padding: 12px;
}
@media (max-width: 580px) {
  .entry {
    padding: 16px;
    gap: 9px;
  }
  .panel-title select {
    max-width: 45vw;
  }
}
</style>
