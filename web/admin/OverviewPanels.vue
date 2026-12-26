<script setup lang="ts">
import { computed, ref } from 'vue'
import { ArrowUpRight, Send, FileClock, Activity, CircleHelp } from '@lucide/vue'
import type { Summary } from '../shared/sdk/types'
import HistoryChart from '../shared/HistoryChart.vue'
import UsagePanel from '../shared/UsagePanel.vue'
import { count, ratio } from '../shared/format'
const props = defineProps<{ summary: Summary }>()
defineEmits<{ unknown: [] }>()
const usage = ref(false)
const cards = computed(() => [
  {
    label: '请求总数',
    value: props.summary.requests,
    icon: Activity,
    kind: 'accent',
    note: '按逻辑请求统计',
  },
  {
    label: '响应已写出',
    value: props.summary.written,
    icon: Send,
    kind: 'info',
    note: '占比 ' + ratio(props.summary.written, props.summary.requests),
  },
  {
    label: '结果待核实',
    value: props.summary.unknown,
    icon: CircleHelp,
    kind: 'warn',
    note: '查看待核实请求',
    action: true,
  },
  { label: '待结算', value: props.summary.open, icon: FileClock, kind: 'neutral', note: '尚未完成结算' },
])
</script>
<template>
  <section class="grid4" aria-label="请求概况">
    <div class="panel stat" v-for="card in cards" :key="card.label">
      <div class="between">
        <span>{{ card.label }}</span>
        <span class="tag badge" :class="card.kind"><component :is="card.icon" /></span>
      </div>
      <strong class="wrap">{{ count(card.value) }}</strong>
      <button class="link" v-if="card.action" @click="$emit('unknown')">
        {{ card.note }}
        <ArrowUpRight />
      </button>
      <small v-else>{{ card.note }}</small>
    </div>
  </section>
  <div class="trends">
    <section class="panel stack pad">
      <div class="between">
        <h2>{{ usage ? '用量趋势' : '请求趋势' }}</h2>
        <div class="segment">
          <button :aria-pressed="!usage" @click="usage = false">请求</button>
          <button :aria-pressed="usage" @click="usage = true">用量</button>
        </div>
      </div>
      <HistoryChart :hours="summary.hours" :usage="usage" />
    </section>
    <UsagePanel :summary="summary" />
  </div>
</template>
<style scoped>
.stat {
  padding: 18px 21px;
  display: grid;
  gap: 4px;
}
.stat .between {
  font-size: 13px;
  font-weight: 600;
  color: var(--muted);
}
.stat strong {
  font-weight: 750;
  font-size: 32px;
  line-height: 1.22;
  letter-spacing: -0.03em;
}
.stat .badge {
  padding: 7px;
  border-radius: 9px;
}
.stat .link,
.stat small {
  font-size: 12px;
  min-height: 22px;
  display: flex;
  align-items: center;
  justify-self: start;
  gap: 4px;
}
.stat .link .lucide {
  width: 14px;
  height: 14px;
}
.trends {
  display: grid;
  grid-template-columns: minmax(0, 2fr) minmax(290px, 1fr);
  gap: 20px;
}
@media (max-width: 1140px) {
  .stat {
    padding: 14px 16px;
  }
}
@media (max-width: 790px) {
  .trends {
    grid-template-columns: 1fr;
    gap: 14px;
  }
}
@media (max-width: 500px) {
  .stat .badge {
    padding: 5px;
  }
  .stat .between {
    gap: 3px;
    font-size: 12px;
  }
  .stat strong {
    font-size: 26px;
  }
  .stat {
    padding: 12px;
  }
  .stat .link,
  .stat small {
    font-size: 11px;
  }
}
</style>
