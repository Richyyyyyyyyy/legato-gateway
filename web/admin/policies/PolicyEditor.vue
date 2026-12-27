<script setup lang="ts">
import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { ArrowLeft, Save, CheckCircle2, Undo2, GitFork, SlidersHorizontal, CodeXml, Send } from '@lucide/vue'
import { ApiError, explain, uncertainWrite, type Client } from '../../shared/sdk/client'
import type { Schema, Draft, Policy, Preview, SaveDraft } from '../../shared/sdk/types'
import type { Snapshot } from '../../shared/useSession'
import SheetDialog from '../../shared/SheetDialog.vue'
import { inspect, serialize, sameRules } from './document'
import { describe, firstChoice, title, type PolicyName } from './behavior'
import type { Target } from './range'
import RuleForm from './RuleForm.vue'
import PreviewPanel from './PreviewPanel.vue'
import RuleSteps from './RuleSteps.vue'

const props = defineProps<{
  api: Client
  data: Snapshot
  pending: boolean
  name: PolicyName
  catalogIds: string[]
  policy: Policy
  draft?: Draft
  label: string
  source?: string
  initialKey: string
  sample: string
}>()
const emit = defineEmits<{
  dirty: [value: boolean]
  back: []
  saved: [draft: Draft]
  approved: [result: Schema['Approved'], document: Policy]
  apply: [target: Target]
  refresh: []
}>()
const mode = ref<'graph' | 'form' | 'json'>('graph')
const original = serialize(props.policy)
const raw = ref(original)
const lastSaved = ref(original)
const current = shallowRef(props.draft)
const draftID = props.draft?.id ?? 'draft-' + crypto.randomUUID()
const saving = ref(false)
const invalidInput = ref(false)
const reset = ref(0)
const confirm = ref(false)
const message = ref('')
const error = ref('')
const conflict = ref(false)
const approvalName = ref('')
const base = ref(props.draft?.base_revision ?? props.data.session.revision)
const target = ref('')
const result = shallowRef<Preview>()
const parsed = computed(() => inspect(raw.value))
const dirty = computed(() => invalidInput.value || raw.value !== lastSaved.value)
const modified = computed(() => !props.source || raw.value !== original)
const stale = computed(() => base.value !== props.data.session.revision)
const locked = computed(
  () =>
    saving.value ||
    props.pending ||
    stale.value ||
    conflict.value ||
    invalidInput.value ||
    !parsed.value.policy,
)
const nameOK = computed(
  () =>
    approvalName.value.trim() &&
    [...approvalName.value.trim()].length <= 80 &&
    !/\p{Cc}/u.test(approvalName.value),
)
const permissions = computed(() => props.data.session.permissions)
const lastValid = shallowRef<Policy>()
const selectedRule = computed(() => {
  const p = parsed.value.policy
  return p?.rules.find((r) => r.id === result.value?.decision.rule) ?? p?.rules.at(-1)
})
const attemptSummary = computed(() => {
  const preview = result.value
  if (preview?.facts.delegated) {
    if (preview.facts.trial_generation && preview.decision.on_decline)
      return '隔离演练中，首次请求明确未受理且入口再次授权后，可切换一次。'
    return '委托请求只发送一次。'
  }
  return selectedRule.value?.attempts === 2 ? '明确未受理且通过复核后可切换一次。' : '只尝试一次。'
})
watch(dirty, (value) => emit('dirty', value))
watch(
  raw,
  () => {
    message.value = ''
    if (!conflict.value) error.value = ''
    if (parsed.value.policy) lastValid.value = parsed.value.policy
  },
  { flush: 'sync', immediate: true },
)
if (!parsed.value.policy) mode.value = 'json'
function beforeUnload(event: BeforeUnloadEvent) {
  if (dirty.value) {
    event.preventDefault()
    event.returnValue = true
  }
}
window.addEventListener('beforeunload', beforeUnload)
onBeforeUnmount(() => window.removeEventListener('beforeunload', beforeUnload))
function undo() {
  if (saving.value) return
  invalidInput.value = false
  reset.value++
  raw.value = lastSaved.value
}
function leave() {
  if (saving.value) return
  if (!dirty.value || window.confirm('确认放弃未保存的修改并返回策略库吗？')) emit('back')
}
function apply() {
  if (!modified.value && props.source && target.value)
    emit('apply', { policy: props.source, scope: { kind: 'keys', keys: [target.value] } })
}
function fail(e: unknown) {
  const uncertain = uncertainWrite(e)
  conflict.value = uncertain || (e instanceof ApiError && e.status === 409)
  error.value = uncertain ? '操作结果尚未确认，请重新读取并核对草稿和已批准策略。' : explain(e)
  if (conflict.value) confirm.value = false
}
async function save() {
  const policy = parsed.value.policy
  if (!policy || locked.value || !permissions.value.includes('draft')) return
  const submitted = raw.value
  saving.value = true
  error.value = ''
  message.value = ''
  const change: SaveDraft = {
    operation_id: crypto.randomUUID(),
    id: draftID,
    policy,
    expected_revision: base.value,
    expected_version: current.value?.version ?? '0',
  }
  try {
    const saved = await props.api.send<Draft>('drafts', change)
    if (!sameRules(policy, saved.policy.rules)) throw new ApiError(502)
    current.value = saved
    lastSaved.value = submitted
    emit('saved', saved)
    message.value = '已校验并保存草稿 v' + saved.version + '，尚未生效。'
  } catch (e) {
    fail(e)
  } finally {
    saving.value = false
  }
}
function startApprove() {
  if (!parsed.value.policy || locked.value) return
  approvalName.value = title(parsed.value.policy)
  error.value = ''
  confirm.value = true
}
async function approve() {
  const document = parsed.value.policy
  if (!document || !nameOK.value || locked.value || !result.value || !permissions.value.includes('approve'))
    return
  saving.value = true
  const known = props.catalogIds
  const change: Schema['Approve'] = {
    operation_id: crypto.randomUUID(),
    document,
    name: approvalName.value.trim(),
    expected_revision: base.value,
  }
  try {
    const approved = await props.api.send<Schema['Approved']>('approve', change)
    if (known.includes(approved.policy)) throw new ApiError(502)
    confirm.value = false
    emit('approved', approved, document)
  } catch (e) {
    fail(e)
  } finally {
    saving.value = false
  }
}
function rebase() {
  base.value = props.data.session.revision
  result.value = undefined
}
function reload() {
  if (!window.confirm('重新读取将丢弃未保存的修改，确认返回策略库吗？')) return
  emit('refresh')
  emit('back')
}
</script>
<template>
  <section class="panel header">
    <div class="between">
      <div class="actions">
        <button class="icon" title="返回策略库" aria-label="返回策略库" :disabled="saving" @click="leave">
          <ArrowLeft />
        </button>
        <h2 class="wrap">{{ props.label }}</h2>
        <span :class="['tag', dirty ? 'warn' : 'accent']">
          {{ dirty ? '修改未保存' : current ? '草稿 v' + current.version : source ? '已批准' : '草稿' }}
        </span>
      </div>
      <div class="actions">
        <button v-if="dirty" :disabled="saving" @click="undo">
          <Undo2 />
          撤销修改
        </button>
        <button v-if="permissions.includes('draft')" :disabled="locked" @click="save">
          <Save />
          保存草稿
        </button>
        <button
          class="primary"
          v-if="modified && permissions.includes('approve')"
          :disabled="locked || !result"
          @click="startApprove"
        >
          <CheckCircle2 />
          批准新策略
        </button>
        <button
          class="primary"
          v-if="!modified && permissions.includes('bind')"
          :disabled="locked || !target"
          @click="apply"
        >
          <Send />
          应用策略
        </button>
      </div>
    </div>
    <p v-if="selectedRule" class="lede">
      <b>{{ result ? '当前样本' : '默认路径' }}</b>
      · {{ firstChoice(selectedRule) }}，{{ attemptSummary }}{{ describe(selectedRule) }}
    </p>
    <small v-if="modified && !result">编辑后请先试跑。批准会创建新策略，发布时再选择生效范围。</small>
  </section>
  <div class="notice warn" v-if="stale">
    基线 v{{ base }} 与当前版本不一致。
    <button @click="rebase">采用 v{{ data.session.revision }} 并重新试跑</button>
  </div>
  <div class="notice success" v-if="message" role="status">{{ message }}</div>
  <div class="notice error" v-if="error && !confirm" role="alert">
    {{ error }}
    <button v-if="conflict" @click="reload">重新读取</button>
  </div>
  <div class="workspace">
    <section class="panel pad tight">
      <div class="between">
        <div class="segment">
          <button
            @click="mode = 'graph'"
            :disabled="!parsed.policy || invalidInput || saving"
            :aria-pressed="mode === 'graph'"
          >
            <GitFork />
            节点编排
          </button>
          <button
            @click="mode = 'form'"
            :disabled="!parsed.policy || invalidInput || saving"
            :aria-pressed="mode === 'form'"
          >
            <SlidersHorizontal />
            表单
          </button>
          <button @click="mode = 'json'" :disabled="invalidInput || saving" :aria-pressed="mode === 'json'">
            <CodeXml />
            高级 JSON
          </button>
        </div>
        <small v-if="mode === 'graph'">实验功能 · 点选节点编辑</small>
      </div>
      <fieldset class="tight" :disabled="saving">
        <template v-if="mode === 'json'">
          <textarea aria-label="策略 JSON" class="code" rows="21" spellcheck="false" v-model="raw" />
          <div v-if="parsed.error" class="notice error" role="alert">{{ parsed.error }}</div>
          <small v-if="parsed.error && lastValid">
            上次可读结构（已过时） · {{ lastValid.rules.map((r) => r.id).join(' → ') }}
          </small>
        </template>
        <RuleForm
          v-else-if="parsed.policy"
          :key="mode + reset"
          @invalid-input="invalidInput = $event"
          :graph="mode === 'graph'"
          :policy="parsed.policy"
          :preview="result"
          @change="raw = $event"
        />
      </fieldset>
    </section>
    <PreviewPanel
      :api="api"
      :keys="data.keys"
      :policy="invalidInput ? undefined : parsed.policy"
      :revision="data.session.revision"
      :sample="sample"
      :initial-key="initialKey"
      :name="name"
      :modified="modified"
      @target="target = $event"
      @preview="result = $event"
    />
  </div>
  <SheetDialog v-if="confirm && parsed.policy" title="批准为新策略" :busy="saving" @close="confirm = false">
    <form class="stack" @submit.prevent="approve">
      <label>
        策略名称
        <input v-model="approvalName" required />
      </label>
      <small v-if="!nameOK">请输入 1 至 80 个可显示字符。</small>
      <RuleSteps :policy="parsed.policy" compact />
      <p class="notice">批准后可在策略库重复使用。现有 Key 的设置保持不变。</p>
      <div v-if="error" role="alert" class="notice error">{{ error }}</div>
      <button class="primary" :disabled="!nameOK || locked || !result">确认批准</button>
    </form>
  </SheetDialog>
</template>
<style scoped>
.header {
  padding: 16px 20px;
}
.header .actions {
  gap: 9px;
}
.lede {
  margin: 9px 0 0 42px;
  font-size: 13px;
}
.lede b {
  color: var(--accent);
}
.header > small {
  display: block;
  margin: 5px 0 0 42px;
}
.workspace {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(345px, 32%);
  align-items: start;
  gap: 18px;
}
.workspace .pad {
  padding: 17px;
}
.segment button {
  gap: 5px;
}
.segment .lucide {
  width: 14px;
  height: 14px;
}
textarea {
  line-height: 1.65;
  background: var(--canvas);
}
@media (max-width: 1220px) {
  .workspace {
    grid-template-columns: minmax(0, 1fr) 326px;
    gap: 12px;
  }
  .workspace .pad {
    padding: 13px;
  }
}
@media (max-width: 930px) {
  .workspace {
    grid-template-columns: 1fr;
  }
  .lede,
  .header > small {
    margin-left: 0;
  }
  .header {
    padding: 14px;
  }
  .segment button {
    padding-inline: 7px;
  }
}
@media (max-width: 420px) {
  .segment .lucide {
    display: none;
  }
}
</style>
