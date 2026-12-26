<script setup lang="ts">
import { ref, watch, computed } from 'vue'
import { ChevronRight, ChevronLeft, Search, Inbox, ArrowRight } from '@lucide/vue'
import type { Client } from './sdk/client'
import { explain } from './sdk/client'
import type { Key, RequestRow, Page } from './sdk/types'
import { count, stamp, stateText } from './format'
import StatusTag from './StatusTag.vue'

const props = defineProps<{
  api: Client
  first: Page<RequestRow>
  keys: Key[]
  compact?: boolean
  initialKey?: string
  initialState?: string
}>()
const emit = defineEmits<{ select: [id: string]; more: [] }>()
const key = ref(props.initialKey ?? '')
const state = ref(props.initialState ?? '')
const lookup = ref('')
const busy = ref(false)
const error = ref('')
const cursors = ref<string[]>([''])
const page = ref(props.first)
const rows = computed(() => (props.compact ? page.value.items.slice(0, 6) : page.value.items))
const statuses = ['planned', 'sent', 'declined', 'succeeded', 'unknown', 'canceled']

let revision = 0
async function load(next: string[] = ['']) {
  const version = ++revision
  error.value = ''
  const cursor = next.at(-1) ?? ''
  busy.value = true
  try {
    const results =
      !cursor && !key.value && !state.value
        ? props.first
        : await props.api.requests(cursor, key.value, state.value)
    if (version === revision) {
      page.value = results
      cursors.value = next
    }
  } catch (e) {
    if (version === revision) error.value = explain(e)
  } finally {
    if (version === revision) busy.value = false
  }
}
watch([key, state, () => props.first], () => load(), { immediate: true })
function find() {
  const id = lookup.value.trim()
  if (id && id !== '.' && id !== '..') emit('select', id)
}
</script>
<template>
  <section class="panel list">
    <div v-if="compact" class="panel-title">
      <h2>最近请求</h2>
      <button class="link" @click="emit('more')">
        全部请求
        <ArrowRight />
      </button>
    </div>
    <div v-else class="panel-title filters">
      <form class="row" @submit.prevent="find">
        <input
          v-model.trim="lookup"
          maxlength="96"
          pattern="[A-Za-z0-9][A-Za-z0-9_.\-]{0,95}"
          title="请输入完整请求号，只允许字母、数字、点、下划线和连字符"
          placeholder="输入完整请求号"
          aria-label="完整请求号"
          required
        />
        <button type="submit" :disabled="!lookup.trim()">
          <Search />
          查找
        </button>
      </form>
      <div class="row">
        <select aria-label="按 Key 筛选" v-model="key">
          <option value="">全部 Key</option>
          <option v-for="k in keys" :key="k.id" :value="k.id">{{ k.id }}</option>
        </select>
        <select aria-label="按请求状态筛选" v-model="state">
          <option value="">全部状态</option>
          <option v-for="s in statuses" :key="s" :value="s">{{ stateText(s) }}</option>
        </select>
      </div>
    </div>
    <div class="empty" role="status" v-if="busy">正在读取请求…</div>
    <div class="empty" role="alert" v-else-if="error">
      {{ error }}
      <button @click="load()">重试</button>
    </div>
    <div class="empty" v-else-if="!rows.length">
      <Inbox />
      当前范围内还没有请求
    </div>
    <div v-else class="table-wrap">
      <table aria-label="请求记录">
        <thead>
          <tr>
            <th>请求号</th>
            <th>模型 / Key</th>
            <th>请求状态</th>
            <th>响应写出</th>
            <th>用量证据</th>
            <th>结算状态</th>
            <th>创建时间</th>
            <th aria-label="查看"></th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="row in rows" :key="row.request_id" @click="emit('select', row.request_id)">
            <td>
              <button class="link" :title="row.request_id">
                <span class="code">{{ row.request_id }}</span>
              </button>
            </td>
            <td>
              <b>{{ row.model }}</b>
              <small>{{ row.key }}</small>
            </td>
            <td><StatusTag :value="row.state" /></td>
            <td data-name="响应">{{ stateText(row.delivery) }}</td>
            <td data-name="用量">{{ stateText(row.evidence?.state ?? 'absent') }}</td>
            <td data-name="结算">
              {{ stateText(row.settlement) }}
              <small v-if="row.posted != null">{{ count(row.posted) }} 点</small>
            </td>
            <td>
              <time :datetime="row.created_at">{{ stamp(row.created_at) }}</time>
            </td>
            <td><ChevronRight aria-hidden="true" /></td>
          </tr>
        </tbody>
      </table>
    </div>
    <footer v-if="!compact && !error && !busy" class="pagination">
      <span>第 {{ cursors.length }} 页 · {{ rows.length }} 条</span>
      <div class="actions">
        <button :disabled="cursors.length === 1" @click="load(cursors.slice(0, -1))">
          <ChevronLeft />
          上一页
        </button>
        <button
          :disabled="!page.next_cursor"
          @click="page.next_cursor && load([...cursors, page.next_cursor])"
        >
          下一页
          <ChevronRight />
        </button>
      </div>
    </footer>
  </section>
</template>
<style scoped>
.filters .row {
  min-width: 0;
  max-width: 100%;
}
.filters input {
  width: 245px;
}
.filters button {
  flex: none;
}
.filters select {
  max-width: 230px;
}
.list {
  container-type: inline-size;
}
tr {
  cursor: pointer;
}
td .code {
  max-width: clamp(108px, 14vw, 214px);
  overflow: hidden;
  text-overflow: ellipsis;
}
td b,
td small {
  display: block;
  max-width: 170px;
  overflow: hidden;
  text-overflow: ellipsis;
}
time,
td .lucide {
  color: var(--muted);
  font-size: 12px;
}
td {
  padding-block: 12px;
}
@container (max-width:860px) {
  table,
  tbody {
    display: block;
  }
  thead {
    position: absolute;
    clip-path: inset(50%);
    width: 1px;
    height: 1px;
    overflow: hidden;
  }
  tbody tr {
    padding: 14px 18px;
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: 10px 8px;
    border-top: 1px solid var(--line-soft);
    align-items: center;
  }
  tbody tr td {
    padding: 0;
    border: none;
  }
  td:nth-child(1) {
    grid-column: 1/3;
    grid-row: 1;
  }
  td:nth-child(2) {
    grid-column: 1/3;
    grid-row: 2;
    display: flex;
    align-items: baseline;
    gap: 6px;
  }
  td:nth-child(3) {
    grid-column: 3;
    grid-row: 1;
    text-align: right;
  }
  td:nth-child(7) {
    grid-column: 3;
    grid-row: 2;
    text-align: right;
  }
  td:nth-child(8) {
    display: none;
  }
  td .code {
    max-width: 55cqw;
  }
  td[data-name] {
    font-size: 12px;
  }
  td[data-name]:before {
    display: block;
    content: attr(data-name);
    font-size: 11px;
    color: var(--muted);
    margin-bottom: 3px;
  }
  td[data-name] small {
    display: none;
  }
  time {
    font-size: 11px;
  }
}
@container (max-width:600px) {
  .filters .row {
    width: 100%;
  }
  .filters input,
  .filters select {
    flex: 1;
    width: 0;
    max-width: none;
  }
  .filters input,
  .filters select {
    font-size: 14px;
  }
}
@container (max-width:346px) {
  tbody tr {
    padding: 13px 12px;
  }
  time {
    font-size: 10px;
  }
  .tag {
    font-size: 11px;
    padding: 3px 5px;
  }
}
</style>
