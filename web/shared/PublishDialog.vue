<script setup lang="ts">
import { computed, ref } from 'vue'
import { TriangleAlert, ArrowRight } from '@lucide/vue'
import type { Binding, Key } from './sdk/types'
import { ApiError, explain, uncertainWrite, type Client } from './sdk/client'
import SheetDialog from './SheetDialog.vue'
const props = defineProps<{
  api: Client
  target: Key
  revision: string
  policy: string
  presetNames?: ReadonlyMap<string, string>
  rollback?: boolean
  personal?: boolean
}>()
const emit = defineEmits<{ close: []; published: [result: Binding]; refresh: [] }>()
const action = computed(() => (props.rollback ? '回滚' : props.personal ? '切换预设' : '发布'))
const reason = ref('')
const pending = ref(false)
const failure = ref('')
const stale = ref(false)
const valid = computed(
  () => reason.value.trim() && [...reason.value.trim()].length <= 240 && !/\p{Cc}/u.test(reason.value),
)
let last: { reason: string; id: string } | undefined
async function submit() {
  if (!valid.value || pending.value || stale.value) return
  const note = reason.value.trim()
  pending.value = true
  failure.value = ''
  try {
    if (last?.reason !== note) last = { reason: note, id: crypto.randomUUID() }
    const updated = await props.api.bind(props.revision, props.target.id, props.policy, note, last.id)
    emit('published', updated)
  } catch (err) {
    stale.value = err instanceof ApiError && err.status === 409
    failure.value = explain(err)
    if (!stale.value && uncertainWrite(err)) {
      failure.value += ' 操作结果未确认，请先刷新核对。'
      stale.value = true
    }
  } finally {
    pending.value = false
  }
}
</script>
<template>
  <SheetDialog :title="'确认' + action" :busy="pending" @close="emit('close')">
    <dl class="facts">
      <dt>生效范围</dt>
      <dd>仅 Key · {{ target.id }}</dd>
      <dt>基线版本</dt>
      <dd>v{{ revision }}</dd>
      <dt>变更内容</dt>
      <dd class="actions">
        <span class="wrap">
          {{ presetNames?.get(target.policy) ?? target.policy }}
          <small v-if="presetNames?.has(target.policy)">（{{ target.policy }}）</small>
        </span>
        <ArrowRight />
        <span class="wrap">
          {{ presetNames?.get(policy) ?? policy }}
          <small v-if="presetNames?.has(policy)">（{{ policy }}）</small>
        </span>
      </dd>
    </dl>
    <div class="notice">
      <TriangleAlert />
      仅影响新请求，已开始的请求继续使用原版本。{{ rollback ? '回滚会创建一个新版本。' : '' }}
    </div>
    <p v-if="personal" class="muted">
      确认后，这把 Key 将单独使用所选预设。切回原预设也不会恢复继承，需由管理员清除单独指定。
    </p>
    <slot />
    <form @submit.prevent="submit" class="stack">
      <label>
        变更原因
        <input
          v-model="reason"
          :disabled="pending || stale"
          required
          placeholder="填写 1 至 240 个字符，请勿包含敏感信息"
        />
        <small v-if="reason && !valid" class="error">请使用 1 至 240 个可显示字符。</small>
      </label>
      <p v-if="failure" role="alert" class="notice error">{{ failure }}</p>
      <div class="actions">
        <button type="button" :disabled="pending" @click="emit('close')">取消</button>
        <button type="button" v-if="stale" class="primary" @click="emit('refresh')">刷新版本</button>
        <button type="submit" v-else class="primary" :disabled="!valid || pending">
          {{ pending ? '提交中…' : '确认' + action }}
        </button>
      </div>
    </form>
  </SheetDialog>
</template>
<style scoped>
form .actions {
  justify-content: flex-end;
}
</style>
