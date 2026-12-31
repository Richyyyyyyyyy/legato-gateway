<script setup lang="ts">
import { computed, ref, useId } from 'vue'
import type { Hour } from './sdk/types'
import { count, stamp } from './format'

const props = defineProps<{ hours: Hour[]; usage?: boolean }>()
const id = 'area-' + useId()
const focus = ref(-1)
const lines = computed(() =>
  props.usage
    ? ([
        { label: '普通输入', key: 'input', color: 'var(--accent)' },
        { label: '缓存输入', key: 'cached', color: '#ae681f' },
        ...(props.hours.some((h) => h.cache_write)
          ? [{ label: '缓存写入', key: 'cache_write', color: '#8a58be' } as const]
          : []),
        ...(props.hours.some((h) => h.calls)
          ? [{ label: '按次用量', key: 'calls', color: '#007f71' } as const]
          : []),
        ...(props.hours.some((h) => h.images)
          ? [{ label: '图像（张）', key: 'images', color: '#b7493e' } as const]
          : []),
        { label: '输出', key: 'output', color: '#5395de' },
      ] as const)
    : ([
        { label: '请求', key: 'requests', color: 'var(--accent)' },
        { label: '已写出', key: 'written', color: '#69a5ee' },
        { label: '待核实', key: 'unknown', color: '#d18c27' },
      ] as const),
)
// SVG coordinates are relative. Keep exact quantities as decimal strings for labels and tooltips.
const top = computed(() => {
  let peak = 1n
  for (const series of lines.value) {
    for (const hour of props.hours) {
      const n = BigInt(hour[series.key] ?? '0')
      if (n > peak) peak = n
    }
  }
  const step = 10n ** BigInt(Math.max(0, peak.toString().length - 2))
  return ((peak + step * 4n - 1n) / (step * 4n)) * 4n * step
})
const ticks = computed(() => [4n, 3n, 2n, 1n, 0n].map((t) => count((t * top.value) / 4n)))
const x = (i: number) => (100 * (i + 0.5)) / props.hours.length
const y = (v: string) => 100 - (100 * Number(v)) / Number(top.value)
const paths = computed(() =>
  lines.value.map((series) => ({
    ...series,
    points: props.hours.map((h, i) => x(i) + ',' + y(h[series.key] ?? '0')).join(' '),
  })),
)
const axisLabels = computed(() =>
  props.hours
    .map((h, i) => ({ label: stamp(h.created_at, 'minute'), x: x(i) }))
    .filter((_, i) => i % 6 === 0 || i === props.hours.length - 1),
)
const current = computed(() => props.hours[focus.value])
function keydown(event: KeyboardEvent, i: number) {
  const button = event.currentTarget as HTMLButtonElement
  const next = event.key === 'ArrowRight' ? button.nextElementSibling : button.previousElementSibling
  if (next instanceof HTMLButtonElement) next.focus()
  else focus.value = i
}
</script>

