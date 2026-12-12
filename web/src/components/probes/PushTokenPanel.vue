<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import CopyField from '@/components/CopyField.vue'

// The token arrives once, in the create response. It lives only in the
// props of this panel, never in a store, and is never logged.
defineProps<{ url: string; token: string }>()
const { t } = useI18n()
</script>

<template>
  <div class="stack">
    <p class="notice notice--warn" role="alert">{{ t('probeHub.push.once') }}</p>
    <div data-field="pushUrl"><CopyField :value="url" :label="t('probeHub.push.url')" /></div>
    <div data-field="pushToken"><CopyField :value="token" :label="t('probeHub.push.token')" /></div>
    <div class="p2-field">
      <span>{{ t('probeHub.push.example') }}</span>
      <code class="mono">curl -fsS "{{ url }}"</code>
    </div>
    <p class="muted">{{ t('probeHub.push.methods') }}</p>
    <p class="muted">{{ t('probeHub.push.downHint') }}</p>
    <p class="muted">{{ t('settings.devices.publicUrlHint') }}</p>
  </div>
</template>
