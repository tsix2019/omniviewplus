<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAboutStore } from '@/stores/about'
import { useAlertsStore } from '@/stores/alerts'
import { useAuthStore } from '@/stores/auth'
import AppIcon from './AppIcon.vue'
import { MAIN_NAV, visibleNav } from './nav'

const { t } = useI18n()
const auth = useAuthStore()
const alerts = useAlertsStore()
const about = useAboutStore()
const items = computed(() => visibleNav(MAIN_NAV, auth.role))
const showUpdate = computed(() => auth.atLeast('admin') && about.updateAvailable)
</script>

<template>
  <nav class="side glass" :aria-label="t('nav.main')">
    <RouterLink v-for="item in items" :key="item.name" class="side__item" :to="{ name: item.name }">
      <AppIcon :name="item.icon" />
      <span class="side__label">{{ t(item.labelKey) }}</span>
      <span v-if="item.name === 'alerts' && alerts.firingCount > 0" class="side__badge">
        {{ alerts.firingCount }}<span class="sr-only"> {{ t('nav.firingAlerts') }}</span>
      </span>
      <span v-if="item.name === 'about' && showUpdate" class="side__dot"><span class="sr-only">{{ t('nav.updateAvailable') }}</span></span>
    </RouterLink>
  </nav>
</template>

<style scoped>
.side {
  position: sticky;
  top: calc(var(--ovp-topbar-h) + var(--ovp-space-3));
  display: flex;
  flex-direction: column;
  gap: 2px;
  margin: var(--ovp-space-3) 0 var(--ovp-space-3) var(--ovp-space-3);
  padding: var(--ovp-space-2);
  height: max-content;
}

.side__item {
  display: flex;
  align-items: center;
  gap: var(--ovp-space-3);
  padding: var(--ovp-space-2) var(--ovp-space-3);
  border-radius: var(--ovp-radius-md);
  color: var(--ovp-text-2);
  font-size: var(--ovp-text-sm);
  text-decoration: none;
}

.side__item:hover {
  background: var(--ovp-accent-soft);
  color: var(--ovp-text);
}

.side__item.router-link-active {
  background: var(--ovp-accent-soft);
  color: var(--ovp-accent);
  font-weight: var(--ovp-weight-medium);
}

.side__label {
  flex: 1;
}

.side__badge {
  min-width: 20px;
  padding: 0 6px;
  border-radius: var(--ovp-radius-pill);
  background: var(--ovp-crit);
  color: #fff;
  font-size: var(--ovp-text-xs);
  text-align: center;
}

.side__dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: var(--ovp-crit);
}
</style>
