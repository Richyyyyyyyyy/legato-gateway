<script setup lang="ts">
import { computed, ref, shallowRef, watch } from 'vue'
import { ListFilter, Search, Network, KeyRound, Layers3, Server } from '@lucide/vue'
import type { Resources } from '../shared/sdk/types'
import type { Snapshot } from '../shared/useSession'
import { explain, type Client } from '../shared/sdk/client'
import { count, modeName, purchaseAmount } from '../shared/format'
import SharingReview from './SharingReview.vue'
const props = defineProps<{ keysOnly: boolean; api: Client; data: Snapshot }>()
defineEmits<{ inspect: [id: string]; edit: [id: string] }>()
const inventory = shallowRef<Resources>()
const error = ref('')
const filter = ref('')
const paused = ref(false)
function matches(...values: string[]) {
  return values.some((v) => v.toLowerCase().includes(filter.value.trim().toLowerCase()))
}
const keys = computed(() => props.data.keys.filter((k) => matches(k.id, k.policy, ...k.models, ...k.regions)))
const targets = computed(
  () =>
    inventory.value?.targets.filter(
      (t) => (!paused.value || t.suspended) && matches(t.id, t.connector, t.model, t.domain, t.region),
    ) ?? [],
)
let ticket = 0
async function load() {
  if (props.keysOnly) return
  const id = ++ticket
  inventory.value = undefined
  error.value = ''
  try {
    const result = await props.api.send<Resources>('resources')
    if (ticket === id) inventory.value = result
  } catch (e) {
    if (ticket === id) error.value = explain(e)
  }
}
watch(() => props.data, load, { immediate: true })
</script>
<template>
  <SharingReview v-if="!keysOnly" :api="api" :session="data.session" />
  <template v-if="keysOnly">
    <div class="between">
      <label class="row">
        <Search />
        <input
          v-model="filter"
          type="search"
          placeholder="筛选 Key、策略、模型或区域"
          aria-label="筛选 Key、策略、模型或区域"
        />
      </label>
      <small>共 {{ keys.length }} 把 Key</small>
    </div>
    <div v-if="keys.length" class="grid2">
      <section v-for="k in keys" :key="k.id" class="panel stack pad">
        <div class="between">
          <h2 class="row wrap">
            <KeyRound />
            {{ k.id }}
          </h2>
          <span class="tag">{{ modeName(k.mode) }}</span>
        </div>
        <dl class="facts">
          <dt>模型</dt>
          <dd>{{ k.models.join('、') || '—' }}</dd>
          <dt>区域</dt>
          <dd>{{ k.regions.join('、') || '—' }}</dd>
          <dt>生效策略</dt>
          <dd>
            <span class="tag accent">{{ k.policy }}</span>
          </dd>
          <dt>可绑定</dt>
          <dd>{{ k.can_bind ? k.allowed_policies.join('、') || '暂无' : '只读' }}</dd>
          <template v-if="k.balance">
            <dt>测试点数</dt>
            <dd>
              可用 {{ count(k.balance.available) }} · 冻结 {{ count(k.balance.held) }} · 已消费
              {{ count(k.balance.spent) }}
            </dd>
          </template>
        </dl>
        <div class="actions">
          <button @click="$emit('inspect', k.id)">请求记录</button>
          <button class="primary" @click="$emit('edit', k.id)">查看策略</button>
        </div>
      </section>
    </div>
    <div class="empty panel" v-else>
      <KeyRound />
      当前范围没有匹配的 Key
    </div>
  </template>
  <div class="empty panel" role="alert" v-else-if="error">
    {{ error }}
    <button @click="load">重试</button>
  </div>
  <div class="empty panel" role="status" v-else-if="!inventory">正在读取资源…</div>
  <template v-else>
    <p v-if="inventory.procurement.purchases_stopped" class="notice warn wrap" role="alert">
      已暂停新增采购。供应商账单超过单笔上限或采购总额上限。请核对采购池
      {{ inventory.procurement.pool }} 的账单和未决费用。
      <span v-if="inventory.procurement.excess !== '0'">
        累计单笔超额 {{ purchaseAmount(inventory.procurement.excess, inventory.procurement.scale) }}
        {{ inventory.procurement.currency === 'TEST' ? '测试点数' : inventory.procurement.currency }}。
      </span>
    </p>
    <div class="grid3">
      <section class="panel pad tight">
        <h3 class="row">
          <Network />
          连接目标
        </h3>
        <strong>{{ inventory.targets.length }}</strong>
        <small>其中 {{ inventory.targets.filter((t) => t.suspended).length }} 个已暂停</small>
      </section>
      <section class="panel pad tight">
        <h3 class="row">
          <Server />
          待处理请求
        </h3>
        <strong>{{ count(inventory.pending) }}</strong>
        <small>上限 {{ count(inventory.pending_limit) }} 个</small>
      </section>
      <section class="panel pad tight">
        <h3 class="row">
          <Layers3 />
          采购上限 ·
          {{ inventory.procurement.currency === 'TEST' ? '测试点数' : inventory.procurement.currency }}
        </h3>
        <strong :class="{ large: inventory.procurement.ceiling.length > 12 }">
          {{ purchaseAmount(inventory.procurement.ceiling, inventory.procurement.scale) }}
        </strong>
        <small>
          已确认 {{ purchaseAmount(inventory.procurement.confirmed, inventory.procurement.scale) }} · 待确认
          {{ purchaseAmount(inventory.procurement.pending, inventory.procurement.scale) }}
        </small>
        <small v-if="inventory.procurement.attempt_limit !== '0'">
          已发许可 {{ count(inventory.procurement.permits) }} /
          {{ count(inventory.procurement.attempt_limit) }} · {{ inventory.procurement.pool }}
        </small>
        <small v-if="inventory.procurement.currency === 'TEST'">
          1 个采购单位 = 1 个测试点。采购与客户余额分开记账。
        </small>
        <small v-else-if="inventory.procurement.scale">
          1 个采购单位 = {{ purchaseAmount('1', inventory.procurement.scale) }}
          {{ inventory.procurement.currency }}
        </small>
      </section>
    </div>
    <section class="panel">
      <div class="panel-title">
        <h2>连接明细</h2>
        <div class="actions">
          <label class="check">
            <input v-model="paused" type="checkbox" />
            仅暂停
          </label>
          <label class="row">
            <ListFilter />
            <input v-model="filter" type="search" placeholder="目标、模型或区域" aria-label="筛选连接" />
          </label>
        </div>
      </div>
      <div class="table-wrap" v-if="targets.length">
        <table aria-label="连接明细">
          <thead>
            <tr>
              <th>连接目标</th>
              <th>连接器</th>
              <th>模型</th>
              <th>区域</th>
              <th>故障域</th>
              <th>优先级</th>
              <th>并发上限</th>
              <th>状态</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="t in targets" :key="t.id">
              <td>
                <b>{{ t.id }}</b>
              </td>
              <td>{{ t.connector }}</td>
              <td>{{ t.model }}</td>
              <td>{{ t.region }}</td>
              <td>{{ t.domain }}</td>
              <td>{{ t.priority }}</td>
              <td>{{ t.concurrency }}</td>
              <td>
                <span :class="['tag status', t.suspended ? 'warn' : 'ok']">
                  {{ t.suspended ? '已暂停' : '未暂停' }}
                </span>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <div v-else class="empty">没有匹配的连接</div>
    </section>
    <section class="panel">
      <div class="panel-title">
        <h2>模型目录</h2>
        <small>输入、输出以模型单位计</small>
      </div>
      <div v-if="inventory.models.length" class="table-wrap">
        <table aria-label="模型目录">
          <thead>
            <tr>
              <th>模型</th>
              <th>协议</th>
              <th>输入上限</th>
              <th>输出上限</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="m in inventory.models" :key="m.id">
              <td>
                <b>{{ m.id }}</b>
              </td>
              <td>{{ m.protocol }}</td>
              <td>
                {{ count(m.max_input)
                }}{{ m.unit === 'image' ? ' 字节（UTF-8）' : m.unit === 'call' ? ' 字节' : '' }}
              </td>
              <td>
                {{ count(m.max_output) }}{{ m.unit === 'image' ? ' 张' : m.unit === 'call' ? ' 条' : '' }}
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <div v-else class="empty">尚未安装模型</div>
    </section>
  </template>
</template>
<style scoped>
strong {
  font-size: 28px;
  line-height: 1.2;
  overflow-wrap: anywhere;
}
small {
  overflow-wrap: anywhere;
}
section.pad {
  container-type: inline-size;
}
strong.large {
  font-size: clamp(15px, 7cqw, 23px);
}
input[type='search'] {
  width: min(270px, 65vw);
}
h2 .lucide,
h3 .lucide {
  color: var(--accent);
}
</style>
