<script setup lang="ts">
import { useI18n } from 'vue-i18n'

export interface KV {
  k: string
  v: string
}

const model = defineModel<KV[]>({ required: true })
defineProps<{ keyLabel: string; valueLabel: string; addLabel: string }>()
const { t } = useI18n()

function patch(index: number, part: Partial<KV>): void {
  model.value = model.value.map((row, i) => (i === index ? { ...row, ...part } : row))
}
function remove(index: number): void {
  model.value = model.value.filter((_, i) => i !== index)
}
function add(): void {
  model.value = [...model.value, { k: '', v: '' }]
}
</script>

<template>
  <div class="stack">
    <div v-for="(row, i) in model" :key="i" class="row">
      <input class="input" :value="row.k" :aria-label="keyLabel" :placeholder="keyLabel" @input="patch(i, { k: ($event.target as HTMLInputElement).value })" />
      <input class="input" :value="row.v" :aria-label="valueLabel" :placeholder="valueLabel" @input="patch(i, { v: ($event.target as HTMLInputElement).value })" />
      <button
        type="button"
        class="btn btn--ghost btn--sm"
        :aria-label="row.k ? t('p2common.actions.removeNamed', { name: row.k }) : t('p2common.actions.remove')"
        @click="remove(i)"
      >
        {{ t('p2common.actions.remove') }}
      </button>
    </div>
    <button type="button" class="btn btn--sm" @click="add">{{ addLabel }}</button>
  </div>
</template>
