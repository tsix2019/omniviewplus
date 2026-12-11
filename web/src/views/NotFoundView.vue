<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import GlassCard from '@/components/GlassCard.vue'

const { t } = useI18n()
</script>

<template>
  <div class="page">
    <GlassCard :title="t('notFound.title')">
      <p>{{ t('notFound.body') }}</p>
      <RouterLink class="link" :to="{ name: 'overview' }">{{ t('notFound.home') }}</RouterLink>
    </GlassCard>
  </div>
</template>
