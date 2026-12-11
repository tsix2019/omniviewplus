<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import SettingsNav from '@/components/layout/SettingsNav.vue'

const { t } = useI18n()
</script>

<template>
  <div class="page">
    <header class="page__head">
      <h1>{{ t('settings.title') }}</h1>
    </header>
    <SettingsNav />
    <RouterView />
  </div>
</template>
