<script setup lang="ts" generic="T extends string">
import { nextTick, useTemplateRef } from 'vue'

const props = defineProps<{ modelValue: T; options: ReadonlyArray<{ value: T; label: string }>; label: string }>()
const emit = defineEmits<{ 'update:modelValue': [value: T] }>()
const items = useTemplateRef<HTMLButtonElement[]>('items')

function select(i: number): void {
  const option = props.options[i]
  if (!option) return
  emit('update:modelValue', option.value)
  void nextTick(() => items.value?.[i]?.focus())
}

function onKey(e: KeyboardEvent, i: number): void {
  const n = props.options.length
  const next: Record<string, number> = { ArrowRight: (i + 1) % n, ArrowDown: (i + 1) % n, ArrowLeft: (i - 1 + n) % n, ArrowUp: (i - 1 + n) % n, Home: 0, End: n - 1 }
  const target = next[e.key]
  if (target === undefined) return
  e.preventDefault()
  select(target)
}
</script>

<template>
  <div class="seg" role="radiogroup" :aria-label="label">
    <button
      v-for="(o, i) in options"
      :key="o.value"
      ref="items"
      type="button"
      role="radio"
      class="seg__item"
      :aria-checked="o.value === modelValue"
      :tabindex="o.value === modelValue ? 0 : -1"
      @click="select(i)"
      @keydown="onKey($event, i)"
    >
      {{ o.label }}
    </button>
  </div>
</template>

<style scoped>
.seg {
  display: inline-flex;
  flex-wrap: wrap;
  gap: 2px;
  padding: 3px;
  border: 1px solid var(--ovp-border);
  border-radius: var(--ovp-radius-md);
  background: var(--ovp-surface);
}

.seg__item {
  min-height: 30px;
  padding: 0 var(--ovp-space-3);
  border: 0;
  border-radius: var(--ovp-radius-sm);
  background: transparent;
  color: var(--ovp-text-2);
  font: inherit;
  font-size: var(--ovp-text-sm);
  cursor: pointer;
}

.seg__item[aria-checked='true'] {
  background: var(--ovp-accent);
  color: var(--ovp-accent-contrast);
}
</style>
