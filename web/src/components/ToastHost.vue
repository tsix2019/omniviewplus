<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { dismissToast, toasts } from './toast'

const { t } = useI18n()
</script>

<template>
  <div class="toasts" aria-live="polite">
    <div
      v-for="item in toasts"
      :key="item.id"
      class="toast glass glass--strong"
      :class="`toast--${item.kind}`"
      :role="item.kind === 'error' ? 'alert' : 'status'"
    >
      <span class="toast__msg">{{ item.message }}</span>
      <button type="button" class="btn btn--ghost btn--sm" :aria-label="t('common.dismiss')" @click="dismissToast(item.id)">×</button>
    </div>
  </div>
</template>

<style scoped>
.toasts {
  position: fixed;
  z-index: 60;
  right: var(--ovp-space-4);
  bottom: var(--ovp-space-4);
  display: flex;
  flex-direction: column;
  gap: var(--ovp-space-2);
  width: min(380px, calc(100vw - 2 * var(--ovp-space-4)));
}

.toast {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--ovp-space-2);
  padding: var(--ovp-space-3) var(--ovp-space-3) var(--ovp-space-3) var(--ovp-space-4);
  border-radius: var(--ovp-radius-md);
  border-left: 4px solid var(--ovp-info);
  font-size: var(--ovp-text-sm);
}

.toast--success { border-left-color: var(--ovp-ok); }
.toast--error { border-left-color: var(--ovp-crit); }

@media (max-width: 719.98px) {
  .toasts {
    bottom: calc(var(--ovp-tabbar-h) + var(--ovp-space-3) + env(safe-area-inset-bottom));
  }
}
</style>
