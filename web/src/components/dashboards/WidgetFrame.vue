<script setup lang="ts">
import { useI18n } from 'vue-i18n'

defineProps<{ title: string; typeLabel: string; editing: boolean }>()
const emit = defineEmits<{ configure: []; remove: [] }>()
const { t } = useI18n()
</script>

<template>
  <article class="dash-frame glass" :class="{ 'dash-frame--editing': editing }" :aria-label="title || typeLabel">
    <header v-if="title !== '' || editing" class="dash-frame__head">
      <h3 class="p2-panel__title">{{ title || typeLabel }}</h3>
      <span v-if="editing" class="row">
        <button type="button" class="btn btn--ghost btn--sm" data-action="configure" @click="emit('configure')">{{ t('dashboards.editor.configure') }}</button>
        <button type="button" class="btn btn--ghost btn--sm" data-action="remove-widget" @click="emit('remove')">{{ t('dashboards.editor.removeWidget') }}</button>
      </span>
    </header>
    <div class="dash-frame__body"><slot /></div>
  </article>
</template>

<style scoped>
.dash-frame {
  display: flex;
  flex-direction: column;
  height: 100%;
  box-sizing: border-box;
  padding: var(--ovp-space-3);
  border-radius: var(--ovp-radius-md);
  overflow: hidden;
}
.dash-frame--editing { cursor: move; outline: 1px dashed var(--ovp-accent); }
/* A fixed height: the editor subtracts header and padding from the cell height. */
.dash-frame__head { flex: none; box-sizing: border-box; height: 32px; margin-bottom: var(--ovp-space-2); display: flex; align-items: center; justify-content: space-between; gap: var(--ovp-space-2); }
.dash-frame__head .p2-panel__title { margin: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.dash-frame__head .btn { cursor: pointer; }
.dash-frame__body { flex: 1; min-height: 0; overflow: auto; }
</style>
