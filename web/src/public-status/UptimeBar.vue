<script setup lang="ts">
import { computed } from 'vue'

const props = defineProps<{ history: Array<number | null>; label: string; noData: string; generatedAt: number }>()

const DAY_MS = 86_400_000

function level(v: number | null): 'none' | 'ok' | 'warn' | 'crit' {
  if (v === null) return 'none'
  if (v >= 99.5) return 'ok'
  return v >= 95 ? 'warn' : 'crit'
}

// The last entry is today (UTC), the first one is len-1 days earlier.
const days = computed(() =>
  props.history.map((v, i) => {
    const date = new Date(props.generatedAt - (props.history.length - 1 - i) * DAY_MS).toISOString().slice(0, 10)
    return { key: date, level: level(v), text: `${date}: ${v === null ? props.noData : `${v.toFixed(2)}%`}` }
  }),
)
</script>

<template>
  <div v-if="days.length > 0" class="ps-bars">
    <div class="ps-bars__row" aria-hidden="true">
      <span v-for="d in days" :key="d.key" class="ps-bar" :data-level="d.level" :title="d.text" />
    </div>
    <ol class="ps-sr-only" :aria-label="label">
      <li v-for="d in days" :key="d.key">{{ d.text }}</li>
    </ol>
  </div>
</template>
