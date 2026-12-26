<script setup lang="ts">
import { ref, computed } from 'vue'
import { Building2, Layers3, KeyRound, ChevronRight, RotateCcw, ArrowRight, Search } from '@lucide/vue'
import type { PolicyName } from './behavior'
import { groupName, sources, type Target, type Scopes } from './range'
const props = defineProps<{ scopes: Scopes; name: PolicyName; canBind: boolean }>()
const emit = defineEmits<{ apply: [target: Target] }>()
const view = ref<'site' | 'group' | 'key'>()
const text = ref('')
const exceptionsOnly = ref(false)
const groupScope = computed(() => props.scopes.groups.filter((g) => g.policy))
const keyScope = computed(() => props.scopes.keys.filter((k) => k.source === 'key'))
const buttons = computed(
  () =>
    [
      {
        id: 'site',
        icon: Building2,
        title: '站点默认',
        detail: props.scopes.default_policy ? props.name(props.scopes.default_policy) : '沿用各 Key 初始配置',
        count:
          props.scopes.keys.filter((k) => k.source === 'site' || k.source === 'initial').length +
          ' 把 Key 沿用',
      },
      {
        id: 'group',
        icon: Layers3,
        title: '分组策略',
        detail: groupScope.value.length + ' 个分组单独设置',
        count: props.scopes.keys.filter((k) => k.source === 'group').length + ' 把 Key 跟随分组',
      },
      {
        id: 'key',
        icon: KeyRound,
        title: '指定例外',
        detail: keyScope.value.length + ' 把 Key 单独设置',
        count: '不随上级策略变化',
      },
    ] as const,
)
const rows = computed(() =>
  props.scopes.keys.filter((k) => {
    if (view.value === 'site' && k.source !== 'site' && k.source !== 'initial') return false
    if (view.value === 'key' && exceptionsOnly.value && k.source !== 'key') return false
    const query = text.value.trim().toLowerCase()
    return (
      !query ||
      [k.id, groupName(props.scopes, k.group), props.name(k.effective)].some((v) =>
        v.toLowerCase().includes(query),
      )
    )
  }),
)
function expand(id: typeof view.value) {
  view.value = view.value === id ? undefined : id
  exceptionsOnly.value = id === 'key' && keyScope.value.length > 0
  text.value = ''
}
</script>
<template>
  <section class="overview panel">
    <div class="topline between">
      <h2>当前生效范围</h2>
      <small>单独指定优先，其次按分组，最后沿用站点默认。</small>
    </div>
    <div class="tiles">
      <button
        v-for="item in buttons.filter((b) => b.id !== 'group' || scopes.groups.length)"
        :key="item.id"
        :aria-expanded="view === item.id"
        @click="expand(item.id)"
      >
        <span class="glyph"><component :is="item.icon" /></span>
        <span class="scope grow">
          <span>{{ item.title }}</span>
          <b>{{ item.detail }}</b>
          <small>{{ item.count }}</small>
        </span>
        <ChevronRight class="arrow" />
      </button>
    </div>
    <div v-if="view" class="details tight">
      <div v-if="view === 'site'" class="between">
        <h3>跟随站点设置</h3>
        <div v-if="canBind" class="actions">
          <button
            v-if="scopes.default_policy"
            @click="emit('apply', { scope: { kind: 'site' }, policy: '' })"
          >
            <RotateCcw />
            恢复初始配置
          </button>
          <button @click="emit('apply', { scope: { kind: 'site' }, policy: scopes.default_policy })">
            更改站点默认
          </button>
        </div>
      </div>
      <template v-if="view === 'group'">
        <h3>分组与继承</h3>
        <div class="line" v-for="g in scopes.groups" :key="g.id">
          <div>
            <b>{{ g.name || g.id }}</b>
            <small>{{ scopes.keys.filter((k) => k.group === g.id).length }} 把 Key</small>
          </div>
          <div>
            <b>{{ g.effective ? name(g.effective) : '沿用各 Key 初始配置' }}</b>
            <small>{{ g.policy ? '分组指定' : '继承上级' }}</small>
          </div>
          <div v-if="canBind" class="actions">
            <button
              v-if="g.policy"
              class="link"
              @click="emit('apply', { scope: { kind: 'group', group: g.id }, policy: '' })"
            >
              恢复继承
            </button>
            <button @click="emit('apply', { scope: { kind: 'group', group: g.id }, policy: g.effective })">
              更改分组
            </button>
          </div>
        </div>
        <p v-if="!scopes.groups.length">站点尚未配置分组。可以设置站点默认或指定多把 Key。</p>
      </template>
      <template v-else>
        <div v-if="view === 'key'" class="between">
          <div class="actions">
            <label class="row">
              <Search />
              <input
                aria-label="查找 Key 或分组"
                v-model="text"
                type="search"
                placeholder="查找 Key 或分组"
              />
            </label>
            <label class="check">
              <input type="checkbox" v-model="exceptionsOnly" />
              只看手动例外
            </label>
          </div>
          <button
            v-if="canBind"
            @click="emit('apply', { scope: { kind: 'keys', keys: [] }, policy: scopes.default_policy })"
          >
            指定多把 Key
          </button>
        </div>
        <div class="line" v-for="k in rows" :key="k.id">
          <div>
            <b>{{ k.id }}</b>
            <small>{{ groupName(scopes, k.group) }}</small>
          </div>
          <div>
            <b>{{ name(k.effective) }}</b>
            <small>{{ sources[k.source] }}</small>
          </div>
          <div v-if="canBind" class="actions">
            <button
              v-if="k.source === 'key'"
              class="link"
              @click="emit('apply', { scope: { kind: 'keys', keys: [k.id] }, policy: '' })"
            >
              恢复继承
            </button>
            <button @click="emit('apply', { scope: { kind: 'keys', keys: [k.id] }, policy: k.effective })">
              更改
              <ArrowRight />
            </button>
          </div>
        </div>
        <p v-if="!rows.length">没有匹配的 Key。</p>
      </template>
    </div>
  </section>
