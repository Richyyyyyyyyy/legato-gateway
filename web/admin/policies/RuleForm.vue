<script setup lang="ts">
import { ref, watch, toRaw, onUpdated, onMounted } from 'vue'
import { ArrowDown, ArrowUp, Plus, Trash2, ChevronDown, ChevronUp } from '@lucide/vue'
import type { Policy, Rule, Preview } from '../../shared/sdk/types'
import { conditions, signals } from '../labels'
import { serialize } from './document'
import { ordering, branch, fallback } from './behavior'
import SheetDialog from '../../shared/SheetDialog.vue'
import NodeBoard from './NodeBoard.vue'
import StrategyFields from './StrategyFields.vue'

const props = defineProps<{ policy: Policy; graph: boolean; preview?: Preview }>()
const emit = defineEmits<{ change: [value: string]; invalidInput: [value: boolean] }>()
const form = ref<HTMLFormElement>()
const invalid = ref(false)
function checkInputs() {
  invalid.value = !!form.value?.querySelector('input[type="number"]:invalid')
  emit('invalidInput', invalid.value)
}
onMounted(checkInputs)
onUpdated(checkInputs)
const edit = ref<Policy>(structuredClone(toRaw(props.policy)))
const open = ref(0)
const inspecting = ref<'condition' | 'order' | 'retry'>()
const headings = { condition: '匹配条件', order: '选择线路', retry: '安全切换' }
function inspect(i: number, node: NonNullable<typeof inspecting.value>) {
  open.value = i
  inspecting.value = node
}
function cancel() {
  edit.value = structuredClone(toRaw(props.policy))
  inspecting.value = undefined
}
function finish() {
  inspecting.value = undefined
  commit()
}
const ordinary = ['affinity', 'priority', 'cost'] as const
const modes = [
  ['ordered', '依次比较'],
  ['least_loaded', '按负载选'],
  ['weighted', '综合评分'],
] as const
watch(
  () => props.policy,
  (value) => {
    if (serialize(value) !== serialize(edit.value)) {
      edit.value = structuredClone(toRaw(value))
      open.value = 0
    }
  },
)
function commit() {
  if (!inspecting.value) emit('change', serialize(edit.value))
}
function add(position?: number) {
  const rules = edit.value.rules
  let number = rules.length + 1
  while (rules.some((r) => r.id === 'rule-' + number)) number++
  const at = position ?? (rules.at(-1)?.when === 'always' ? rules.length - 1 : rules.length)
  const next = (['tools', 'stream', 'text'] as const).find((name) => !rules.some((r) => r.when === name))
  rules.splice(at, 0, {
    id: 'rule-' + number,
    when: rules.length ? (next ?? 'tools') : 'always',
    attempts: 1,
    order: ['priority'],
  })
  open.value = at
  if (props.graph) inspecting.value = 'condition'
  commit()
}
function move(i: number, delta: number) {
  const rules = edit.value.rules
  const [rule] = rules.splice(i, 1)
  rules.splice(i + delta, 0, rule)
  open.value = i + delta
  commit()
}
function remove(i: number) {
  edit.value.rules.splice(i, 1)
  open.value = Math.min(i, edit.value.rules.length - 1)
  finish()
}
function setAttempts(r: Rule, n: 1 | 2) {
  r.attempts = n
  if (n === 1) delete r.distinct_domain
  commit()
}
function toggle(r: Rule, signal: Rule['order'][number]) {
  const at = r.order.indexOf(signal)
  if (at < 0) r.order.push(signal)
  else {
    if (r.order.length === 1) return
    r.order.splice(at, 1)
    if (signal === 'affinity') delete r.max_affinity_premium
  }
  commit()
}
function premium(r: Rule, event: Event) {
  const input = event.target as HTMLInputElement
  if (!input.validity.valid) {
    input.reportValidity()
    return
  }
  if (input.value === '') delete r.max_affinity_premium
  else r.max_affinity_premium = Number(input.value)
  commit()
}
function switchMode(rule: Rule, mode: (typeof modes)[number][0]) {
  if ((rule.strategy?.mode ?? 'ordered') === mode) return
  if (!window.confirm('更改选路方式会替换本分支的原排序参数和切换设置。继续吗？')) return
  delete rule.max_affinity_premium
  delete rule.distinct_domain
  rule.attempts = 1
  if (mode === 'ordered') {
    delete rule.strategy
    rule.order = ['priority']
  } else {
    rule.order = ['strategy']
    rule.strategy = mode === 'least_loaded' ? { mode } : { mode, top_k: 1, weights: { load: 1, priority: 1 } }
  }
  commit()
}
function updateStrategy(rule: Rule, next: NonNullable<Rule['strategy']>) {
  rule.strategy = next
  commit()
}
</script>
<template>
  <NodeBoard v-if="graph" :policy="policy" :preview="preview" @select="inspect" @add="add()" />
  <component
    :is="graph ? SheetDialog : 'div'"
    v-if="!graph || inspecting"
    :title="inspecting ? '第 ' + (open + 1) + ' 条 · ' + headings[inspecting] : undefined"
    @close="cancel"
  >
    <form ref="form" class="tight" @input="checkInputs" @change="checkInputs" @submit.prevent="finish">
      <p v-if="invalid" role="alert" class="notice error">有数字不符合范围或格式，请修正后再试跑或保存。</p>
      <div v-if="!graph" class="between">
        <h3>按什么顺序判断？</h3>
        <small>从上到下，只执行首个匹配分支。</small>
      </div>
      <div v-for="(rule, i) in edit.rules" :key="i" v-show="!graph || i === open" class="branch">
        <div class="row branch-head">
          <button
            type="button"
            class="toggle grow"
            :aria-expanded="open === i"
            :disabled="graph"
            @click="open = open === i ? -1 : i"
          >
            <span class="number">{{ i + 1 }}</span>
            <span class="grow wrap">
              <b>{{ branch(rule, i) }}</b>
              <small>{{ ordering(rule) }} · {{ fallback(rule) }}</small>
            </span>
            <ChevronUp v-if="open === i" />
            <ChevronDown v-else />
          </button>
          <div v-if="!graph || inspecting === 'condition'" class="row commands">
            <button
              type="button"
              class="icon"
              :disabled="i === 0 || rule.when === 'always'"
              :aria-label="'上移第 ' + (i + 1) + ' 条规则'"
              @click="move(i, -1)"
            >
              <ArrowUp />
            </button>
            <button
              type="button"
              class="icon"
              :disabled="i === edit.rules.length - 1 || edit.rules[i + 1]?.when === 'always'"
              :aria-label="'下移第 ' + (i + 1) + ' 条规则'"
              @click="move(i, 1)"
            >
              <ArrowDown />
            </button>
            <button
              type="button"
              class="icon danger"
              :disabled="edit.rules.length === 1 || rule.when === 'always'"
              :aria-label="'删除第 ' + (i + 1) + ' 条规则'"
              @click="remove(i)"
            >
              <Trash2 />
            </button>
          </div>
        </div>
        <div v-if="open === i" class="tight body">
          <template v-if="!graph || inspecting === 'condition'">
            <label v-if="rule.when !== 'always'">
              匹配条件
              <select v-model="rule.when" @change="commit">
                <option
                  v-for="(label, name) in conditions"
                  :key="name"
                  :value="name"
                  :disabled="name === 'always'"
                >
                  {{ label }}
                </option>
              </select>
            </label>
            <p v-else>这是最后一条，接收未命中其他条件的请求。</p>
            <button v-if="graph" type="button" @click="add(i)" :disabled="edit.rules.length >= 8">
              <Plus />
              在此之前添加分支
            </button>
          </template>
          <template v-if="!graph || inspecting === 'order'">
            <div class="tight">
              <h4>如何选择首条线路？</h4>
              <div class="segment">
                <button
                  type="button"
                  v-for="[mode, label] in modes"
                  :key="mode"
                  :aria-pressed="(rule.strategy?.mode ?? 'ordered') === mode"
                  @click="switchMode(rule, mode)"
                >
                  {{ label }}
                </button>
              </div>
            </div>
            <StrategyFields
              v-if="rule.strategy"
              :strategy="rule.strategy"
              @update="updateStrategy(rule, $event)"
            />
            <template v-else>
              <div class="tight">
                <small>按选择顺序比较。点击已选项可移除，至少保留一项。</small>
                <div class="actions">
                  <button
                    v-for="name in ordinary"
                    :key="name"
                    :aria-pressed="rule.order.includes(name)"
                    :disabled="rule.order.length === 1 && rule.order.includes(name)"
                    type="button"
                    @click="toggle(rule, name)"
                  >
                    <b v-if="rule.order.includes(name)">{{ rule.order.indexOf(name) + 1 }}</b>
                    {{ signals[name] }}
                  </button>
                </div>
              </div>
              <label v-if="rule.order.includes('affinity')">
                沿用会话允许多花的采购单位数
                <input
                  type="number"
                  inputmode="numeric"
                  min="0"
                  max="9000000000000000"
                  step="1"
                  :value="rule.max_affinity_premium"
                  placeholder="留空则不限制差额"
                  @change="premium(rule, $event)"
                />
                <small>相对采购上限最低的可用线路计算。超过差额时取消会话优先。</small>
              </label>
            </template>
          </template>
          <template v-if="!graph || inspecting === 'retry'">
            <div v-if="rule.strategy && graph" class="notice">
              负载与综合评分规则只允许一次尝试。要允许安全切换，请先将选路改成“依次比较”。
            </div>
            <template v-if="!rule.strategy">
              <hr v-if="!graph" />
              <h4>首次明确未受理时</h4>
              <div class="segment">
                <button type="button" :aria-pressed="rule.attempts === 1" @click="setAttempts(rule, 1)">
                  停止，不再发送
                </button>
                <button type="button" :aria-pressed="rule.attempts === 2" @click="setAttempts(rule, 2)">
                  允许切换一次
                </button>
              </div>
              <label class="check" v-if="rule.attempts === 2">
                <input type="checkbox" v-model="rule.distinct_domain" @change="commit" />
                避开首次线路所在的故障域
              </label>
            </template>
            <small>结果未知、已开始输出或预算不足时，禁止再次发送。</small>
          </template>
        </div>
      </div>
      <button v-if="!graph" type="button" :disabled="edit.rules.length >= 8" @click="add()">
        <Plus />
        添加条件分支
      </button>
      <div class="actions" v-else>
        <button type="button" @click="cancel">取消</button>
        <button class="primary" type="submit" :disabled="invalid">完成编辑</button>
      </div>
    </form>
  </component>
