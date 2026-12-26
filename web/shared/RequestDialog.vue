<script setup lang="ts">
import { ref, shallowRef, onMounted } from 'vue'
import { RefreshCw } from '@lucide/vue'
import SheetDialog from './SheetDialog.vue'
import ReceiptSummary from './ReceiptSummary.vue'
import { explain, type Client } from './sdk/client'
import type { RequestRow, Receipt } from './sdk/types'
const props = defineProps<{ api: Client; id: string }>()
const emit = defineEmits<{ close: [] }>()
const record = shallowRef<RequestRow | Receipt>()
const error = ref('')
const busy = ref(false)
async function load() {
  busy.value = true
  error.value = ''
  try {
    record.value = await props.api.request(props.id)
  } catch (e) {
    error.value = explain(e)
  } finally {
    busy.value = false
  }
}
onMounted(load)
</script>
<template>
  <SheetDialog wide title="请求详情" @close="emit('close')">
    <div v-if="busy" class="empty" role="status">
      <RefreshCw class="spin" />
      正在读取记录…
    </div>
    <div v-else-if="error" class="empty" role="alert">
      {{ error }}
      <button @click="load">重试</button>
    </div>
    <template v-else-if="record">
      <ReceiptSummary :record="record" />
      <slot v-if="'attempts' in record" :receipt="record" />
      <div class="actions">
        <button @click="load">
          <RefreshCw />
          刷新状态
        </button>
      </div>
    </template>
  </SheetDialog>
</template>
