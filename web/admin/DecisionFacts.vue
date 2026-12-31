<script setup lang="ts">
import type { Facts } from '../shared/sdk/types'
import { count } from '../shared/format'
import { reason } from './labels'
defineProps<{ facts: Facts }>()
</script>
<template>
  <div class="tight">
    <div class="actions">
      <span class="tag">{{ facts.delegated ? '委托' : '独立' }}</span>
      <span v-if="facts.delegated && facts.trial_generation" class="tag">
        隔离演练 · 入口代次 {{ facts.trial_generation }}
      </span>
      <span v-if="facts.unit === 'call'" class="tag">按次计量 · 最多一次发送</span>
      <span v-if="facts.unit === 'image'" class="tag">按张计量</span>
      <span class="tag">{{ facts.tools ? '含工具' : '无工具' }}</span>
      <span class="tag">{{ facts.stream ? '流式' : '非流式' }}</span>
      <span class="tag">会话偏好 · {{ facts.affinity || '无' }}</span>
    </div>
    <div v-if="facts.candidates.length" class="table-wrap candidates">
      <table aria-label="候选与排除依据">
        <thead>
          <tr>
            <th>候选</th>
            <th>故障域</th>
            <th>优先级</th>
            <th>采购上限（采购单位）</th>
            <th>资格</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="c in facts.candidates" :key="c.id">
            <td data-label="候选">{{ c.id }}</td>
            <td data-label="故障域">{{ c.domain }}</td>
            <td data-label="优先级">{{ c.priority }}</td>
            <td data-label="采购上限（采购单位）">{{ count(c.cost) }}</td>
            <td>
              <span :class="['tag', c.excluded ? 'warn' : 'ok']">
                {{ c.excluded ? reason(c.excluded) : '符合条件' }}
              </span>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
    <small v-else>没有候选记录。</small>
  </div>
</template>
<style scoped>
.candidates {
  container-type: inline-size;
}
@container (max-width:455px) {
  table,
  tbody {
    display: block;
  }
  thead {
    position: absolute;
    clip-path: inset(50%);
    width: 1px;
    height: 1px;
    overflow: hidden;
  }
  tr {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    align-items: center;
    padding: 12px 4px;
    border-top: 1px solid var(--line);
    gap: 10px;
  }
  tr td {
    display: grid;
    padding: 0;
    white-space: normal;
    overflow-wrap: anywhere;
    border: none;
  }
  td:first-child {
    font-weight: 750;
  }
  td:first-child:before {
    display: none;
  }
  td:before {
    content: attr(data-label);
    font-size: 11px;
    color: var(--muted);
  }
  td:last-child {
    grid-row: 1;
    grid-column: 2;
    justify-content: end;
  }
  td:nth-child(4) {
    grid-column: span 2;
  }
}
</style>
