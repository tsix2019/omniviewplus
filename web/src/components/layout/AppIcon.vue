<script setup lang="ts">
import type { IconName } from './nav'

defineProps<{ name: IconName }>()

const PATHS: Record<IconName, string> = {
  grid: 'M4 4h7v7H4zM13 4h7v7h-7zM4 13h7v7H4zM13 13h7v7h-7z',
  chart: 'M4 19V5M4 19h16M7 15l4-5 3 3 5-7',
  bell: 'M6 16V11a6 6 0 1 1 12 0v5l2 2H4zM10 20h4',
  gear: 'M12 9a3 3 0 1 0 0 6 3 3 0 0 0 0-6zM12 2v3M12 19v3M4.2 4.2l2.1 2.1M17.7 17.7l2.1 2.1M2 12h3M19 12h3M4.2 19.8l2.1-2.1M17.7 6.3l2.1-2.1',
  user: 'M12 12a4 4 0 1 0 0-8 4 4 0 0 0 0 8zM4 21a8 8 0 0 1 16 0',
  info: 'M12 22a10 10 0 1 0 0-20 10 10 0 0 0 0 20zM12 11v6M12 7h.01',
  pulse: 'M3 12h4l3-7 4 14 3-7h4',
  flag: 'M5 21V4M5 4h11l-2 4 2 4H5',
  layout: 'M4 4h16v16H4zM4 10h16M10 10v10',
}
</script>

<template>
  <svg class="icon" viewBox="0 0 24 24" aria-hidden="true" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
    <path :d="PATHS[name]" />
  </svg>
</template>

<style scoped>
.icon {
  width: 20px;
  height: 20px;
  flex: none;
}
</style>
