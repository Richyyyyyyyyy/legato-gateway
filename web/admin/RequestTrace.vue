<script setup lang="ts">
import { ArrowRight, Waypoints, ShieldCheck, ArrowDown } from '@lucide/vue'
import { useTemplateRef } from 'vue'
import type { Receipt } from '../shared/sdk/types'
import { count, stamp, stateText } from '../shared/format'
import StatusTag from '../shared/StatusTag.vue'
import DecisionFacts from './DecisionFacts.vue'
import { reason, order } from './labels'
defineProps<{ receipt: Receipt }>()
defineEmits<{ compare: [] }>()
const rows = useTemplateRef<HTMLLIElement[]>('rows')
function jump(index: number) {
  const item = rows.value?.find((row) => row.dataset.index === String(index))
  item?.focus({ preventScroll: true })
  item?.scrollIntoView({ block: 'center' })
}
</script>
<template>
  <hr />
  <div class="between">
    <h3 class="row">
      <Waypoints />
      路由决定
    </h3>
    <button class="link" @click="$emit('compare')">
      用此请求比较策略
      <ArrowRight />
    </button>
  </div>
  <nav class="path" aria-label="实际尝试路径">
    <div class="start">
      <small>命中分支</small>
      <b class="wrap">{{ receipt.decision.rule }}</b>
    </div>
    <template v-for="(attempt, i) in receipt.attempts" :key="attempt.id">
      <ArrowRight class="right" />
      <ArrowDown class="down" />
      <button type="button" @click="jump(i)" :aria-label="'定位第 ' + (i + 1) + ' 次尝试'">
        <small>第 {{ i + 1 }} 次 · {{ stateText(attempt.state) }}</small>
        <b class="wrap">{{ attempt.target }}</b>
      </button>
    </template>
  </nav>
  <dl class="facts">
    <dt>发布快照</dt>
    <dd>v{{ receipt.revision }} · 授权代次 {{ receipt.generation }}</dd>
    <dt>策略 / 分支</dt>
    <dd>{{ receipt.decision.policy }} / {{ receipt.decision.rule }}</dd>
    <dt>排序依据</dt>
    <dd>{{ order(receipt.decision.order) }}</dd>
    <template v-if="receipt.decision.affinity_reason">
      <dt>会话判断</dt>
      <dd>{{ reason(receipt.decision.affinity_reason) }}</dd>
    </template>
    <dt>首选目标</dt>
    <dd>{{ receipt.decision.first || '无' }}</dd>
    <dt>备选条件</dt>
    <dd>
      {{
        receipt.decision.on_decline
          ? '仅在明确未受理并通过复核后可尝试 ' + receipt.decision.on_decline
          : reason(receipt.decision.stop)
      }}
    </dd>
    <template v-if="receipt.mode === 'standalone'">
      <dt>客户费用上限</dt>
      <dd>{{ count(receipt.retail_max) }} 测试点</dd>
      <dt>冻结到期时间</dt>
      <dd>{{ stamp(receipt.expires_at, 'full') }}</dd>
    </template>
  </dl>
  <DecisionFacts :facts="receipt.facts" />
  <hr />
  <h3 class="row">
    <ShieldCheck />
    实际尝试 · {{ receipt.attempts.length }} 次
  </h3>
  <ol class="timeline">
    <li
      v-for="(attempt, i) in receipt.attempts"
      :key="attempt.id"
      ref="rows"
      tabindex="-1"
      :data-index="i"
      class="tight"
    >
      <span class="step">{{ i + 1 }}</span>
      <div class="between">
        <b class="wrap">{{ attempt.target }}</b>
        <StatusTag :value="attempt.state" />
      </div>
      <small class="wrap">尝试号 {{ attempt.id }}</small>
      <dl class="facts">
        <dt>网关许可时间</dt>
        <dd>{{ attempt.permit_at ? stamp(attempt.permit_at) : '未记录' }}</dd>
        <dt>结束时间</dt>
        <dd>{{ attempt.finished_at ? stamp(attempt.finished_at) : '—' }}</dd>
        <template v-if="attempt.reason">
          <dt>原因</dt>
          <dd>{{ reason(attempt.reason) }}</dd>
        </template>
        <template v-if="attempt.http_status">
          <dt>HTTP 状态</dt>
          <dd>{{ attempt.http_status }}</dd>
        </template>
        <dt>用量证据</dt>
        <dd>{{ stateText(attempt.evidence?.state ?? 'absent') }}</dd>
        <dt>采购上限</dt>
        <dd>{{ count(attempt.max_cost) }} 个采购单位</dd>
        <dt>确认采购</dt>
        <dd>{{ attempt.cost == null ? '暂无记录' : count(attempt.cost) + ' 个采购单位' }}</dd>
      </dl>
    </li>
  </ol>
  <p class="notice warn" v-if="receipt.decision.on_decline && receipt.attempts.length === 1">
    未尝试备选目标 {{ receipt.decision.on_decline }}。{{
      receipt.state === 'unknown'
        ? '执行结果不明，禁止自动重发。'
        : '备选只表示策略允许，实际尝试以上方记录为准。'
    }}
  </p>
</template>
<style scoped>
.timeline {
  list-style: none;
  padding: 0;
  margin-left: 14px;
}
.timeline li {
  position: relative;
  padding: 0 0 24px 28px;
  border-left: 1px solid var(--line);
}
.timeline li:last-child {
  padding-bottom: 0;
}
.step {
  left: -14px;
  top: -1px;
  position: absolute;
  background: var(--tint);
  color: var(--accent);
  font-weight: 800;
  border-radius: 50%;
  height: 28px;
  width: 28px;
  display: grid;
  place-items: center;
}
.timeline dl {
  padding: 14px;
  background: var(--canvas);
  border-radius: 10px;
  gap: 7px 12px;
}
h3 .lucide {
  color: var(--accent);
}
.path {
  display: flex;
  align-items: center;
  gap: 14px;
  background: var(--canvas);
  padding: 16px;
  border: 1px solid var(--line);
  border-radius: 12px;
}
.path button,
.path .start {
  flex: 1;
  min-width: 0;
  text-align: left;
  display: grid;
  justify-content: stretch;
  gap: 3px;
  padding: 10px 14px;
}
.path button {
  color: var(--accent);
  border-color: #b7dcd4;
}
.path .down {
  display: none;
}
.path .lucide {
  color: var(--muted);
}
@media (max-width: 610px) {
  .path {
    display: grid;
    gap: 6px;
    padding: 10px;
  }
  .path .right {
    display: none;
  }
  .path .down {
    display: block;
    margin-left: 22px;
  }
  .path .start,
  .path button {
    display: flex;
    align-items: center;
    justify-content: space-between;
  }
}
</style>
