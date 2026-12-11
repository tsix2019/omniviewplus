<script setup lang="ts">
import type { Tone } from './tone'

withDefaults(
  defineProps<{ label: string; value: string; tone?: Tone; hint?: string; toggle?: boolean; pressed?: boolean }>(),
  { tone: 'accent', hint: '', toggle: false, pressed: false },
)
defineEmits<{ click: [] }>()
</script>

<template>
  <button
    v-if="toggle"
    type="button"
    class="tile glass tile--toggle"
    :class="[`tile--${tone}`, { 'tile--pressed': pressed }]"
    :aria-pressed="pressed"
    @click="$emit('click')"
  >
    <span class="tile__label">{{ label }}</span>
    <span class="tile__value">{{ value }}</span>
    <span v-if="hint" class="tile__hint">{{ hint }}</span>
  </button>
  <div v-else class="tile glass" :class="`tile--${tone}`">
    <span class="tile__label">{{ label }}</span>
    <span class="tile__value">{{ value }}</span>
    <span v-if="hint" class="tile__hint">{{ hint }}</span>
  </div>
</template>

<style scoped>
.tile {
  --tile-tone: var(--ovp-accent);
  position: relative;
  display: flex;
  flex-direction: column;
  gap: var(--ovp-space-1);
  min-width: 0;
  padding: var(--ovp-space-4) var(--ovp-space-4) var(--ovp-space-4) var(--ovp-space-5);
  border-radius: var(--ovp-radius-md);
  text-align: start;
  color: var(--ovp-text);
  font: inherit;
}

.tile::before {
  content: '';
  position: absolute;
  inset: var(--ovp-space-3) auto var(--ovp-space-3) var(--ovp-space-2);
  width: 3px;
  border-radius: var(--ovp-radius-pill);
  background: var(--tile-tone);
}

.tile--ok { --tile-tone: var(--ovp-ok); }
.tile--warn { --tile-tone: var(--ovp-warn); }
.tile--crit { --tile-tone: var(--ovp-crit); }
.tile--info { --tile-tone: var(--ovp-info); }
.tile--muted { --tile-tone: var(--ovp-muted); }

.tile--toggle {
  cursor: pointer;
}

.tile--pressed {
  border-color: var(--tile-tone);
  box-shadow: inset 0 0 0 1px var(--tile-tone), var(--ovp-shadow-1);
}

.tile__label {
  font-size: var(--ovp-text-xs);
  color: var(--ovp-text-2);
  text-transform: uppercase;
  letter-spacing: 0.04em;
}

.tile__value {
  font-size: var(--ovp-text-xl);
  font-weight: var(--ovp-weight-bold);
  font-variant-numeric: tabular-nums;
  overflow-wrap: anywhere;
}

.tile__hint {
  font-size: var(--ovp-text-xs);
  color: var(--ovp-text-3);
}
</style>
