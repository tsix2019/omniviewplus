<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { Alert } from '@/api/types'
import { useNow } from '@/composables/useNow'
import { formatDuration, formatRelative } from '@/utils/format'
import GlassCard from '../GlassCard.vue'
import StatusPill from '../StatusPill.vue'
import { severityTone } from '../tone'

defineProps<{ alerts: Alert[] }>()
const { t, locale } = useI18n()
const now = useNow()
</script>

<template>
  <GlassCard :title="t('device.recentAlerts')">
    <template #actions>
      <RouterLink class="link" :to="{ name: 'alerts' }">{{ t('common.viewAll') }}</RouterLink>
    </template>
    <p v-if="alerts.length === 0" class="muted">{{ t('device.noAlerts') }}</p>
    <ul v-else class="alerts">
      <li v-for="a in alerts" :key="a.id" class="alerts__item">
        <StatusPill :tone="severityTone(a.severity)">{{ t(`severity.${a.severity}`) }}</StatusPill>
        <div class="alerts__body">
          <span class="alerts__title">{{ a.title }}</span>
          <span class="muted alerts__meta">
            {{ formatRelative(a.fired_at, now, locale) }} ·
            {{ a.resolved_at === null ? t('alerts.firing') : t('alerts.resolvedAfter', { duration: formatDuration((a.resolved_at - a.fired_at) / 1000) }) }}
          </span>
        </div>
      </li>
    </ul>
  </GlassCard>
</template>

<style scoped>
.alerts {
  display: flex;
  flex-direction: column;
  gap: var(--ovp-space-3);
  margin: 0;
  padding: 0;
  list-style: none;
}

.alerts__item {
  display: flex;
  align-items: flex-start;
  gap: var(--ovp-space-3);
}

.alerts__body {
  display: flex;
  flex-direction: column;
  min-width: 0;
}

.alerts__title {
  font-size: var(--ovp-text-sm);
  overflow-wrap: anywhere;
}

.alerts__meta {
  font-size: var(--ovp-text-xs);
}
</style>