</template>
<style scoped>
.branch {
  border: 1px solid var(--line);
  border-radius: 10px;
}
.branch-head {
  padding: 6px;
  gap: 0;
  background: var(--canvas);
  border-radius: 10px;
}
.toggle {
  border: 0;
  background: none;
  text-align: left;
  justify-content: flex-start;
  padding: 6px;
  font-size: 13px;
  gap: 10px;
}
.toggle:disabled {
  opacity: 1;
  cursor: default;
}
.toggle b,
.toggle small {
  display: block;
}
.toggle small {
  margin-top: 4px;
  font-size: 11px;
}
.number {
  width: 22px;
  height: 22px;
  background: var(--tint);
  color: var(--accent);
  display: grid;
  place-items: center;
  border-radius: 6px;
}
.commands {
  gap: 0;
}
.commands button {
  width: 29px;
  min-width: 29px;
}
.body {
  padding: 16px;
  gap: 15px;
}
.body .actions button {
  font-size: 12px;
  padding: 6px 10px;
}
.body .actions button[aria-pressed='true'] {
  color: var(--accent);
  background: var(--tint);
  border-color: #8dc8bb;
  opacity: 1;
}
.body .segment {
  align-self: start;
  flex-wrap: wrap;
}
h4 {
  font-size: 13px;
}
h4 small {
  font-weight: 500;
}
@media (max-width: 540px) {
  .commands {
    flex-direction: column;
  }
  .commands button {
    height: 29px;
    min-height: 29px;
  }
  .toggle {
    align-self: stretch;
  }
  .body {
    padding: 12px;
  }
}
</style>
