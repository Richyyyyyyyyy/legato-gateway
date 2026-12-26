<script setup lang="ts">
import { computed } from 'vue'
import type { Rule } from '../../shared/sdk/types'
import { weights } from './behavior'

type Strategy = NonNullable<Rule['strategy']>
const props = defineProps<{ strategy: Strategy }>()
const emit = defineEmits<{ update: [Strategy] }>()
function update(patch: Partial<Strategy>) {
  emit('update', { ...props.strategy, ...patch })
}
const fields = Object.keys(weights) as (keyof typeof weights)[]
const peak = computed(() => Math.max(1, ...Object.values(props.strategy.weights ?? {})))
function number(event: Event) {
  const element = event.target as HTMLInputElement
  if (!element.value || !element.validity.valid) {
    element.reportValidity()
    return
  }
  return Number(element.value)
}
function change(key: 'escape_error_rate' | 'escape_ttft_ms' | 'top_k', event: Event) {
  const n = number(event)
  if (n !== undefined) update({ [key]: n })
}
function reweight(name: keyof typeof weights, event: Event) {
  const n = number(event)
  if (n !== undefined) update({ weights: { ...props.strategy.weights, [name]: n } })
}
</script>
<template>
  <template v-if="strategy.mode === 'least_loaded'">
    <p>优先沿用可用会话。再按优先级、负载和上次使用时间选择有空位的线路。</p>
    <label class="check">
      <input
        type="checkbox"
        :checked="strategy.prefer_rate"
        @change="update({ prefer_rate: !strategy.prefer_rate })"
      />
      费率可比时，先选费率较低的线路
    </label>
  </template>
  <template v-else>
    <label>
      参与抽选的候选数
      <input
        type="number"
        min="1"
        max="256"
        required
        :value="strategy.top_k"
        @change="change('top_k', $event)"
      />
      <small>填 1 时先看最高分。填 2 至 256 时在前几名中按分数抽选。</small>
    </label>
    <label class="check">
      <input
        type="checkbox"
        :checked="strategy.prefer_subscription"
        @change="update({ prefer_subscription: !strategy.prefer_subscription })"
      />
      优先使用订阅线路
    </label>
    <label class="check">
      <input
        type="checkbox"
        :checked="strategy.weighted_affinity"
        @change="update({ weighted_affinity: !strategy.weighted_affinity })"
      />
      把已有会话纳入评分
    </label>
    <small>
      {{
        strategy.weighted_affinity
          ? '若上次线路或会话线路进入前几名，会优先选择它。'
          : '默认先查上次线路和已有会话。超过以下阈值时不再优先沿用。'
      }}
    </small>
    <div class="grid2">
      <label>
        错误率上限（0 至 1）
        <input
          type="number"
          min="0"
          max="1"
          required
          step="any"
          :value="strategy.escape_error_rate ?? 0"
          @change="change('escape_error_rate', $event)"
        />
      </label>
      <label>
        首字耗时上限（毫秒）
        <input
          type="number"
          min="0"
          max="1000000000000"
          required
          step="any"
          :value="strategy.escape_ttft_ms ?? 0"
          @change="change('escape_ttft_ms', $event)"
        />
      </label>
    </div>
    <small>0 表示不设阈值。阈值用于优先沿用阶段，不移除候选。</small>
    <hr />
    <h4>评分权重</h4>
    <small>权重越大，影响越大。前八项至少一项大于 0。</small>
    <label v-for="name in fields" :key="name" class="weight">
      <span>{{ weights[name] }}</span>
      <span class="scale" aria-hidden="true">
        <i :style="{ width: (100 * (strategy.weights?.[name] ?? 0)) / peak + '%' }" />
      </span>
      <input
        type="number"
        min="0"
        max="1000000"
        step="any"
        required
        :value="strategy.weights?.[name] ?? 0"
        @change="reweight(name, $event)"
      />
    </label>
    <small>上次线路与会话线路两项只在纳入评分后生效。</small>
  </template>
  <div class="notice">负载和评分方式只选一条线路，不会再次发送。</div>
</template>
<style scoped>
.weight {
  display: grid;
  grid-template-columns: 84px 1fr 94px;
  align-items: center;
  gap: 12px;
  font-weight: 500;
}
.weight input {
  width: 100%;
  min-height: 34px;
  padding: 5px 7px;
}
.scale {
  height: 7px;
  background: var(--line-soft);
  border-radius: 8px;
  overflow: hidden;
}
.scale i {
  display: block;
  height: 100%;
  background: var(--accent);
  border-radius: 8px;
}
</style>
