<script setup lang="ts">
import { computed, ref, shallowRef, watch, nextTick } from 'vue'
import type { Client } from '../../shared/sdk/client'
import { explain } from '../../shared/sdk/client'
import type { Schema, Draft, Policy, Page } from '../../shared/sdk/types'
import type { Snapshot } from '../../shared/useSession'
import type { Target, Scopes, Published } from './range'
import { names, type CatalogPolicy } from './behavior'
import { sameRules } from './document'
import ApplyDialog from './ApplyDialog.vue'
import PolicyLibrary from './PolicyLibrary.vue'
import PolicyEditor from './PolicyEditor.vue'

const props = defineProps<{
  api: Client
  data: Snapshot
  initialKey: string
  sample: string
  pending: boolean
}>()
const emit = defineEmits<{
  dirty: [dirty: boolean]
  published: [result: Published]
  refresh: []
  history: []
}>()
const catalog = shallowRef<CatalogPolicy[]>([])
const scopes = shallowRef<Scopes>()
const drafts = shallowRef<Draft[]>([])
const selected = shallowRef<{
  policy: Policy
  label: string
  source?: string
  draft?: Draft
  initialKey: string
  sample: string
}>()
const action = shallowRef<Target>()
const name = computed(() => names(catalog.value))
const loading = ref(false)
const failure = ref('')
const message = ref('')
const canBind = computed(() => props.data.session.permissions.includes('bind'))
let generation = 0
let first = true
let approval: { result: Schema['Approved']; document: Policy; generation: string } | undefined
function focus() {
  nextTick(() => document.getElementById('content')?.focus({ preventScroll: true }))
  window.scrollTo(0, 0)
}
function edit(value?: CatalogPolicy, draft?: Draft, key = '', sample = '') {
  const policy = value
    ? { id: value.id, rules: value.rules }
    : (draft?.policy ?? {
        id: 'policy-' + crypto.randomUUID(),
        rules: [{ id: 'default', when: 'always', order: ['priority'], attempts: 1 }],
      })
  selected.value = {
    policy,
    label: value ? name.value(value.id) : draft ? '编辑草稿' : '新建策略',
    source: value?.id,
    draft,
    initialKey: key,
    sample,
  }
  message.value = ''
  focus()
}
function back() {
  selected.value = undefined
  emit('dirty', false)
  focus()
}
async function load() {
  const id = ++generation
  loading.value = true
  action.value = undefined
  failure.value = ''
  try {
    const [policies, stored, ranges] = await Promise.all([
      props.api.send<Page<Schema['Policy']>>('policies'),
      props.api.send<Page<Draft>>('drafts'),
      props.api.send<Scopes>('scopes'),
    ])
    if (id !== generation) return
    if (
      ranges.revision !== props.data.session.revision ||
      ranges.generation !== props.data.session.generation
    ) {
      failure.value = '读取时版本发生变化，请刷新。'
      return
    }
    catalog.value = policies.items.filter((p): p is CatalogPolicy => Array.isArray(p.rules))
    drafts.value = stored.items
    scopes.value = ranges
    if (first && props.initialKey) {
      const current = ranges.keys.find((k) => k.id === props.initialKey)
      const policy = catalog.value.find((p) => p.id === current?.effective)
      if (policy) edit(policy, undefined, props.initialKey, props.sample)
    }
    if (approval) {
      const pending = approval
      approval = undefined
      const entry = catalog.value.find((p) => p.id === pending.result.policy)
      if (
        !entry ||
        pending.generation !== ranges.generation ||
        pending.result.revision !== ranges.revision ||
        entry.name !== pending.result.name ||
        !sameRules(pending.document, entry.rules)
      ) {
        failure.value = '审批回执与当前策略库不一致，请刷新并核对策略内容。'
        return
      }
      edit(entry)
      message.value = '已批准并加入策略库，尚未应用到任何 Key。'
    }
    first = false
  } catch (e) {
    if (id === generation) failure.value = explain(e)
  } finally {
    if (id === generation) loading.value = false
  }
}
watch(() => props.data, load, { immediate: true })
function saved(draft: Draft) {
  drafts.value = [draft, ...drafts.value.filter((d) => d.id !== draft.id)]
}
function approved(result: Schema['Approved'], document: Policy) {
  approval = { result, document, generation: props.data.session.generation }
  back()
  emit('refresh')
}
function published(result: Published) {
  action.value = undefined
  message.value = ''
  back()
  emit('published', result)
}
function refresh() {
  action.value = undefined
  emit('refresh')
}
</script>
<template>
  <div class="notice error" role="alert" v-if="failure">
    {{ failure }}
    <button @click="refresh">刷新版本</button>
  </div>
  <div v-if="loading && !scopes" role="status" class="empty panel">正在读取策略…</div>
  <div class="notice success" v-if="message" role="status">{{ message }}</div>
  <template v-if="scopes">
    <PolicyEditor
      v-if="selected"
      :key="selected.policy.id"
      :data="data"
      :api="api"
      :name="name"
      :catalog-ids="catalog.map((entry) => entry.id)"
      v-bind="selected"
      :pending="pending || loading || !!failure"
      @dirty="emit('dirty', $event)"
      @back="back"
      @saved="saved"
      @approved="approved"
      @apply="action = $event"
      @refresh="refresh"
    />
    <PolicyLibrary
      v-else
      :scopes="scopes"
      :can-bind="canBind && !pending && !loading && !failure"
      :can-edit="data.session.permissions.some((p) => p === 'draft' || p === 'approve')"
      :catalog="catalog"
      :drafts="drafts"
      @apply="action = $event"
      @edit="edit"
      @history="emit('history')"
    />
    <ApplyDialog
      v-if="action"
      :api="api"
      :catalog="catalog"
      :scopes="scopes"
      :target="action"
      @published="published"
      @close="action = undefined"
      @refresh="refresh"
    />
  </template>
</template>
