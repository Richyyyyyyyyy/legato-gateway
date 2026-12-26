<script setup lang="ts">
import { computed, ref, shallowRef, watch, onMounted } from 'vue'
import { ArrowRight, Play, FlaskConical, SlidersHorizontal } from '@lucide/vue'
import DecisionFacts from '../DecisionFacts.vue'
import { reason } from '../labels'
import type { Decision, Key, Policy, Preview, Replay, Scenario } from '../../shared/sdk/types'
import { explain, type Client } from '../../shared/sdk/client'
import { identifier } from './document'
import { scenarios, type PolicyName } from './behavior'

const props = defineProps<{
  api: Client
  keys: Key[]
  policy?: Policy
  initialKey: string
  sample: string
  revision: string
  name: PolicyName
  modified: boolean
}>()
const emit = defineEmits<{ preview: [value: Preview | undefined]; target: [key: string] }>()
const key = ref(
  props.initialKey || props.keys.find((k) => k.mode === 'standalone')?.id || props.keys[0]?.id || '',
)
const target = computed(() => props.keys.find((k) => k.id === key.value))
const historical = ref(Boolean(props.sample))
const id = ref(props.sample)
const model = ref(target.value?.models[0] ?? '')
const limit = ref('4')
const scenario = ref(0)
const affinity = ref('')
const result = shallowRef<Preview>()
const pending = ref(false)
const error = ref('')
let generation = 0
watch(key, (value) => {
  affinity.value = ''
  model.value = target.value?.models[0] ?? ''
  emit('target', value)
})
const input = computed<Scenario | Replay | undefined>(() => {
  if (!props.policy) return
  if (historical.value) return { request_id: id.value.trim(), policy: props.policy }
  if (!target.value || !model.value) return
  const { tools, stream } = scenarios[scenario.value]
  return {
    key: key.value,
    model: model.value,
    limit: limit.value,
    tools,
    stream,
    affinity: affinity.value.trim() || undefined,
    policy: props.policy,
  }
})
function clear() {
  generation++
  result.value = undefined
  pending.value = false
  error.value = ''
  emit('preview', undefined)
}
watch([input, () => props.revision], clear, { flush: 'sync' })
const summary = computed(() => {
  const data = result.value
  if (!data) return ''
  const { current: a, decision: b } = data
  if (!b.first) return '没有合适的线路，将停止发送。'
  if (a.first !== b.first) return '首选线路将改为 ' + b.first + '。'
  if (a.on_decline && !b.on_decline) return '仍先选 ' + b.first + '，但明确未受理时不再切换。'
  if (!a.on_decline && b.on_decline)
    return '仍先选 ' + b.first + '，明确未受理后可改用 ' + b.on_decline + '。'
  if (a.on_decline !== b.on_decline) return '首选不变，备选改为 ' + b.on_decline + '。'
  return '这个样本的首选和切换结果不变。'
})
function next(d: Decision) {
  if (d.on_decline) return '可切到 ' + d.on_decline
  return d.stop ? reason(d.stop) : '不切换'
}
async function run() {
  if (!input.value || pending.value) return
  clear()
  const version = ++generation
  pending.value = true
  try {
    const response = await props.api.send<Preview>('preview', input.value)
    if (generation !== version) return
    result.value = response
    emit('preview', response)
  } catch (e) {
    if (generation === version) error.value = explain(e)
  } finally {
    if (generation === version) pending.value = false
  }
}
function sampleAt(i: number) {
  scenario.value = i
  run()
}
onMounted(() => {
  emit('target', key.value)
  run()
})
</script>
<template>
  <section class="panel pad stack trial">
    <div class="between">
      <h2 class="row">
        <FlaskConical />
        试跑结果
      </h2>
      <div class="segment">
        <button :aria-pressed="!historical" @click="historical = false">模拟</button>
        <button :aria-pressed="historical" @click="historical = true">历史回放</button>
      </div>
    </div>
    <form class="tight" @submit.prevent="run">
      <template v-if="historical">
        <label>
          历史请求号
          <input v-model="id" required :pattern="identifier.source" maxlength="96" />
        </label>
        <small>使用请求当时的记录，只推演替代路径。</small>
      </template>
      <template v-else>
        <div class="samples">
          <button
            type="button"
            v-for="(sample, index) in scenarios"
            :key="sample.label"
            :aria-pressed="index === scenario"
            @click="sampleAt(index)"
          >
            {{ sample.label }}
          </button>
        </div>
        <details>
          <summary>
            <SlidersHorizontal />
            样本 · {{ key || '无可用 Key' }} / {{ model }}
          </summary>
          <div class="tight inputs">
            <label>
              样本 Key
              <select v-model="key" required>
                <option v-for="k in keys" :key="k.id">{{ k.id }}</option>
              </select>
            </label>
            <label>
              模型
              <select v-model="model" required>
                <option v-for="m in target?.models" :key="m">{{ m }}</option>
              </select>
            </label>
            <label>
              输出上限
              <input v-model="limit" inputmode="numeric" pattern="[1-9][0-9]{0,18}" required />
            </label>
            <label v-if="target?.mode === 'standalone'">
              已有会话线路
              <input
                v-model="affinity"
                placeholder="可选，填入目标标识"
                maxlength="96"
                :pattern="identifier.source"
              />
            </label>
          </div>
        </details>
      </template>
      <button class="primary" type="submit" :disabled="pending || !input">
        <Play />
        {{ pending ? '校验中…' : historical ? '回放并比较' : '试跑并比较' }}
      </button>
      <small>不会调用模型、占用额度或扣费。</small>
    </form>
    <div role="alert" v-if="error" class="notice error">{{ error }}</div>
    <template v-if="result">
      <div class="outcomes" aria-live="polite">
        <div class="comparison">
          <div>
            <span>{{ historical ? '历史决定' : '当前做法' }}</span>
            <strong class="wrap">{{ name(result.current.policy) }}</strong>
          </div>
          <ArrowRight />
          <div>
            <span>改后结果 · 推演</span>
            <strong class="wrap">{{ modified ? '编辑后的规则' : name(result.decision.policy) }}</strong>
          </div>
        </div>
        <div
          v-for="row in [
            ['首选', result.current.first || '无', result.decision.first || '无'],
            ['明确未受理时', next(result.current), next(result.decision)],
          ]"
          :key="row[0]"
          class="comparison"
        >
          <div>
            <span>{{ row[0] }}</span>
            <strong>{{ row[1] }}</strong>
          </div>
          <ArrowRight />
          <div>
            <span>{{ row[0] }}</span>
            <strong>{{ row[2] }}</strong>
          </div>
        </div>
      </div>
      <p class="notice" role="status">{{ summary }}</p>
      <small v-if="result.decision.affinity_reason">{{ reason(result.decision.affinity_reason) }}</small>
      <details>
        <summary>候选、排除原因与排序</summary>
        <DecisionFacts :facts="result.facts" />
        <div class="ranks tight" v-if="result.decision.ranking?.length">
          <div class="between" v-for="r in result.decision.ranking" :key="r.id">
            <b class="wrap">{{ r.id }}</b>
            <span>{{ Number(r.score.toFixed(4)) }} · {{ reason(r.reason) }}</span>
          </div>
        </div>
      </details>
    </template>
    <p v-else-if="!pending && !error" class="notice">修改后重新试跑，查看实际命中的分支。</p>
  </section>