<template>
  <div class="trend tight">
    <div class="actions">
      <span v-for="series in lines" :key="series.key" class="legend">
        <i :style="{ background: series.color }" />
        {{ series.label }}
      </span>
    </div>
    <div v-if="hours.length" class="plot">
      <div class="ticks">
        <span v-for="n in ticks" :key="n">{{ n }}</span>
      </div>
      <div class="frame" @keydown.esc="focus = -1">
        <div class="lines"><i v-for="n in 5" :key="n" /></div>
        <svg aria-hidden="true" viewBox="0 0 100 100" preserveAspectRatio="none">
          <defs>
            <linearGradient :id="id" x1="0" x2="0" y1="0" y2="1">
              <stop stop-color="var(--accent)" stop-opacity=".16" />
              <stop offset="1" stop-color="var(--accent)" stop-opacity=".01" />
            </linearGradient>
          </defs>
          <polygon
            :fill="'url(#' + id + ')'"
            :points="x(0) + ',100 ' + paths[0].points + ' ' + x(hours.length - 1) + ',100'"
          />
          <polyline
            v-for="(series, i) in paths"
            :key="series.key"
            :points="series.points"
            fill="none"
            :stroke="series.color"
            :stroke-width="i === 0 ? 2.5 : 1.8"
            :stroke-dasharray="i === 1 ? '5,3' : ''"
            stroke-linecap="round"
            stroke-linejoin="round"
            vector-effect="non-scaling-stroke"
          />
        </svg>
        <div class="points" @mouseleave="focus = -1">
          <button
            v-for="(h, i) in hours"
            :key="h.created_at"
            :tabindex="i === Math.max(0, focus) ? 0 : -1"
            :aria-label="
              stamp(h.created_at) +
              ' 起一小时，' +
              lines.map((s) => s.label + ' ' + (h[s.key] ?? '0')).join('，')
            "
            @focus="focus = i"
            @blur="focus = -1"
            @mouseenter="focus = i"
            @click="focus = i"
            @keydown.right.prevent="keydown($event, i)"
            @keydown.left.prevent="keydown($event, i)"
          />
        </div>
        <div v-if="current" class="cursor" :style="{ left: x(focus) + '%' }" aria-hidden="true">
          <i
            v-for="s in lines"
            :key="s.key"
            :style="{ top: y(current[s.key] ?? '0') + '%', background: s.color }"
          />
          <div class="tip" :class="{ flip: x(focus) > 50 }">
            <div>{{ stamp(current.created_at, 'short').slice(0, -3) }} 起一小时</div>
            <div v-for="s in lines" :key="s.key" class="between">
              <span>{{ s.label }}</span>
              <b>{{ count(current[s.key] ?? '0') }}</b>
            </div>
          </div>
        </div>
        <span v-for="label in axisLabels" :key="label.x" class="tick" :style="{ left: label.x + '%' }">
          {{ label.label }}
        </span>
      </div>
    </div>
    <div v-else class="empty">没有可显示的时段</div>
  </div>
</template>
<style scoped>
.trend {
  gap: 24px;
}
.legend {
  font-size: 12px;
  color: var(--muted);
  display: flex;
  align-items: center;
  gap: 6px;
  margin-right: 9px;
}
.legend i {
  width: 13px;
  height: 3px;
  border-radius: 2px;
}
.plot {
  display: flex;
  gap: 14px;
  margin: 0 9px 27px 0;
  height: 168px;
  color: var(--muted);
  font-size: 11px;
  font-weight: 600;
}
.ticks,
.lines {
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  justify-content: space-between;
  line-height: 0;
}
.frame {
  flex: 1;
  min-width: 0;
  position: relative;
}
.lines,
svg,
.points {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
}
.lines i {
  width: 100%;
  border-top: 1px dashed var(--line);
}
.lines i:last-child {
  border-top-style: solid;
}
.points {
  display: flex;
}
.points button {
  flex: 1;
  min-width: 0;
  background: transparent !important;
  border: none;
  border-radius: 0;
  padding: 0;
  cursor: crosshair;
}
.cursor {
  height: 100%;
  position: absolute;
  top: 0;
  pointer-events: none;
  border-left: 1px dashed var(--muted);
}
.cursor i {
  position: absolute;
  left: -5px;
  width: 9px;
  height: 9px;
  border-radius: 50%;
  transform: translateY(-50%);
  border: 1.5px solid white;
}
.tip {
  position: absolute;
  left: 8px;
  top: 5px;
  background: #182733f5;
  color: white;
  padding: 12px 14px;
  line-height: 1.9;
  white-space: nowrap;
  box-shadow: 0 6px 18px #18273312;
  border-radius: 9px;
  font-size: 12px;
  min-width: 150px;
}
.tip.flip {
  left: auto;
  right: 8px;
}
.tip > div:first-child {
  color: #c5d4de;
  margin-bottom: 5px;
  font-size: 11px;
}
.tick {
  position: absolute;
  bottom: -27px;
  transform: translateX(-50%);
}
@media (max-width: 650px) {
  .plot {
    height: 135px;
    font-size: 10px;
  }
  .legend {
    margin-right: 0;
  }
  .tip {
    padding: 8px 10px;
    min-width: 125px;
    font-size: 11px;
  }
  .tip > div:first-child {
    font-size: 10px;
  }
}
</style>