</template>
<style scoped>
.overview {
  overflow: hidden;
}
.topline {
  padding: 18px 22px 14px;
}
.tiles {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(235px, 100%), 1fr));
  padding: 0 10px 12px;
}
.tiles button {
  padding: 10px 14px;
  gap: 14px;
  align-items: center;
  justify-content: start;
  text-align: left;
  background: none;
  border: none;
}
.tiles button + button {
  border-left: 1px solid var(--line-soft);
}
.tiles button[aria-expanded='true'],
.tiles button:hover {
  background: var(--canvas);
}
.tiles .glyph {
  display: grid;
  place-items: center;
  width: 42px;
  height: 42px;
  border-radius: 13px;
  background: var(--tint);
  color: var(--accent);
}
.glyph .lucide {
  width: 21px;
  height: 21px;
}
.tiles button:nth-child(2) .glyph {
  background: #e7f0ff;
  color: #345c9f;
}
.tiles button:nth-child(3) .glyph {
  background: #fcf0e3;
  color: #91571c;
}
.scope {
  display: grid;
  gap: 4px;
  overflow-wrap: anywhere;
}
.scope span,
.scope small {
  font-size: 12px;
  font-weight: 500;
  color: var(--muted);
}
.scope b {
  font-size: 15px;
}
.arrow {
  color: var(--muted);
}
[aria-expanded='true'] .arrow {
  transform: rotate(90deg);
}
.details {
  padding: 18px 24px;
  border-top: 1px solid var(--line);
  max-height: 500px;
  overflow: auto;
}
.line {
  display: grid;
  grid-template-columns: 1fr 1.4fr 215px;
  align-items: center;
  gap: 12px;
  padding-top: 12px;
  border-top: 1px solid var(--line-soft);
  font-size: 13px;
  overflow-wrap: anywhere;
}
.line small {
  display: block;
}
.line .actions {
  justify-content: end;
  gap: 16px;
}
@media (max-width: 1100px) {
  .tiles button {
    padding: 10px;
    gap: 9px;
  }
  .tiles .glyph {
    width: 34px;
    height: 34px;
  }
}
@media (max-width: 780px) {
  .tiles {
    grid-template-columns: 1fr;
  }
  .topline {
    padding: 15px 17px 10px;
    gap: 5px;
  }
  .tiles button + button {
    border-left: none;
    border-top: 1px solid var(--line-soft);
  }
  .tiles .glyph {
    width: 32px;
    height: 32px;
    border-radius: 9px;
  }
  .glyph .lucide {
    width: 17px;
    height: 17px;
  }
  .scope {
    grid-template-columns: 1fr auto;
    align-items: center;
  }
  .scope b {
    font-size: 13px;
    grid-column: 1/-1;
    grid-row: 2;
  }
  .scope span,
  .scope small {
    font-size: 11px;
  }
  .details {
    padding: 15px;
  }
  .line {
    grid-template-columns: 1fr 1fr;
    gap: 8px;
  }
  .line .actions {
    grid-column: 1/-1;
  }
}
</style>
