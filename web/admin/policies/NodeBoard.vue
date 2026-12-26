<script setup lang="ts">
import { computed } from 'vue'
import {
  LockKeyhole,
  ArrowRight,
  Plus,
  ShieldCheck,
  ReceiptText,
  RotateCw,
  ArrowDown,
  Split,
  Route,
  OctagonX,
  Check,
  ChevronRight,
} from '@lucide/vue'
import type { Policy, Preview } from '../../shared/sdk/types'
import { branch, firstChoice, fallback } from './behavior'
import { reason } from '../labels'

const props = defineProps<{ policy: Policy; preview?: Preview }>()
const emit = defineEmits<{ select: [i: number, node: 'condition' | 'order' | 'retry']; add: [] }>()
const hit = computed(() => props.policy.rules.findIndex((r) => r.id === props.preview?.decision.rule))
function status(i: number) {
  if (hit.value < 0) return '待试算'
  return hit.value === i ? '命中' : i < hit.value ? '条件不符' : '前面已命中'
}
function next(i: number) {
  const r = props.policy.rules[i]
  if (i !== hit.value || !props.preview) return r.attempts === 2 ? '明确未受理时' : '即使未受理也停止'
  const { decision } = props.preview
  return decision.on_decline ? '仅确认未受理 → ' + decision.on_decline : reason(decision.stop)
}
</script>
<template>
  <div class="board">
    <div class="cap">
      <div class="row">
        <ShieldCheck />
        <strong>入口授权</strong>
        <ArrowRight />
        <span>模型与区域检查</span>
      </div>
      <span class="guard">
        <LockKeyhole />
        固定检查
      </span>
    </div>
    <div class="junction">
      <ArrowDown />
      从上到下，命中第一条后停止匹配
    </div>
    <ol class="flow" aria-label="策略节点">
      <li v-for="(r, i) in policy.rules" :key="i" class="lane" :class="{ hit: i === hit }">
        <button type="button" @click="emit('select', i, 'condition')">
          <span class="sr-only">编辑第 {{ i + 1 }} 条条件</span>
          <span class="kicker">
            <Split />
            条件 {{ i + 1 }}
          </span>
          <b>{{ branch(r, i) }}</b>
          <small>
            <Check v-if="i === hit" />
            {{ status(i) }}
          </small>
        </button>
        <ArrowRight class="connector" />
        <button type="button" @click="emit('select', i, 'order')">
          <span class="sr-only">编辑第 {{ i + 1 }} 条排序</span>
          <span class="kicker">
            <Route />
            选择线路
          </span>
          <b>{{ firstChoice(r) }}</b>
          <small>
            {{
              i === hit && preview
                ? '首选 ' + (preview.decision.first || '无可用线路')
                : r.order.length > 1
                  ? '相同时再看次序'
                  : '从合格线路中选择'
            }}
          </small>
        </button>
        <ArrowRight class="connector" />
        <button type="button" @click="emit('select', i, 'retry')">
          <span class="sr-only">编辑第 {{ i + 1 }} 条切换</span>
          <span class="kicker">
            <RotateCw />
            安全切换
          </span>
          <b>{{ fallback(r) }}</b>
          <small>{{ next(i) }}</small>
        </button>
      </li>
    </ol>
    <button class="insert" type="button" @click="emit('add')" :disabled="policy.rules.length >= 8">
      <Plus />
      添加条件分支
    </button>
    <div class="cap bottom">
      <span>
        <LockKeyhole />
        授权与预算复核
      </span>
      <ChevronRight />
      <span>
        <OctagonX />
        结果未知不重发
      </span>
      <ChevronRight />
      <span>
        <ReceiptText />
        留证与核销
      </span>
    </div>
  </div>
</template>
<style scoped>
.board {
  container-type: inline-size;
  padding: 20px;
  border: 1px solid var(--line);
  border-radius: 12px;
  background:
    radial-gradient(circle, #cfdde0 1px, transparent 1px) 0 0/16px 16px,
    #f7fafb;
}
.cap {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  color: #d8efed;
  background: var(--deep);
  padding: 14px 17px;
  border-radius: 10px;
  font-size: 13px;
}
.cap .lucide {
  width: 16px;
  color: var(--glint);
}
.cap strong {
  color: white;
}
.guard,
.cap span {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}
.guard {
  font-size: 11px;
}
.junction {
  display: flex;
  align-items: center;
  gap: 9px;
  padding: 15px 10px;
  color: var(--muted);
  font-size: 12px;
}
.flow {
  display: grid;
  gap: 14px;
  list-style: none;
  padding: 0;
}
.lane {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 25px minmax(0, 1.16fr) 25px minmax(0, 1.14fr);
  align-items: stretch;
}
.lane button {
  border-radius: 10px;
  align-items: start;
  justify-content: center;
  text-align: left;
  display: flex;
  flex-direction: column;
  gap: 7px;
  padding: 13px;
  box-shadow: 0 2px 3px #16374005;
}
.lane button:hover {
  background: #fff;
  border-color: var(--accent);
  box-shadow: 0 2px 6px #0c755617;
}
.lane .connector {
  align-self: center;
  justify-self: center;
  width: 20px;
  height: 20px;
  color: #82939a;
}
.lane b {
  font-size: 14px;
}
.kicker,
.lane small {
  display: flex;
  align-items: center;
  gap: 5px;
  overflow-wrap: anywhere;
  color: var(--muted);
  font-size: 11px;
  font-weight: 550;
}
.kicker .lucide,
.lane small .lucide {
  width: 14px;
  height: 14px;
}
.hit button {
  border-color: #54ad9b;
  background: #f3fffb;
  box-shadow: 0 0 0 2px #99e5cd33;
}
.hit .connector,
.hit .kicker,
.hit small {
  color: var(--accent);
}
.insert {
  margin: 15px 0;
  color: var(--accent);
  border: 1px dashed #94b8b1;
  background: white;
  width: 100%;
}
.bottom {
  background: #e8eff1;
  color: #364d53;
  justify-content: space-evenly;
  font-size: 12px;
  font-weight: 600;
  padding-inline: 8px;
}
.bottom .lucide {
  color: #54747b;
}
@container (max-width:530px) {
  .cap {
    padding: 11px;
    font-size: 12px;
    flex-wrap: wrap;
  }
  .cap .guard {
    display: none;
  }
  .lane {
    display: flex;
    flex-direction: column;
    padding: 11px;
    background: white;
    border: 1px solid var(--input);
    border-radius: 10px;
  }
  .lane.hit {
    background: #f0fff9;
    border-color: #4ca38f;
  }
  .lane button {
    display: grid;
    grid-template-columns: 90px 1fr;
    justify-content: start;
    align-items: center;
    padding: 9px 10px;
    gap: 3px;
    width: 100%;
    min-height: 55px;
  }
  .lane b {
    font-size: 13px;
  }
  .lane small {
    grid-column: 2;
  }
  .connector {
    transform: rotate(90deg);
  }
  .bottom {
    justify-content: start;
    display: grid;
  }
  .bottom > .lucide {
    display: none;
  }
}
@media (max-width: 680px) {
  .board {
    padding: 10px;
  }
  .junction {
    padding: 12px 5px;
    font-size: 11px;
  }
}
</style>
