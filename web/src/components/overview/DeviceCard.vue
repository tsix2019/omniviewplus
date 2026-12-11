<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { DeviceSummary } from '@/api/types'
import { useNow } from '@/composables/useNow'
import { formatDuration, formatRate, formatRelative } from '@/utils/format'
import MeterBar from '../MeterBar.vue'
import StatusPill from '../StatusPill.vue'
import { statusTone } from '../tone'

defineProps<{ device: DeviceSummary }>()
const { t, locale } = useI18n()
const now = useNow()
</script>

<template>
  <article class="dcard glass">
    <header class="dcard__head">
      <RouterLink class="dcard__name link" :to="{ name: 'device', params: { id: device.id } }">{{ device.name }}</RouterLink>
      <StatusPill :tone="statusTone(device.status)">{{ t(`status.${device.status}`) }}</StatusPill>
    </header>
    <p class="dcard__meta muted">
      <span>{{ device.hostname || '—' }}</span>
      <span v-if="device.last_ip"> · {{ device.last_ip }}</span>
      <span v-if="device.group" class="tag dcard__group">{{ device.group }}</span>
    </p>
    <p class="dcard__meta muted">{{ [device.platform || device.os, device.arch].filter((s) => s).join(' · ') || '—' }}</p>
    <div v-if="device.online" class="dcard__meters">
      <MeterBar :label="t('metrics.cpu')" :value="device.cpu" />
      <MeterBar :label="t('metrics.memory')" :value="device.mem" />
      <MeterBar :label="t('metrics.disk')" :value="device.disk_max" />
    </div>
    <p v-else class="dcard__offline">
      {{ device.status === 'never' ? t('overview.neverConnected') : t('overview.lastSeen', { time: formatRelative(device.last_seen, now, locale) }) }}
    </p>
    <footer class="dcard__foot">
      <span v-if="device.online" class="mono" :title="t('metrics.netRx')">↓ {{ formatRate(device.rx_bps) }}</span>
      <span v-if="device.online" class="mono" :title="t('metrics.netTx')">↑ {{ formatRate(device.tx_bps) }}</span>
      <span v-if="device.online" class="muted">{{ t('metrics.uptime') }} {{ formatDuration(device.uptime) }}</span>
      <span class="dcard__badges">
        <StatusPill v-if="device.alerts_firing > 0" tone="crit">{{ t('overview.alertsBadge', { n: device.alerts_firing }) }}</StatusPill>
        <StatusPill v-if="device.probes_failing > 0" tone="warn">{{ t('overview.probesBadge', { n: device.probes_failing }) }}</StatusPill>
      </span>
    </footer>
  </article>
</template>

<style scoped>
.dcard {
  display: flex;
  flex-direction: column;
  gap: var(--ovp-space-2);
  padding: var(--ovp-space-4);
  min-width: 0;
}

.dcard__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--ovp-space-2);
}

.dcard__name {
  font-weight: var(--ovp-weight-bold);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.dcard__meta {
  font-size: var(--ovp-text-xs);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.dcard__group {
  margin-inline-start: var(--ovp-space-2);
}

.dcard__meters {
  display: flex;
  flex-direction: column;
  gap: var(--ovp-space-2);
  margin-top: var(--ovp-space-1);
}

.dcard__offline {
  padding: var(--ovp-space-3) 0;
  color: var(--ovp-text-2);
  font-size: var(--ovp-text-sm);
}

.dcard__foot {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--ovp-space-2) var(--ovp-space-3);
  font-size: var(--ovp-text-xs);
}

.dcard__badges {
  display: inline-flex;
  gap: var(--ovp-space-1);
  margin-inline-start: auto;
}
</style>
