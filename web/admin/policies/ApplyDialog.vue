<script setup lang="ts">
import { computed, ref, shallowRef, watch, onMounted } from 'vue'
import { ArrowRight, ArrowLeft, Layers3, AlertTriangle, Send } from '@lucide/vue'
import SheetDialog from '../../shared/SheetDialog.vue'
import type { Schema } from '../../shared/sdk/types'
import { explain, ApiError, uncertainWrite, type Client } from '../../shared/sdk/client'
import {
  scopeName,
  sources,
  groupName,
  outcomes,
  explanation,
  type Scopes,
  type Impact,
  type Target,
  type Scope,
  type Published,
} from './range'
import { names, type CatalogPolicy } from './behavior'
const props = defineProps<{ api: Client; catalog: CatalogPolicy[]; scopes: Scopes; target: Target }>()
const emit = defineEmits<{ close: []; published: [result: Published]; refresh: [] }>()
const name = computed(() => names(props.catalog))
const rollback = props.target.rollback
const initial = props.target.scope
const kind = ref<Scope['kind']>(initial?.kind ?? 'keys')
const multi = ref(initial?.kind === 'keys' && initial.keys.length !== 1)
const group = ref(initial?.kind === 'group' ? initial.group : (props.scopes.groups[0]?.id ?? ''))
const selected = ref<string[]>(initial?.kind === 'keys' ? [...initial.keys] : [])
const policy = ref(props.target.policy)
const search = ref('')
const note = ref('')
const error = ref('')
const pending = ref(false)
const stale = ref(false)
const impact = shallowRef<Impact>()
const filter = ref('')
const allowed = computed(
  () => impact.value?.allowed && !impact.value.items.some((row) => row.status === 'blocked'),
)
const scope = computed<Scope>(() => {
  if (kind.value === 'group') return { kind: 'group', group: group.value }
  if (kind.value === 'site') return { kind: 'site' }
  return { kind: 'keys', keys: selected.value }
})
const payload = computed<Schema['ImpactRequest']>(() => {
  const expected_revision = props.scopes.revision
  return rollback
    ? { expected_revision, rollback_revision: rollback.revision }
    : { expected_revision, scope: scope.value, policy: policy.value }
})
watch(payload, () => {
  impact.value = undefined
  error.value = ''
  note.value = ''
  filter.value = ''
})
const valid = computed(() =>
  kind.value === 'keys'
    ? selected.value.length > 0 && selected.value.length <= 256
    : kind.value === 'site' || !!group.value,
)
const reasonOK = computed(
  () => note.value.trim() && [...note.value.trim()].length <= 240 && !/\p{Cc}/u.test(note.value),
)
const rows = computed(
  () => impact.value?.items.filter((item) => !filter.value || item.status === filter.value) ?? [],
)
const visible = computed(() =>
  props.scopes.keys.filter((k) =>
    [k.id, groupName(props.scopes, k.group)].some((s) =>
      s.toLowerCase().includes(search.value.trim().toLowerCase()),
    ),
  ),
)
function choose(value: Scope['kind'], many = false) {
  multi.value = many
  kind.value = value
  if (!many) selected.value = []
}
function fail(e: unknown, write = false) {
  stale.value = e instanceof ApiError && e.status === 409
  error.value = explain(e)
  if (write && uncertainWrite(e)) {
    error.value += ' 发布结果尚未确认，请刷新检查发布记录。'
    stale.value = true
  }
}
async function inspect() {
  if (pending.value || stale.value || (!rollback && !valid.value)) return
  pending.value = true
  error.value = ''
  try {
    const response = await props.api.send<Impact>('impact', payload.value)
    if (response.revision !== props.scopes.revision || response.generation !== props.scopes.generation)
      throw new ApiError(409)
    impact.value = response
  } catch (e) {
    fail(e)
  } finally {
    pending.value = false
  }
}
async function publish() {
  if (pending.value || !allowed.value || !reasonOK.value || stale.value) return
  error.value = ''
  pending.value = true
  try {
    const body: Schema['Publish'] | Schema['Rollback'] = {
      ...payload.value,
      operation_id: crypto.randomUUID(),
      reason: note.value.trim(),
    }
    const result = await props.api.send<Published>(rollback ? 'rollback' : 'publish', body)
    emit('published', result)
  } catch (e) {
    fail(e, true)
  } finally {
    pending.value = false
  }
}
onMounted(() => {
  if (rollback) inspect()
})
</script>
<template>
  <SheetDialog
    :title="rollback ? '回滚 v' + rollback.revision + ' 的变更' : impact ? '核对发布影响' : '应用策略'"
    :busy="pending"
    wide
    @close="emit('close')"
  >
    <form class="stack" v-if="!impact && !rollback" @submit.prevent="inspect">
      <fieldset class="stack" :disabled="pending || stale">
        <label>
          使用策略
          <select v-model="policy">
            <option v-for="p in catalog" :key="p.id" :value="p.id">{{ name(p.id) }}</option>
            <option value="">{{ kind === 'site' ? '恢复初始配置' : '撤销单独指定，恢复继承' }}</option>
          </select>
        </label>
        <label v-if="kind === 'keys' && !multi">
          应用到哪把 Key？
          <select
            required
            :value="selected[0] ?? ''"
            @change="selected = [($event.target as HTMLSelectElement).value]"
          >
            <option value="" disabled>选择要变更的 Key</option>
            <option v-for="k in scopes.keys" :key="k.id" :value="k.id">
              {{ k.id }} · 当前{{ name(k.effective) }}
            </option>
          </select>
        </label>
        <details :open="kind !== 'keys' || multi">
          <summary>高级范围（实验）</summary>
          <div class="segment">
            <button type="button" :aria-pressed="kind === 'keys' && !multi" @click="choose('keys')">
              一把 Key
            </button>
            <button type="button" :aria-pressed="kind === 'keys' && multi" @click="choose('keys', true)">
              多把 Key
            </button>
            <button
              type="button"
              v-if="scopes.groups.length"
              :aria-pressed="kind === 'group'"
              @click="choose('group')"
            >
              按分组
            </button>
            <button type="button" :aria-pressed="kind === 'site'" @click="choose('site')">站点默认</button>
          </div>
        </details>
        <div v-if="kind === 'keys' && multi" class="tight">
          <div class="between">
            <input
              v-model="search"
              type="search"
              placeholder="搜索 Key 或分组"
              aria-label="搜索 Key 或分组"
            />
            <small>已选 {{ selected.length }} / 256</small>
          </div>
          <div class="list tight">
            <label class="check" v-for="k in visible" :key="k.id">
              <input
                type="checkbox"
                v-model="selected"
                :value="k.id"
                :disabled="selected.length >= 256 && !selected.includes(k.id)"
              />
              <span class="wrap">{{ k.id }}</span>
              <small>{{ name(k.effective) }} · {{ sources[k.source] }}</small>
            </label>
          </div>
        </div>
        <label v-else-if="kind === 'group'">
          选择分组
          <select v-model="group" required>
            <option v-for="g in scopes.groups" :key="g.id" :value="g.id">{{ g.name }}</option>
          </select>
        </label>
        <p v-if="kind !== 'keys'" class="notice">
          <Layers3 />
          更具体的设置将保留。发布前可逐条核对影响。
        </p>
        <button class="primary" :disabled="!valid">
          查看影响
          <ArrowRight />
        </button>
      </fieldset>
    </form>
    <div v-if="pending && !impact" role="status">正在检查影响范围…</div>
    <template v-if="impact">
      <div class="between">
        <h3 class="wrap">{{ scopeName(scopes, impact.scope) }}</h3>
        <span class="tag">当前 v{{ impact.revision }}</span>
      </div>
      <p v-if="rollback">恢复这次发布前该范围的设置，其他范围保持现状。确认后生成新版本。</p>
      <p v-else class="wrap">
        {{
          impact.policy
            ? '应用「' + name(impact.policy) + '」'
            : impact.scope.kind === 'site'
              ? '恢复初始配置'
              : '撤销当前指定，恢复继承'
        }}
      </p>
      <div class="numbers">
        <button
          type="button"
          v-for="(label, state) in outcomes"
          :key="state"
          :aria-pressed="filter === state"
          @click="filter = filter === state ? '' : state"
        >
          <b>{{ impact.items.filter((row) => row.status === state).length }}</b>
          {{ label }}
        </button>
      </div>
      <div class="list" tabindex="0" role="region" aria-label="受影响的 Key">
        <div class="item" v-for="item in rows" :key="item.key">
          <div>
            <b>{{ item.key }}</b>
            <small>{{ groupName(scopes, item.group) }}</small>
          </div>
          <div>
            {{ name(item.before) }}
            <small>{{ sources[item.source_before] }}</small>
          </div>
          <ArrowRight />
          <div>
            {{ name(item.after) }}
            <small>{{ sources[item.source_after] }}</small>
          </div>
          <div>
            <span :class="['tag', item.status === 'blocked' ? 'fail' : item.status === 'change' ? 'ok' : '']">
              {{ outcomes[item.status] }}
            </span>
            <small v-if="item.reason">{{ explanation(item.reason) }}</small>
          </div>
        </div>
        <small v-if="!rows.length">此项没有匹配的 Key。</small>
      </div>
      <div v-if="!allowed" class="notice warn">
        <AlertTriangle />
        {{
          impact.items.some((r) => r.status === 'blocked')
            ? '存在冲突，所有变更都不会提交。'
            : '所选范围的设置没有变化，无需发布。'
        }}
      </div>
      <form v-else class="tight" @submit.prevent="publish">
        <label>
          变更原因
          <input
            v-model="note"
            required
            placeholder="填写本次调整的原因，不要包含敏感信息"
            :disabled="pending || stale"
          />
        </label>
        <small v-if="note && !reasonOK" class="error">填写 1 至 240 个可显示字符。</small>
        <small>整批一次生效，只影响新请求。</small>
        <button class="primary" :disabled="!reasonOK || pending || stale">
          <Send />
          {{ pending ? '提交中…' : rollback ? '确认回滚' : '确认发布' }}
        </button>
      </form>
      <button v-if="!rollback && !stale" type="button" :disabled="pending" @click="impact = undefined">
        <ArrowLeft />
        重新选择范围
      </button>
    </template>
    <p v-if="error" role="alert" class="notice error">{{ error }}</p>
    <button v-if="stale" @click="emit('refresh')">刷新版本</button>
  </SheetDialog>
