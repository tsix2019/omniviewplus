<script setup lang="ts">
import type { Tone } from './tone'

defineProps<{ tone: Tone }>()
</script>

<template>
  <span class="pill" :class="`pill--${tone}`"><span class="pill__dot" aria-hidden="true" /><slot /></span>
</template>

<style scoped>
.pill {
  --pill-tone: var(--ovp-accent);
  --pill-bg: var(--ovp-accent-soft);
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 1px var(--ovp-space-2);
  border-radius: var(--ovp-radius-pill);
  background: var(--pill-bg);
  color: var(--ovp-text);
  font-size: var(--ovp-text-xs);
  font-weight: var(--ovp-weight-medium);
  white-space: nowrap;
}

.pill__dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: var(--pill-tone);
}

.pill--ok { --pill-tone: var(--ovp-ok); --pill-bg: var(--ovp-ok-soft); }
.pill--warn { --pill-tone: var(--ovp-warn); --pill-bg: var(--ovp-warn-soft); }
.pill--crit { --pill-tone: var(--ovp-crit); --pill-bg: var(--ovp-crit-soft); }
.pill--info { --pill-tone: var(--ovp-info); --pill-bg: var(--ovp-info-soft); }
.pill--muted { --pill-tone: var(--ovp-muted); --pill-bg: var(--ovp-muted-soft); }
</style>