</template>
<style scoped>
.trial {
  padding: 20px;
  gap: 16px;
}
.trial h2 .lucide {
  color: var(--accent);
}
.samples {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 7px;
}
.samples button {
  min-height: 34px;
  font-size: 13px;
}
.samples [aria-pressed='true'] {
  color: var(--accent);
  background: var(--tint);
  border-color: #78b9a9;
}
summary {
  cursor: pointer;
  overflow-wrap: anywhere;
  font-size: 12px;
  color: var(--muted);
  font-weight: 600;
  padding: 3px 0;
}
summary .lucide {
  height: 14px;
  vertical-align: middle;
  margin-right: 6px;
}
details[open] summary {
  margin-bottom: 12px;
}
.inputs {
  padding: 12px;
  background: var(--canvas);
  border-radius: 10px;
}
.outcomes {
  background: linear-gradient(90deg, #f6f8f9 50%, #eaf8f3 50%);
  border-radius: 10px;
  padding: 0 12px;
}
.comparison {
  display: grid;
  grid-template-columns: 1fr 18px 1fr;
  align-items: center;
  gap: 9px;
  padding: 12px 0;
}
.comparison + .comparison {
  border-top: 1px solid #dcebe8;
}
.comparison div {
  display: grid;
  gap: 4px;
  font-size: 13px;
  overflow-wrap: anywhere;
}
.comparison .lucide {
  color: var(--accent);
}
.comparison strong {
  font-size: 13px;
  font-weight: 650;
}
.comparison div:last-child {
  color: var(--accent);
}
.comparison span {
  font-size: 11px;
  color: var(--muted);
}
.ranks {
  margin-top: 13px;
  font-size: 12px;
}
</style>
