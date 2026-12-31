<script setup lang="ts">
import { ref } from 'vue'
import { Copy, Check, Info } from '@lucide/vue'
import { count, stamp } from './format'
import StatusTag from './StatusTag.vue'
import type { RequestRow } from './sdk/types'
const props = defineProps<{ record: RequestRow }>()
const copied = ref('')
async function copy() {
  try {
    await navigator.clipboard.writeText(props.record.request_id)
    copied.value = '已复制请求号'
  } catch {
    copied.value = '请手动选中并复制请求号'
  }
}
</script>
<template>
  <div class="tight">
    <div class="between">
      <strong class="wrap code">{{ record.request_id }}</strong>
      <button type="button" class="link" @click="copy">
        <Check v-if="copied === '已复制请求号'" />
        <Copy v-else />
        复制请求号
      </button>
    </div>
    <small role="status" v-if="copied">{{ copied }}</small>
    <div class="row actions">
      <b class="wrap">{{ record.model }}</b>
      <span class="tag">{{ record.key }}</span>
      <small>{{ stamp(record.created_at, 'full') }}</small>
    </div>
  </div>
  <div class="evidence">
    <div
      v-for="pair in [
        ['请求状态', record.state],
        ['响应写出', record.delivery],
        ['用量证据', record.evidence?.state ?? 'absent'],
        ['结算状态', record.settlement],
      ]"
      :key="pair[0]"
    >
      <small>{{ pair[0] }}</small>
      <StatusTag :value="pair[1]" />
    </div>
  </div>
  <div v-if="record.state === 'unknown'" class="notice warn">
    <Info />
    请求可能已执行，网关不会自动重发。请保留请求号，以便核实。
  </div>
  <dl class="amounts">
    <div v-if="record.evidence?.state === 'verified' && 'calls' in record.evidence.units">
      <dt>按次用量</dt>
      <dd>{{ count(record.evidence.units.calls) }} 次</dd>
    </div>
    <template v-else-if="record.evidence?.state === 'verified' && 'image' in record.evidence.units">
      <div>
        <dt>图像数量</dt>
        <dd>{{ count(record.evidence.units.image.count) }} 张</dd>
      </div>
      <div>
        <dt>实测尺寸</dt>
        <dd>{{ record.evidence.units.image.width }} × {{ record.evidence.units.image.height }} 像素</dd>
      </div>
    </template>
    <template v-else-if="record.evidence?.state === 'verified' && 'input' in record.evidence.units">
      <div>
        <dt>普通输入</dt>
        <dd>{{ count(record.evidence.units.input) }} 单位</dd>
      </div>
      <div>
        <dt>缓存输入</dt>
        <dd>{{ count(record.evidence.units.cached) }} 单位</dd>
      </div>
      <div v-if="record.evidence.units.cache_write">
        <dt>缓存写入</dt>
        <dd>{{ count(record.evidence.units.cache_write) }} 单位</dd>
      </div>
      <div>
        <dt>输出</dt>
        <dd>{{ count(record.evidence.units.output) }} 单位</dd>
      </div>
    </template>
    <div v-else>
      <dt>用量</dt>
      <dd>暂无可核实的用量</dd>
    </div>
    <div>
      <dt>测试点数</dt>
      <dd>
        {{
          record.settlement === 'delegated'
            ? '由委托方结算'
            : record.posted == null
              ? '暂无入账记录'
              : count(record.posted) + ' 点'
        }}
      </dd>
    </div>
  </dl>
  <p class="muted sm">写出状态由网关记录，无法证明客户端已收齐响应。结算以单独的入账记录为准。</p>
</template>
<style scoped>
.evidence {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 14px;
  padding: 14px;
  background: var(--canvas);
  border: 1px solid var(--line);
  border-radius: 10px;
}
.evidence small {
  display: block;
  margin-bottom: 7px;
}
.amounts {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 14px;
  padding-inline: 15px;
  font-size: 13px;
}
.amounts dt {
  font-size: 12px;
  color: var(--muted);
  margin-bottom: 5px;
}
.amounts dd {
  font-weight: 650;
  overflow-wrap: anywhere;
}
@media (max-width: 610px) {
  .evidence,
  .amounts {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
</style>
