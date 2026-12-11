<script setup lang="ts">
import { useId } from 'vue'

withDefaults(defineProps<{ title?: string; as?: string; padded?: boolean; strong?: boolean }>(), {
  title: '',
  as: 'section',
  padded: true,
  strong: false,
})

const titleId = useId()
</script>

<template>
  <component
    :is="as"
    class="glass card"
    :class="{ 'glass--strong': strong, 'card--padded': padded }"
    :aria-labelledby="title ? titleId : undefined"
  >
    <header v-if="title || $slots.actions" class="card__head">
      <h2 v-if="title" :id="titleId" class="card__title">{{ title }}</h2>
      <div v-if="$slots.actions" class="card__actions"><slot name="actions" /></div>
    </header>
    <slot />
  </component>
</template>

<style scoped>
.card {
  display: flex;
  flex-direction: column;
  gap: var(--ovp-space-4);
  min-width: 0;
}

.card--padded {
  padding: var(--ovp-space-5);
}

.card__head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: var(--ovp-space-2);
}

.card__title {
  font-size: var(--ovp-text-md);
}

.card__actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--ovp-space-2);
}

@media (max-width: 719.98px) {
  .card--padded {
    padding: var(--ovp-space-4);
  }
}
</style>
