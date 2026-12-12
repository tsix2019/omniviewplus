<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import type { DeviceStatus, DeviceSummary } from '@/api/types'
import AttentionBadge from '@/components/attention/AttentionBadge.vue'
import DataTable from '@/components/DataTable.vue'
import GlassCard from '@/components/GlassCard.vue'
import DeviceCard from '@/components/overview/DeviceCard.vue'
import SegmentedControl from '@/components/SegmentedControl.vue'
import StatTile from '@/components/StatTile.vue'
import StatusPill from '@/components/StatusPill.vue'
import type { Column, SortState } from '@/components/table'
import { statusTone } from '@/components/tone'
import { errorText, notifyError } from '@/composables/useErrorText'
import { useNow } from '@/composables/useNow'
import { SORT_KEYS, type SortKey, type StatusFilter } from '@/models/overview'
import { useAuthStore } from '@/stores/auth'
import { useOverviewStore } from '@/stores/overview'
import { formatDuration, formatPercent, formatRate, formatRelative } from '@/utils/format'

const { t, locale } = useI18n()
const store = useOverviewStore()
const auth = useAuthStore()
const router = useRouter()
const now = useNow()

// Until the first answer the page shows a loading line or the error with a
// retry; a failure after that (data on screen) is a toast.
function load(): void {
  store.load().catch((e: unknown) => {
    if (store.data) notifyError(e)
  })
}

onMounted(() => {
  load()
  store.startLive()
})
onBeforeUnmount(() => store.stopLive())

const summary = computed(() => store.data?.summary)
const statusOptions = computed(() =>
  (['all', 'online', 'offline', 'never'] as const).map((s) => ({ value: s, label: t(s === 'all' ? 'common.all' : `status.${s}`) })),
)
const viewOptions = computed(() => [
  { value: 'cards' as const, label: t('overview.viewCards') },
  { value: 'table' as const, label: t('overview.viewTable') },
])

function toggleStatus(s: DeviceStatus): void {
  store.filter.status = store.filter.status === s ? 'all' : s
}

const sortKey = computed<SortKey>({
  get: () => store.sort.key,
  set: (key) => {
    store.sort = { key, dir: store.sort.dir }
  },
})

function flipDir(): void {
  store.sort = { key: store.sort.key, dir: store.sort.dir === 'asc' ? 'desc' : 'asc' }
}

const tableSort = computed<SortState>(() => store.sort)
function onTableSort(s: SortState): void {
  if ((SORT_KEYS as readonly string[]).includes(s.key)) store.sort = { key: s.key as SortKey, dir: s.dir }
}

const columns = computed<Column<DeviceSummary>[]>(() => [
  { key: 'name', label: t('overview.col.name'), sortable: true },
  { key: 'status', label: t('overview.col.status'), sortable: true },
  { key: 'cpu', label: t('metrics.cpu'), sortable: true, align: 'end', text: (d) => formatPercent(d.cpu) },
  { key: 'mem', label: t('metrics.memory'), sortable: true, align: 'end', text: (d) => formatPercent(d.mem) },
  { key: 'disk_max', label: t('metrics.disk'), sortable: true, align: 'end', text: (d) => formatPercent(d.disk_max) },
  { key: 'rx_bps', label: t('metrics.netRx'), sortable: true, align: 'end', text: (d) => formatRate(d.rx_bps) },
  { key: 'tx_bps', label: t('metrics.netTx'), sortable: true, align: 'end', text: (d) => formatRate(d.tx_bps) },
  { key: 'uptime', label: t('metrics.uptime'), sortable: true, align: 'end', text: (d) => formatDuration(d.uptime) },
  { key: 'alerts_firing', label: t('overview.col.alerts'), sortable: true, align: 'end' },
  { key: 'last_seen', label: t('overview.col.lastSeen'), sortable: true, text: (d) => formatRelative(d.last_seen, now.value, locale.value) },
])

const filtered = computed(() => store.filter.query !== '' || store.filter.group !== '' || store.filter.status !== 'all')
</script>

