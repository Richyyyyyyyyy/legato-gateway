<script setup lang="ts">
import { ArrowRight, Repeat2, CircleStop } from '@lucide/vue'
import type { Policy } from '../../shared/sdk/types'
import { branch, fallback, ordering } from './behavior'
defineProps<{ policy: Policy; compact?: boolean }>()
</script>
<template>
  <ol class="paths" :class="{ compact }">
    <li v-for="(r, i) in policy.rules" :key="i" class="path">
      <span class="condition">
        <i v-if="!compact">{{ i + 1 }}</i>
        {{ branch(r, i) }}
      </span>
      <ArrowRight aria-hidden="true" />
      <b>{{ ordering(r) }}</b>
      <span :class="['switch', { allow: r.attempts === 2 }]">
        <Repeat2 v-if="r.attempts === 2" />
        <CircleStop v-else />
        {{ fallback(r) }}
      </span>
    </li>
  </ol>
</template>
<style scoped>
.paths {
  list-style: none;
  margin: 0;
  padding: 0;
  container-type: inline-size;
}
.path {
  display: grid;
  grid-template-columns: 114px 16px minmax(0, 1fr) auto;
  align-items: center;
  gap: 12px;
  min-height: 48px;
  font-size: 13px;
}
.path + .path {
  border-top: 1px dashed var(--line);
}
.path > .lucide {
  width: 15px;
  color: #8c9ca0;
}
.condition {
  color: var(--muted);
  display: flex;
  gap: 9px;
  align-items: center;
}
.condition i {
  font-family: var(--mono);
  font-style: normal;
  font-size: 11px;
  background: var(--tint);
  color: var(--accent);
  width: 20px;
  height: 20px;
  border-radius: 50%;
  display: grid;
  place-items: center;
}
.switch {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
  color: var(--muted);
}
.switch.allow {
  color: var(--success);
}
.switch .lucide {
  width: 14px;
}
.compact .path {
  grid-template-columns: 62px 12px minmax(0, 1fr) auto;
  gap: 10px;
  min-height: 45px;
  font-size: 12px;
}
@container (max-width:415px) {
  .paths .path {
    grid-template-columns: 1fr auto;
    padding: 10px 0;
    gap: 6px;
  }
  .path > .lucide {
    display: none;
  }
  .path > b {
    grid-column: 1/-1;
    grid-row: 2;
  }
  .condition {
    font-size: 12px;
  }
}
</style>
