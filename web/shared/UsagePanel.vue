<script setup lang="ts">
import { computed } from 'vue'
import { count, ratio } from './format'
import type { Summary } from './sdk/types'
const props = defineProps<{ summary: Summary }>()
const series = computed(() => [
  { label: '普通输入', value: props.summary.input, color: 'var(--accent)' },
  { label: '缓存输入', value: props.summary.cached, color: '#ae681f' },
  ...(props.summary.cache_write
    ? [{ label: '缓存写入', value: props.summary.cache_write, color: '#8a58be' }]
    : []),
  { label: '输出', value: props.summary.output, color: '#5395de' },
])
const total = computed(() => String(series.value.reduce((n, row) => n + BigInt(row.value), 0n)))
</script>
<template>
  <section class="panel pad stack">
    <div class="between">
      <h2>用量构成</h2>
      <span class="tag">已核实</span>
    </div>
    <div>
      <strong class="amount wrap">{{ count(total) }}</strong>
      <small>{{ summary.calls || summary.images ? '文本单位' : '单位' }}</small>
    </div>
    <div v-if="summary.calls" class="between">
      <span>按次用量</span>
      <b>{{ count(summary.calls) }} 次</b>
    </div>
    <div v-if="summary.images" class="between">
      <span>已核实图像</span>
      <b>{{ count(summary.images) }} 张</b>
    </div>
    <div class="bar" aria-hidden="true">
      <i
        v-for="row in series"
        :key="row.label"
        :style="{ background: row.color, flexGrow: Number(row.value) }"
      />
    </div>
    <div class="tight">
      <div v-for="row in series" :key="row.label" class="row usage-line">
        <i class="dot" :style="{ color: row.color }" />
        <span class="grow">{{ row.label }}</span>
        <b class="wrap">{{ count(row.value) }}</b>
        <small>{{ ratio(row.value, total) }}</small>
      </div>
    </div>
  </section>
</template>
<style scoped>
.amount {
  font-size: 30px;
  line-height: 1.2;
  letter-spacing: -1px;
  font-weight: 750;
}
.panel {
  justify-content: space-between;
}
.tight {
  gap: 16px;
}
.bar {
  display: flex;
  height: 12px;
  border-radius: 5px;
  overflow: hidden;
  background: var(--bg);
}
.usage-line {
  font-size: 13px;
}
.usage-line span {
  color: var(--muted);
}
.usage-line small {
  min-width: 44px;
  text-align: right;
}
.dot {
  width: 9px;
  height: 9px;
  border-radius: 3px;
}
</style>