<template>
  <div class="page">
    <header class="page__head">
      <div class="page__title">
        <h1>{{ t('overview.title') }}</h1>
        <p v-if="summary" class="muted">{{ t('overview.subtitle', { n: summary.total }) }}</p>
      </div>
      <div class="page__actions">
        <input
          v-model="store.filter.query"
          class="input overview__search"
          type="search"
          :placeholder="t('overview.searchPlaceholder')"
          :aria-label="t('overview.search')"
        />
        <SegmentedControl v-model="store.view" :options="viewOptions" :label="t('overview.view')" />
      </div>
    </header>

    <GlassCard v-if="!store.data && store.loadError !== null && !store.loading">
      <p class="notice notice--crit" role="alert">{{ errorText(store.loadError) }}</p>
      <div><button type="button" class="btn" @click="load">{{ t('common.retry') }}</button></div>
    </GlassCard>
    <p v-else-if="!store.data" class="muted" role="status">{{ t('common.loading') }}</p>

    <template v-if="store.data">
      <AttentionBadge />
      <section class="grid grid--tiles" :aria-label="t('overview.summary')">
        <StatTile tone="ok" :label="t('status.online')" :value="String(summary?.online ?? 0)" toggle :pressed="store.filter.status === 'online'" @click="toggleStatus('online')" />
        <StatTile tone="crit" :label="t('status.offline')" :value="String(summary?.offline ?? 0)" toggle :pressed="store.filter.status === 'offline'" @click="toggleStatus('offline')" />
        <StatTile tone="muted" :label="t('status.never')" :value="String(summary?.never_connected ?? 0)" toggle :pressed="store.filter.status === 'never'" @click="toggleStatus('never')" />
        <StatTile
          :tone="(summary?.firing_alerts ?? 0) > 0 ? 'crit' : 'ok'"
          :label="t('overview.firingAlerts')"
          :value="String(summary?.firing_alerts ?? 0)"
          toggle
          @click="router.push({ name: 'alerts' })"
        />
        <StatTile :tone="(summary?.failing_probes ?? 0) > 0 ? 'warn' : 'ok'" :label="t('overview.failingProbes')" :value="String(summary?.failing_probes ?? 0)" />
      </section>

      <GlassCard :padded="true" as="section" class="overview__filters">
        <div class="row">
          <label class="row">
            <span class="muted">{{ t('overview.group') }}</span>
            <select v-model="store.filter.group" class="select overview__select">
              <option value="">{{ t('common.all') }}</option>
              <option v-for="g in store.groups" :key="g" :value="g">{{ g }}</option>
            </select>
          </label>
          <SegmentedControl
            :model-value="store.filter.status"
            :options="statusOptions"
            :label="t('overview.status')"
            @update:model-value="(v: StatusFilter) => (store.filter.status = v)"
          />
          <label class="row overview__sort">
            <span class="muted">{{ t('overview.sortBy') }}</span>
            <select v-model="sortKey" class="select overview__select">
              <option v-for="k in SORT_KEYS" :key="k" :value="k">{{ t(`overview.sort.${k}`) }}</option>
            </select>
            <button type="button" class="btn btn--icon" :aria-label="store.sort.dir === 'asc' ? t('common.ascending') : t('common.descending')" @click="flipDir">
              {{ store.sort.dir === 'asc' ? '▲' : '▼' }}
            </button>
          </label>
        </div>
      </GlassCard>

      <GlassCard v-if="store.data && store.devices.length === 0">
        <p>{{ t('overview.empty') }}</p>
        <div v-if="auth.atLeast('operator')">
          <RouterLink class="btn btn--primary" :to="{ name: 'settings-devices', query: { add: '1' } }">{{ t('overview.addDevice') }}</RouterLink>
        </div>
      </GlassCard>
      <GlassCard v-else-if="store.data && store.visible.length === 0">
        <p>{{ t('overview.noMatch') }}</p>
        <div><button v-if="filtered" type="button" class="btn" @click="store.clearFilter()">{{ t('overview.clearFilter') }}</button></div>
      </GlassCard>
      <div v-else-if="store.view === 'cards'" class="grid grid--cards">
        <DeviceCard v-for="d in store.visible" :key="d.id" :device="d" />
      </div>
      <GlassCard v-else :padded="false">
        <DataTable
          :columns="columns"
          :rows="store.visible"
          :row-key="(d: DeviceSummary) => d.id"
          :caption="t('overview.title')"
          :sort="tableSort"
          :local-sort="false"
          @update:sort="onTableSort"
        >
          <template #cell-name="{ row }">
            <RouterLink class="link" :to="{ name: 'device', params: { id: row.id } }">{{ row.name }}</RouterLink>
          </template>
          <template #cell-status="{ row }">
            <StatusPill :tone="statusTone(row.status)">{{ t(`status.${row.status}`) }}</StatusPill>
          </template>
        </DataTable>
      </GlassCard>
    </template>
  </div>
</template>

<style scoped>
.overview__search {
  width: min(320px, 70vw);
}

.overview__select {
  width: auto;
  min-width: 140px;
}

.overview__sort {
  margin-inline-start: auto;
}

.overview__filters {
  padding: var(--ovp-space-3) var(--ovp-space-4);
}
</style>
