<script setup lang="ts">
import { ref, computed, watch } from 'vue'
import { KeyRound, LockKeyhole, ArrowRight, SlidersHorizontal, Search, Check } from '@lucide/vue'
import type { Client } from '../shared/sdk/client'
import type { Binding, Key } from '../shared/sdk/types'
import type { Snapshot } from '../shared/useSession'
import { count, modeName } from '../shared/format'
import PublishDialog from '../shared/PublishDialog.vue'

const props = defineProps<{ data: Snapshot; api: Client; busy: boolean }>()
const emit = defineEmits<{ bound: [binding: Binding]; inspect: [key: string]; refresh: [] }>()
const target = ref<Key>()
const keyword = ref('')
const policy = ref('')
const visible = computed(() =>
  props.data.keys.filter((k) =>
    [k.id, ...k.models].some((m) => m.toLowerCase().includes(keyword.value.toLowerCase().trim())),
  ),
)
const canChange = (key: Key) =>
  key.mode === 'standalone' && key.can_bind && key.allowed_policies.some((p) => p !== key.policy)
watch(
  () => props.data,
  () => (target.value = undefined),
)
function change(k: Key, next: string) {
  if (!canChange(k) || !k.allowed_policies.includes(next) || next === k.policy) return
  target.value = k
  policy.value = next
}
function bound(updated: Binding) {
  target.value = undefined
  emit('bound', updated)
}
</script>
<template>
  <div class="between">
    <label class="row">
      <Search class="muted" />
      <input v-model="keyword" placeholder="筛选 Key 或模型" aria-label="筛选 Key 或模型" type="search" />
    </label>
    <small>显示 {{ visible.length }} 把 Key</small>
  </div>
  <div class="grid2">
    <section class="panel pad stack" v-for="k in visible" :key="k.id">
      <div class="between">
        <div class="row">
          <KeyRound class="key" />
          <h2 class="wrap">{{ k.id }}</h2>
        </div>
        <span class="tag">{{ modeName(k.mode) }}</span>
      </div>
      <div class="balance" v-if="k.balance && k.mode === 'standalone'">
        <div>
          <small>可用测试点数</small>
          <b>{{ count(k.balance.available) }}</b>
        </div>
        <div>
          <small>冻结</small>
          <b>{{ count(k.balance.held) }}</b>
        </div>
        <div>
          <small>已消费</small>
          <b>{{ count(k.balance.spent) }}</b>
        </div>
      </div>
      <small v-else-if="k.mode === 'standalone'">共享测试点数不在 Key 页显示。</small>
      <dl class="facts">
        <dt>可用模型</dt>
        <dd class="actions">
          <span v-for="m in k.models" :key="m" class="tag accent">{{ m }}</span>
          <span v-if="!k.models.length">暂无授权模型</span>
        </dd>
        <dt>可用区域</dt>
        <dd>{{ k.regions.join('、') || '—' }}</dd>
        <template v-if="!canChange(k) || !k.allowed_policies.includes(k.policy)">
          <dt>生效预设</dt>
          <dd class="wrap">{{ data.presetNames.get(k.policy) ?? k.policy }}</dd>
        </template>
      </dl>
      <hr />
      <div class="tight" v-if="canChange(k)">
        <h3 class="row">
          <SlidersHorizontal />
          切换预设
        </h3>
        <div class="options">
          <button
            v-for="p in k.allowed_policies"
            :key="p"
            :disabled="p === k.policy || busy"
            :class="{ selected: p === k.policy }"
            @click="change(k, p)"
          >
            <span class="option-text">
              <span>{{ data.presetNames.get(p) ?? p }}</span>
              <small v-if="data.presetNames.has(p)">{{ p }}</small>
            </span>
            <span v-if="p === k.policy" class="tag accent">
              <Check />
              已生效
            </span>
            <ArrowRight v-else />
          </button>
        </div>
        <small>切换只影响这把 Key。若要重新跟随分组或站点设置，请联系管理员清除单独指定。</small>
      </div>
      <div class="notice" v-else>
        <LockKeyhole />
        {{ k.mode === 'delegated' ? '委托 Key 由管理员指定预设，只能查看。' : '当前没有其他可切换的预设。' }}
      </div>
      <div>
        <button class="link" @click="emit('inspect', k.id)">
          查看此 Key 的请求
          <ArrowRight />
        </button>
      </div>
    </section>
  </div>
  <div v-if="!visible.length" class="empty">
    <KeyRound />
    {{ keyword ? '没有匹配的 Key' : '当前没有授权 Key' }}
  </div>
  <PublishDialog
    v-if="target"
    :target="target"
    :policy="policy"
    :preset-names="data.presetNames"
    :api="api"
    :revision="data.session.revision"
    personal
    @close="target = undefined"
    @published="bound"
    @refresh="
      () => {
        target = undefined
        emit('refresh')
      }
    "
  />
</template>
<style scoped>
.key {
  color: var(--accent);
  width: 21px;
  height: 21px;
}
.panel {
  container-type: inline-size;
}
.options {
  display: grid;
  gap: 8px;
}
.options button {
  width: 100%;
  justify-content: space-between;
  height: auto;
  text-align: left;
  white-space: normal;
  line-height: 1.55;
  padding: 12px 14px;
}
.option-text {
  min-width: 0;
  display: grid;
  gap: 3px;
  overflow-wrap: anywhere;
}
.options .selected {
  opacity: 1;
  background: var(--canvas);
  color: var(--ink);
}
.options .tag {
  flex-shrink: 0;
}
.balance {
  padding: 18px 15px;
  display: flex;
  flex-wrap: wrap;
  gap: 12px 28px;
  background: var(--canvas);
  border-radius: 10px;
}
.balance > div {
  flex: 1 0 auto;
  max-width: 100%;
}
.panel > div:last-child {
  margin-top: auto;
}
.balance b {
  display: block;
  font-size: 19px;
  overflow-wrap: anywhere;
  margin-top: 4px;
}
.balance div:first-child b {
  color: var(--accent);
}
@container (max-width:440px) {
  .balance {
    padding: 14px;
  }
  .balance b {
    font-size: 16px;
  }
  .balance > div:first-child {
    flex-basis: 100%;
  }
}
</style>
