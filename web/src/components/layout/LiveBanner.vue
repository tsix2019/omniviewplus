<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { streamStatus } from '@/api/sse'

const { t } = useI18n()
</script>

<template>
  <p v-if="streamStatus.disconnected" class="notice notice--warn live" role="status">{{ t('live.disconnected') }}</p>
</template>

<style scoped>
.live {
  margin: var(--ovp-space-3) var(--ovp-space-5) 0;
}
</style>
