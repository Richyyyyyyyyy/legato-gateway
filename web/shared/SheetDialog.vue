<script setup lang="ts">
import { ref, onMounted, onBeforeUnmount, useId } from 'vue'
import { X } from '@lucide/vue'
defineProps<{ title: string; wide?: boolean; busy?: boolean }>()
const emit = defineEmits<{ close: [] }>()
const dialog = ref<HTMLDialogElement>()
const id = useId()
onMounted(() => dialog.value?.showModal())
// Close while still mounted so the browser can restore the opener's focus.
onBeforeUnmount(() => dialog.value?.close())
</script>
<template>
  <dialog ref="dialog" :class="{ wide }" :aria-labelledby="id" @cancel.prevent="!busy && emit('close')">
    <header class="between">
      <h2 :id="id">{{ title }}</h2>
      <button type="button" class="icon" aria-label="关闭" :disabled="busy" @click="emit('close')">
        <X />
      </button>
    </header>
    <div class="content stack"><slot /></div>
  </dialog>
</template>
<style scoped>
dialog {
  padding: 0;
  border: 1px solid var(--line);
  border-radius: 17px;
  max-width: calc(100% - 28px);
  max-height: 90dvh;
  width: 485px;
  background: white;
  color: var(--ink);
  box-shadow: 0 16px 80px #10253328;
}
dialog.wide {
  width: 760px;
}
dialog::backdrop {
  background: #071b2894;
}
dialog header {
  padding: 15px 22px;
  border-bottom: 1px solid var(--line);
  position: sticky;
  top: 0;
  background: white;
  z-index: 2;
}
.content {
  padding: 23px;
}
@media (max-width: 680px) {
  dialog {
    max-height: 93dvh;
  }
  dialog header {
    padding: 10px 14px;
  }
  .content {
    padding: 16px;
  }
}
</style>
