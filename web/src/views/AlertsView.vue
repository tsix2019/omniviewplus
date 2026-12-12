<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Alert } from '@/api/types'
import DataTable from '@/components/DataTable.vue'
import GlassCard from '@/components/GlassCard.vue'
import SegmentedControl from '@/components/SegmentedControl.vue'
import StatusPill from '@/components/StatusPill.vue'
import type { Column, SortState } from '@/components/table'
import { pushToast } from '@/components/toast'
import { severityTone } from '@/components/tone'
import { notifyError } from '@/composables/useErrorText'
import { useNow } from '@/composables/useNow'
import { alertDetail } from '@/models/alertText'
import { useAlertsStore } from '@/stores/alerts'
import { useAuthStore } from '@/stores/auth'
import { formatDateTime, formatDuration, formatRelative } from '@/utils/format'

const { t, locale } = useI18n()
const store = useAlertsStore()
const auth = useAuthStore()
const now = useNow(10_000)
const tab = ref<'firing' | 'history'>('firing')
const busy = ref(false)
const sort = ref<SortState | null>(null)

onMounted(() => {
  store.startLive()
  store.loadFiring().catch(notifyError)
})
onBeforeUnmount(() => store.stopLive())
watch(tab, (v) => {
  if (v === 'history' && !store.historyLoaded) store.loadHistory().catch(notifyError)
})

const tabs = computed(() => [
  { value: 'firing' as const, label: t('alerts.tabFiring', { n: store.firingCount }) },
  { value: 'history' as const, label: t('alerts.tabHistory') },
])

// The panel's own text from the alert's facts, in the reader's language
// (D38), phrased once per firing alert and looked up by id in the table.
const details = computed(() => new Map(store.firing.map((a) => [a.id, alertDetail(a, t, locale.value)])))
const duration = (a: Alert) => formatDuration(((a.resolved_at ?? now.value) - a.fired_at) / 1000)

const firingColumns = computed<Column<Alert>[]>(() => [
  { key: 'severity', label: t('common.severity'), sortable: true, sortValue: (a) => ({ critical: 0, warning: 1, info: 2 })[a.severity] },
  { key: 'title', label: t('alerts.title') },
  { key: 'device', label: t('alerts.device'), sortable: true, sortValue: (a) => a.device_name },
  { key: 'fired_at', label: t('alerts.firedAt'), sortable: true, text: (a) => formatRelative(a.fired_at, now.value, locale.value) },
  { key: 'duration', label: t('alerts.duration'), text: duration },
  { key: 'ack', label: t('alerts.ack') },
])

const historyColumns = computed<Column<Alert>[]>(() => [
  { key: 'severity', label: t('common.severity') },
  { key: 'title', label: t('alerts.title') },
  { key: 'device', label: t('alerts.device') },
  { key: 'fired_at', label: t('alerts.firedAt'), text: (a) => formatDateTime(a.fired_at, locale.value) },
  { key: 'resolved_at', label: t('alerts.resolvedAt'), text: (a) => (a.resolved_at === null ? t('alerts.firing') : formatDateTime(a.resolved_at, locale.value)) },
  { key: 'duration', label: t('alerts.duration'), text: duration },
  { key: 'acked_by', label: t('alerts.ackedBy') },
])

async function ack(a: Alert): Promise<void> {
  try {
    await store.ack(a.id)
    pushToast({ kind: 'success', message: t('alerts.acked') })
  } catch (e) {
    notifyError(e)
  }
}

async function more(): Promise<void> {
  busy.value = true
  try {
    await store.loadHistory(true)
  } catch (e) {
    notifyError(e)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="page">
    <header class="page__head">
      <h1>{{ t('alerts.pageTitle') }}</h1>
      <SegmentedControl v-model="tab" :options="tabs" :label="t('alerts.pageTitle')" />
    </header>

    <GlassCard :padded="false">
      <DataTable
        v-if="tab === 'firing'"
        v-model:sort="sort"
        :columns="firingColumns"
        :rows="store.firing"
        :row-key="(a: Alert) => a.id"
        :caption="t('alerts.tabFiring', { n: store.firingCount })"
        :empty-text="t('alerts.noneFiring')"
      >
        <template #cell-severity="{ row }"><StatusPill :tone="severityTone(row.severity)">{{ t(`severity.${row.severity}`) }}</StatusPill> <StatusPill v-if="row.escalated_at" tone="warn">{{ t('escalation.escalatedBadge') }}</StatusPill></template>
        <template #cell-title="{ row }">
          <div class="alert__title">{{ row.title }}</div>
          <div v-if="details.get(row.id)" class="muted alert__detail">{{ details.get(row.id) }}</div>
        </template>
        <template #cell-device="{ row }">
          <RouterLink v-if="row.device_id > 0" class="link" :to="{ name: 'device', params: { id: row.device_id } }">{{ row.device_name || `#${row.device_id}` }}</RouterLink>
          <span v-else class="muted">{{ t('alerts.hub') }}</span>
        </template>
        <template #cell-ack="{ row }">
          <span v-if="row.acked_by" class="muted">{{ t('alerts.ackedByName', { name: row.acked_by }) }}</span>
          <button v-else-if="auth.atLeast('operator')" type="button" class="btn btn--sm" @click="ack(row)">{{ t('alerts.ackButton') }}</button>
        </template>
      </DataTable>
      <template v-else>
        <DataTable :columns="historyColumns" :rows="store.history" :row-key="(a: Alert) => a.id" :caption="t('alerts.tabHistory')" :empty-text="t('alerts.noneHistory')">
          <template #cell-severity="{ row }"><StatusPill :tone="severityTone(row.severity)">{{ t(`severity.${row.severity}`) }}</StatusPill> <StatusPill v-if="row.escalated_at" tone="warn">{{ t('escalation.escalatedBadge') }}</StatusPill></template>
          <template #cell-title="{ row }"><span class="alert__title">{{ row.title }}</span></template>
          <template #cell-device="{ row }">
            <RouterLink v-if="row.device_id > 0" class="link" :to="{ name: 'device', params: { id: row.device_id } }">{{ row.device_name || `#${row.device_id}` }}</RouterLink>
            <span v-else class="muted">{{ t('alerts.hub') }}</span>
          </template>
        </DataTable>
        <div v-if="store.historyCursor" class="alerts__more">
          <button type="button" class="btn" :disabled="busy" @click="more">{{ t('common.loadMore') }}</button>
        </div>
      </template>
    </GlassCard>
  </div>
</template>

<style scoped>
.alert__title {
  white-space: normal;
  min-width: 220px;
}

.alert__detail {
  font-size: var(--ovp-text-xs);
  white-space: normal;
}

.alerts__more {
  display: flex;
  justify-content: center;
  padding: var(--ovp-space-4);
}
</style>
