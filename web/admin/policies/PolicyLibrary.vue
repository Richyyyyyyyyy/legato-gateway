<script setup lang="ts">
import { ref, computed } from 'vue'
import { Plus, Workflow, ArrowRight, SlidersHorizontal, Layers3, FilePenLine, ShieldCheck } from '@lucide/vue'
import { stamp } from '../../shared/format'
import type { Draft } from '../../shared/sdk/types'
import { names, title, type CatalogPolicy } from './behavior'
import type { Scopes, Target } from './range'
import RuleSteps from './RuleSteps.vue'
import ScopeBoard from './ScopeBoard.vue'

const props = defineProps<{
  catalog: CatalogPolicy[]
  drafts: Draft[]
  scopes: Scopes
  canBind: boolean
  canEdit: boolean
}>()
const emit = defineEmits<{
  apply: [value: Target]
  edit: [value?: CatalogPolicy, draft?: Draft]
  history: []
}>()
const tab = ref<'library' | 'drafts' | 'scope'>('library')
const name = computed(() => names(props.catalog))
const counts = computed(() => {
  const map = new Map<string, string[]>()
  for (const k of props.scopes.keys) {
    const ids = map.get(k.effective) ?? []
    ids.push(k.id)
    map.set(k.effective, ids)
  }
  return map
})
</script>
<template>
  <div class="between">
    <div class="tabs">
      <button :aria-pressed="tab === 'library'" @click="tab = 'library'">
        策略库
        <span>{{ catalog.length }}</span>
      </button>
      <button :aria-pressed="tab === 'drafts'" @click="tab = 'drafts'">
        草稿
        <span>{{ drafts.length }}</span>
      </button>
      <button :aria-pressed="tab === 'scope'" @click="tab = 'scope'">生效范围</button>
    </div>
    <div class="actions">
      <button v-if="canEdit" class="primary" @click="emit('edit')">
        <Plus />
        新建策略
      </button>
    </div>
  </div>
  <template v-if="tab === 'library'">
    <div class="notice">
      <ShieldCheck />
      只有确认上游未执行时才允许切换。结果未知或已经开始输出时，所有策略都会停止重发。
    </div>
    <div class="grid2 cards">
      <article class="panel pad stack" v-for="p in catalog" :key="p.id">
        <div class="row">
          <span class="glyph"><Workflow /></span>
          <div class="grow wrap">
            <h2>{{ name(p.id) }}</h2>
            <details v-if="counts.get(p.id)?.length">
              <summary>{{ counts.get(p.id)?.length }} 把 Key 正在使用</summary>
              <small>{{ counts.get(p.id)?.join('、') }}</small>
            </details>
            <small v-else>可用 · 暂未应用</small>
          </div>
        </div>
        <RuleSteps :policy="p" compact />
        <div class="between foot">
          <button class="link" @click="emit('edit', p)">
            查看与试跑
            <ArrowRight />
          </button>
          <button v-if="canBind" @click="emit('apply', { policy: p.id })">
            <SlidersHorizontal />
            应用策略
          </button>
        </div>
      </article>
    </div>
    <div v-if="!catalog.length" class="empty panel">
      <Workflow />
      还没有已批准的策略
    </div>
  </template>
  <template v-else-if="tab === 'drafts'">
    <div class="grid2" v-if="drafts.length">
      <article class="panel pad tight" v-for="d in drafts" :key="d.id">
        <h2 class="row">
          <FilePenLine />
          {{ title(d.policy) }}
        </h2>
        <small>{{ stamp(d.updated_at, 'full') }} · 草稿 v{{ d.version }} · 基线 v{{ d.base_revision }}</small>
        <RuleSteps :policy="d.policy" compact />
        <div class="between">
          <details>
            <summary>内部标识</summary>
            <span class="code">{{ d.id }}</span>
          </details>
          <button class="link" @click="emit('edit', undefined, d)">
            打开草稿
            <ArrowRight />
          </button>
        </div>
      </article>
    </div>
    <div v-else class="empty panel">
      <FilePenLine />
      还没有保存的草稿。
    </div>
  </template>
  <template v-else>
    <ScopeBoard :scopes="scopes" :name="name" :can-bind="canBind" @apply="emit('apply', $event)" />
    <div>
      <button @click="emit('history')">
        <Layers3 />
        查看发布记录
      </button>
    </div>
  </template>
</template>
<style scoped>
.tabs {
  display: flex;
  gap: 19px;
}
.tabs button {
  border: none;
  border-radius: 0;
  background: none;
  color: var(--muted);
  padding: 9px 2px;
  font-size: 14px;
  border-bottom: 2px solid transparent;
}
.tabs button[aria-pressed='true'] {
  color: var(--accent);
  border-color: var(--accent);
}
.tabs button span {
  font-size: 11px;
  padding: 1px 5px;
  border-radius: 5px;
  background: #e4e9eb;
}
.tabs [aria-pressed='true'] span {
  background: var(--tint);
}
.glyph {
  display: grid;
  place-items: center;
  width: 40px;
  height: 40px;
  background: var(--tint);
  color: var(--accent);
  border-radius: 11px;
}
.glyph .lucide {
  width: 20px;
  height: 20px;
}
.cards {
  gap: 19px;
}
.cards article {
  gap: 14px;
}
summary {
  font-size: 12px;
  color: var(--muted);
  cursor: pointer;
}
.foot {
  margin-top: auto;
  border-top: 1px solid var(--line-soft);
  padding-top: 13px;
}
@media (max-width: 1130px) {
  .cards {
    grid-template-columns: 1fr;
  }
}
@media (max-width: 650px) {
  .tabs {
    gap: 12px;
  }
  .tabs button {
    font-size: 13px;
  }
  .cards {
    gap: 12px;
  }
}
</style>
