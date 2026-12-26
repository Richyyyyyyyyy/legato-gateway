<script setup lang="ts">
import { useId } from 'vue'
const id = 'wave-' + useId()
</script>

<template>
  <svg class="wave-art" aria-hidden="true" viewBox="0 0 780 500" fill="none" preserveAspectRatio="none">
    <defs>
      <linearGradient :id="id" x1="0" x2="1" y1="0" y2="0">
        <stop stop-color="currentColor" stop-opacity="0.1" />
        <stop offset=".36" stop-color="currentColor" stop-opacity=".84" />
        <stop offset=".74" stop-color="var(--glint)" />
        <stop offset="1" stop-color="currentColor" stop-opacity=".3" />
      </linearGradient>
    </defs>
    <g :stroke="'url(#' + id + ')'" stroke-width="1.3">
      <path
        v-for="i in 58"
        :key="i"
        :d="`M-60 ${154 + i * 4.2} C240 ${100 + i * 8},230 ${460 - i * 3},390 ${212 - i * 2} S615 ${60 + i * 6},840 ${110 + i * 5}`"
      />
    </g>
  </svg>
</template>
<style scoped>
.wave-art {
  width: 100%;
  height: 100%;
  pointer-events: none;
  color: var(--wave);
  display: block;
}
</style>
