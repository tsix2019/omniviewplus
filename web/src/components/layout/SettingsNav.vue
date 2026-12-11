<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAuthStore } from '@/stores/auth'
import { SETTINGS_NAV, visibleNav } from './nav'

const { t } = useI18n()
const auth = useAuthStore()
const items = computed(() => visibleNav(SETTINGS_NAV, auth.role))
</script>

<template>
  <nav class="snav" :aria-label="t('settings.title')">
    <RouterLink v-for="item in items" :key="item.name" class="snav__item" :to="{ name: item.name }">{{ t(item.labelKey) }}</RouterLink>
  </nav>
</template>

<style scoped>
.snav {
  display: flex;
  gap: var(--ovp-space-1);
  overflow-x: auto;
  padding: 3px;
  border: 1px solid var(--ovp-border);
  border-radius: var(--ovp-radius-md);
  background: var(--ovp-surface);
}

.snav__item {
  flex: none;
  padding: var(--ovp-space-2) var(--ovp-space-3);
  border-radius: var(--ovp-radius-sm);
  color: var(--ovp-text-2);
  font-size: var(--ovp-text-sm);
  text-decoration: none;
  white-space: nowrap;
}

.snav__item.router-link-active {
  background: var(--ovp-accent);
  color: var(--ovp-accent-contrast);
}
</style>
