<script setup lang="ts">
import { stateText, states } from './format'
defineProps<{ value: string }>()
</script>
<template>
  <span :class="['tag', 'status', states[value]?.[1]]">{{ stateText(value) }}</span>
</template>
