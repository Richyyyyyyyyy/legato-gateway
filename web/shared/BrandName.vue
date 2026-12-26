<template>
  <span class="brand">
    <svg
      aria-hidden="true"
      viewBox="0 0 32 32"
      fill="none"
      stroke="currentColor"
      stroke-width="4.3"
      stroke-linecap="round"
    >
      <path d="M4 20v-9m8-5v15m8-11v15m8-14v9" />
    </svg>
    Legato
  </span>
</template>
<style scoped>
.brand {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  font-size: 25px;
  line-height: 1;
  font-weight: 800;
  letter-spacing: -1.1px;
}
.brand svg {
  width: 32px;
  height: 32px;
  color: var(--brand, var(--accent));
}
</style>
