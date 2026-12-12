<script setup lang="ts">
import { useI18n } from 'vue-i18n'

defineProps<{ kind: 'needs_upgrade' | 'unsupported' | 'no_data' | 'forbidden' | 'error'; message?: string }>()
const { t } = useI18n()
</script>

<template>
  <p class="p2-hint" :data-kind="kind" role="status">{{ message ?? t(`p2common.hint.${kind}`) }}</p>
</template>
