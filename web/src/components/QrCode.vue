<script setup lang="ts">
import { computed } from 'vue'
import { qrMatrix, qrPath } from '@/models/qr'

const props = withDefaults(defineProps<{ text: string; label: string; size?: number }>(), { size: 200 })

const matrix = computed(() => qrMatrix(props.text))
const path = computed(() => qrPath(matrix.value))
</script>

<template>
  <!-- Always dark on light: scanners need the contrast, whatever the theme. -->
  <svg
    class="qr"
    xmlns="http://www.w3.org/2000/svg"
    role="img"
    :aria-label="label"
    :width="size"
    :height="size"
    :viewBox="`0 0 ${matrix.length} ${matrix.length}`"
    shape-rendering="crispEdges"
  >
    <rect :width="matrix.length" :height="matrix.length" fill="#fff" />
    <path :d="path" fill="#000" />
  </svg>
</template>

<style scoped>
.qr {
  display: block;
  max-width: 100%;
  height: auto;
  border-radius: var(--ovp-radius-sm);
}
</style>
