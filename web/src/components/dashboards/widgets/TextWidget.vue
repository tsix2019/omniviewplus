<script setup lang="ts">
import type { TextOptions } from '@/models/dashboards'

defineProps<{ options: TextOptions; title: string; height: number }>()
</script>

<template>
  <!-- Plain text only: interpolation escapes HTML, never use v-html here, and
       nothing is turned into links or markup. pre-wrap keeps the line breaks. -->
  <p class="dash-text" :style="{ maxHeight: `${height}px` }">{{ options.text }}</p>
</template>

<style scoped>
.dash-text { margin: 0; white-space: pre-wrap; overflow-wrap: anywhere; overflow: auto; }
</style>
