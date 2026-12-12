<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Probe } from '@/api/types'
import { confirmAction } from '@/composables/useConfirm'
import { notifyError } from '@/composables/useErrorText'
import { useNow } from '@/composables/useNow'
import { probeStatus, type ProbeStatus } from '@/models/probeWizard'
import { availability, probeSeries } from '@/models/probes'
import { useDeviceStore } from '@/stores/device'
import { formatPercent, formatRelative } from '@/utils/format'
import DataTable from '../DataTable.vue'
import GlassCard from '../GlassCard.vue'
import MetricChart from '../MetricChart.vue'
import StatusPill from '../StatusPill.vue'
import type { Column, SortState } from '../table'
import { probeStatusTone } from '../tone'
import ProbeWizard from '../probes/ProbeWizard.vue'

defineProps<{ canEdit: boolean }>()
const { t, locale } = useI18n()
const store = useDeviceStore()
const now = useNow()
const selected = ref<number | null>(null)
const sort = ref<SortState | null>(null)
const dialogOpen = ref(false)
const editing = ref<Probe | null>(null)

const columns = computed<Column<Probe>[]>(() => [
  { key: 'name', label: t('probes.name'), sortable: true },
  { key: 'kind', label: t('probes.kindLabel'), text: (p) => t(`probeHub.kinds.${p.kind}`) },
  { key: 'target', label: t('probes.target') },
  { key: 'state', label: t('common.status') },
  { key: 'last_checked_at', label: t('probes.lastChecked'), sortable: true, text: (p) => formatRelative(p.last_checked_at, now.value, locale.value) },
  { key: 'actions', label: t('common.actions') },
])

const history = computed(() => (selected.value === null ? null : (store.probeHistory[selected.value] ?? null)))
const charts = computed(() => (history.value ? probeSeries(history.value, { latency: t('probes.latency'), success: t('probes.success') }) : null))
const selectedProbe = computed(() => store.probes.find((p) => p.id === selected.value) ?? null)

async function showHistory(p: Probe): Promise<void> {
  selected.value = selected.value === p.id ? null : p.id
  if (selected.value !== null) await store.loadProbeHistory(p.id).catch(notifyError)
}

watch(
  () => store.range,
  () => {
    if (selected.value !== null) void store.loadProbeHistory(selected.value).catch(notifyError)
  },
)

// The device's own capabilities say why its agent does not run a probe.
function statusOf(p: Probe): ProbeStatus {
  return probeStatus(p, store.detail?.device.capabilities ?? null)
}

// The wizard edits every kind and keeps its params (D30); the list is the
// device store's, so it is reloaded after a save.
function reload(): void {
  void store.loadProbes().catch(notifyError)
}

function add(): void {
  editing.value = null
  dialogOpen.value = true
}

function edit(p: Probe): void {
  editing.value = p
  dialogOpen.value = true
}

async function remove(p: Probe): Promise<void> {
  const ok = await confirmAction({ title: t('probes.delete'), message: t('probes.deleteConfirm', { name: p.name }), confirmLabel: t('common.delete'), danger: true })
  if (!ok) return
  try {
    await store.deleteProbe(p.id)
    if (selected.value === p.id) selected.value = null
  } catch (e) {
    notifyError(e)
  }
}
</script>

<template>
  <GlassCard :title="t('probes.title')">
    <template v-if="canEdit" #actions>
      <button type="button" class="btn btn--sm" @click="add">{{ t('probes.add') }}</button>
    </template>
    <DataTable v-model:sort="sort" :columns="columns" :rows="store.probes" :row-key="(p: Probe) => p.id" :caption="t('probes.title')" :empty-text="t('probes.empty')">
      <template #cell-target="{ row }"><span class="mono">{{ row.target }}</span></template>
      <template #cell-state="{ row }">
        <StatusPill :tone="probeStatusTone(statusOf(row))">{{ t(`probeHub.status.${statusOf(row)}`) }}</StatusPill>
      </template>
      <template #cell-actions="{ row }">
        <div class="row">
          <button type="button" class="btn btn--sm btn--ghost" :aria-pressed="selected === row.id" @click="showHistory(row)">{{ t('probes.history') }}</button>
          <template v-if="canEdit">
            <button type="button" class="btn btn--sm btn--ghost" @click="edit(row)">{{ t('common.edit') }}</button>
            <button type="button" class="btn btn--sm btn--ghost" @click="remove(row)">{{ t('common.delete') }}</button>
          </template>
        </div>
      </template>
    </DataTable>
    <div v-if="selectedProbe && charts" class="stack">
      <p class="muted">{{ t('probes.availability', { name: selectedProbe.name, value: formatPercent(history ? availability(history) : null) }) }}</p>
      <div class="grid grid--charts">
        <MetricChart :title="t('probes.latency')" :series="charts.latency" unit="ms" />
        <MetricChart :title="t('probes.success')" :series="charts.success" unit="percent" :y-max="100" />
      </div>
    </div>
    <ProbeWizard v-model:open="dialogOpen" :probe="editing" :device="store.id" @saved="reload" />
  </GlassCard>
</template>
