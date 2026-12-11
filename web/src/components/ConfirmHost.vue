<script setup lang="ts">
import { computed, onBeforeUnmount } from 'vue'
import { useI18n } from 'vue-i18n'
import { confirmState, settleConfirm } from '@/composables/useConfirm'
import Dialog from './Dialog.vue'

const { t } = useI18n()
const open = computed(() => confirmState.current !== null)

// A pending request must never hang when the host goes away.
onBeforeUnmount(() => settleConfirm(false))
</script>

<template>
  <Dialog :open="open" :title="confirmState.current?.title ?? ''" size="sm" @update:open="(v) => !v && settleConfirm(false)">
    <p>{{ confirmState.current?.message }}</p>
    <template #footer>
      <button type="button" class="btn" data-autofocus @click="settleConfirm(false)">{{ t('common.cancel') }}</button>
      <button
        type="button"
        class="btn"
        :class="confirmState.current?.danger ? 'btn--danger' : 'btn--primary'"
        @click="settleConfirm(true)"
      >
        {{ confirmState.current?.confirmLabel ?? t('common.confirm') }}
      </button>
    </template>
  </Dialog>
</template>
