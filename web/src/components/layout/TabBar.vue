<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAlertsStore } from '@/stores/alerts'
import { useAuthStore } from '@/stores/auth'
import AppIcon from './AppIcon.vue'
import { TAB_NAV, visibleNav } from './nav'

const { t } = useI18n()
const auth = useAuthStore()
const alerts = useAlertsStore()
const items = computed(() => visibleNav(TAB_NAV, auth.role))
</script>

<template>
  <nav class="tabbar glass glass--strong" :aria-label="t('nav.main')">
    <RouterLink v-for="item in items" :key="item.name" class="tabbar__item" :to="{ name: item.name }">
      <span class="tabbar__icon">
        <AppIcon :name="item.icon" />
        <span v-if="item.name === 'alerts' && alerts.firingCount > 0" class="tabbar__badge">{{ alerts.firingCount }}</span>
      </span>
      <span class="tabbar__label">{{ t(item.labelKey) }}</span>
    </RouterLink>
  </nav>
</template>

<style scoped>
.tabbar {
  position: fixed;
  z-index: 40;
  right: 0;
  bottom: 0;
  left: 0;
  display: none;
  justify-content: space-around;
  height: calc(var(--ovp-tabbar-h) + env(safe-area-inset-bottom));
  padding-bottom: env(safe-area-inset-bottom);
  border-radius: var(--ovp-radius-lg) var(--ovp-radius-lg) 0 0;
}

.tabbar__item {
  display: flex;
  flex: 1;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 2px;
  color: var(--ovp-text-2);
  font-size: var(--ovp-text-xs);
  text-decoration: none;
}

.tabbar__item.router-link-active {
  color: var(--ovp-accent);
}

.tabbar__icon {
  position: relative;
}

.tabbar__badge {
  position: absolute;
  top: -6px;
  right: -12px;
  min-width: 18px;
  padding: 0 4px;
  border-radius: var(--ovp-radius-pill);
  background: var(--ovp-crit);
  color: #fff;
  font-size: 10px;
  text-align: center;
}

@media (max-width: 719.98px) {
  .tabbar {
    display: flex;
  }
}
</style>
