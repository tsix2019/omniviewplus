<script setup lang="ts">
import { computed } from 'vue'
import { formatPercent } from '@/utils/format'
import { usageTone } from './tone'

const props = withDefaults(defineProps<{ label: string; value: number | null; warnAt?: number; critAt?: number }>(), {
  warnAt: 80,
  critAt: 90,
})

const width = computed(() => Math.min(100, Math.max(0, props.value ?? 0)))
const tone = computed(() => usageTone(props.value, props.warnAt, props.critAt))
const text = computed(() => formatPercent(props.value))
</script>

<template>
  <div class="meter">
    <div class="meter__head">
      <span class="meter__label">{{ label }}</span>
      <span class="meter__value">{{ text }}</span>
    </div>
    <div
      class="meter__track"
      role="meter"
      :aria-label="label"
      aria-valuemin="0"
      aria-valuemax="100"
      :aria-valuenow="value ?? undefined"
      :aria-valuetext="text"
    >
      <div class="meter__fill" :class="`meter__fill--${tone}`" :style="{ width: `${width}%` }" />
    </div>
  </div>
</template>

<style scoped>
.meter {
  display: flex;
  flex-direction: column;
  gap: 4px;
  font-size: var(--ovp-text-xs);
}

.meter__head {
  display: flex;
  justify-content: space-between;
  color: var(--ovp-text-2);
}

.meter__value {
  color: var(--ovp-text);
  font-variant-numeric: tabular-nums;
}

.meter__track {
  height: 6px;
  border-radius: var(--ovp-radius-pill);
  background: var(--ovp-muted-soft);
  overflow: hidden;
}

.meter__fill {
  height: 100%;
  border-radius: inherit;
  background: var(--ovp-ok);
  transition: width var(--ovp-dur) var(--ovp-ease);
}

.meter__fill--warn { background: var(--ovp-warn); }
.meter__fill--crit { background: var(--ovp-crit); }
.meter__fill--muted { background: var(--ovp-muted); }
</style>
