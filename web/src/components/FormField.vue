<script setup lang="ts">
import { computed, useId } from 'vue'

const props = withDefaults(defineProps<{ label: string; hint?: string; error?: string; required?: boolean }>(), {
  hint: '',
  error: '',
  required: false,
})
defineSlots<{ default(props: { id: string; describedby: string | undefined; invalid: boolean }): unknown }>()

const id = useId()
const hintId = `${id}-hint`
const errorId = `${id}-error`
const describedby = computed(() => [props.hint ? hintId : '', props.error ? errorId : ''].filter((s) => s !== '').join(' ') || undefined)
</script>

<template>
  <div class="field">
    <label class="field__label" :for="id">
      {{ label }}<span v-if="required" class="field__req" aria-hidden="true"> *</span>
    </label>
    <slot :id="id" :describedby="describedby" :invalid="error !== ''" />
    <p v-if="hint" :id="hintId" class="field__hint">{{ hint }}</p>
    <p v-if="error" :id="errorId" class="field__error" role="alert">{{ error }}</p>
  </div>
</template>

<style scoped>
.field {
  display: flex;
  flex-direction: column;
  gap: 6px;
  min-width: 0;
}

.field__label {
  font-size: var(--ovp-text-sm);
  font-weight: var(--ovp-weight-medium);
}

.field__req {
  color: var(--ovp-crit);
}

.field__hint {
  font-size: var(--ovp-text-xs);
  color: var(--ovp-text-2);
}

.field__error {
  font-size: var(--ovp-text-xs);
  color: var(--ovp-crit);
}
</style>