</template>
<style scoped>
summary {
  cursor: pointer;
  font-weight: 600;
  color: var(--muted);
  font-size: 13px;
}
.segment {
  margin-top: 10px;
  flex-wrap: wrap;
}
.list {
  max-height: 32vh;
  overflow: auto;
  border: 1px solid var(--line);
  border-radius: 10px;
  padding: 14px;
}
.numbers {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 10px;
}
.numbers button {
  display: grid;
  font-size: 12px;
  color: var(--muted);
  gap: 4px;
}
.numbers button[aria-pressed='true'] {
  background: var(--tint);
  color: var(--accent);
  border-color: var(--accent);
}
.numbers b {
  font-size: 20px;
}
.item {
  display: grid;
  grid-template-columns: 1fr 1fr auto 1fr 100px;
  gap: 12px;
  align-items: center;
  padding-block: 10px;
  font-size: 13px;
  overflow-wrap: anywhere;
}
.item + .item {
  border-top: 1px solid var(--line);
}
.item small {
  display: block;
}
.item .lucide {
  color: var(--muted);
}
@media (max-width: 600px) {
  .item {
    grid-template-columns: 1fr auto 1fr;
  }
  .item > div:first-child {
    grid-row: 1;
    grid-column: 1/3;
  }
  .item > div:last-child {
    grid-row: 1;
    grid-column: 3;
  }
  .numbers {
    gap: 5px;
  }
  .numbers button {
    padding: 8px 2px;
  }
}
</style>
