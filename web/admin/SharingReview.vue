<script setup lang="ts">
import { ref, shallowRef, watch } from 'vue'
import { ChevronDown, ChevronUp, Layers3 } from '@lucide/vue'
import { count } from '../shared/format'
import { ApiError, explain, type Client } from '../shared/sdk/client'
import type { Session, Sharing } from '../shared/sdk/types'

const props = defineProps<{ api: Client; session: Session }>()
const sections = [
  { id: 'models', title: '模型别名', note: '同一公开名可以对应不同协议。授权和报价按内部模型核对。' },
  { id: 'wallets', title: '共享钱包', note: '每个钱包只列一次。多把 Key 共用一份测试点数和并发上限。' },
  { id: 'capacity_pools', title: '共享池', note: '待核尝试仍占用并发，已经计入已占数。' },
] as const
const active = shallowRef<(typeof sections)[number]>(sections[0])
const expanded = ref(false)
const retry = ref(0)
const snapshot = shallowRef<Sharing>()
const error = ref('')

watch([expanded, () => props.session, retry], async ([open, session], _, onCleanup) => {
  snapshot.value = undefined
  error.value = ''
  if (!open || session.audience !== 'admin') return
  let current = true
  onCleanup(() => (current = false))
  try {
    const result = await props.api.send<Sharing>('sharing')
    if (!current) return
    if (result.generation !== session.generation) {
      error.value = '授权代次已变化，请先刷新页面再核对。'
      return
    }
    if (sections.some(({ id }) => !Array.isArray(result[id]))) throw new ApiError(502)
    snapshot.value = result
  } catch (e) {
    if (!current) return
    error.value =
      e instanceof ApiError && e.status === 404
        ? '当前服务未提供共享资源核对，仍可查看连接与模型。'
        : explain(e)
  }
})
</script>

<template>
  <section class="panel" aria-label="共享资源核对">
    <div class="panel-title">
      <div>
        <h2 class="row">
          <Layers3 />
          共享资源核对
        </h2>
        <p>查看模型别名、共享测试钱包和上游并发池。</p>
      </div>
      <button :aria-expanded="expanded" @click="expanded = !expanded">
        {{ expanded ? '收起核对' : '展开核对' }}
        <ChevronUp v-if="expanded" />
        <ChevronDown v-else />
      </button>
    </div>
    <template v-if="expanded">
      <div v-if="error" class="empty" role="alert">
        {{ error }}
        <button @click="retry++">重新读取</button>
      </div>
      <div v-else-if="!snapshot" class="empty" role="status">正在读取共享资源…</div>
      <template v-else>
        <div class="categories tight">
          <div class="segment" role="group" aria-label="核对项目">
            <button
              v-for="item in sections"
              :key="item.id"
              :aria-pressed="active.id === item.id"
              @click="active = item"
            >
              {{ item.title }} {{ count(snapshot[item.id].length) }}
            </button>
          </div>
          <small>{{ active.note }}</small>
        </div>
        <div v-if="!snapshot[active.id].length" class="empty">当前没有{{ active.title }}</div>
        <div class="table-wrap" v-else>
          <table aria-label="模型别名" v-if="active.id === 'models'">
            <thead>
              <tr>
                <th>公开名</th>
                <th>协议</th>
                <th>内部模型</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="model in snapshot.models" :key="model.id">
                <td>
                  <b>{{ model.public_name }}</b>
                </td>
                <td>{{ model.protocol }}</td>
                <td>{{ model.id }}</td>
              </tr>
            </tbody>
          </table>
          <table aria-label="共享钱包" v-else-if="active.id === 'wallets'">
            <thead>
              <tr>
                <th>钱包</th>
                <th>共用 Key</th>
                <th>并发上限</th>
                <th>期初</th>
                <th>可用</th>
                <th>冻结</th>
                <th>已消费</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="wallet in snapshot.wallets" :key="wallet.id">
                <td>
                  <b>{{ wallet.id }}</b>
                </td>
                <td class="members">{{ wallet.keys.join('、') || '—' }}</td>
                <td>{{ count(wallet.concurrency) }}</td>
                <td>{{ count(wallet.balance.opening) }}</td>
                <td>{{ count(wallet.balance.available) }}</td>
                <td>{{ count(wallet.balance.held) }}</td>
                <td>{{ count(wallet.balance.spent) }}</td>
              </tr>
            </tbody>
          </table>
          <table aria-label="共享池" v-else>
            <thead>
              <tr>
                <th>共享池</th>
                <th>并发上限</th>
                <th>已占</th>
                <th>其中待核</th>
                <th>连接目标</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="pool in snapshot.capacity_pools" :key="pool.id">
                <td>
                  <b>{{ pool.id }}</b>
                </td>
                <td>{{ count(pool.concurrency) }}</td>
                <td>{{ count(pool.held) }}</td>
                <td>
                  <span :class="{ 'tag warn': pool.unknown !== '0' }">{{ count(pool.unknown) }}</span>
                </td>
                <td class="members">{{ pool.targets.join('、') || '—' }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </template>
    </template>
  </section>
</template>

<style scoped>
.categories {
  padding: 0 clamp(16px, 3vw, 24px) 18px;
  align-items: flex-start;
}
.segment {
  flex-wrap: wrap;
}
.members {
  min-width: 150px;
  max-width: 340px;
  white-space: normal;
  overflow-wrap: anywhere;
}
</style>
