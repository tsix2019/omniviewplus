<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import HintBox from '@/components/p2/HintBox.vue'
import StatusPill from '@/components/StatusPill.vue'
import ProbeDetailsDialog from '@/components/probes/ProbeDetailsDialog.vue'
import ProbeWizard from '@/components/probes/ProbeWizard.vue'
import { probeStatusTone } from '@/components/tone'
import { apiFetch } from '@/api/client'
import type { Schemas } from '@/api/types'
import { KINDS, probeStatus, type Probe, type ProbeKind, type ProbeStatus } from '@/models/probeWizard'
import { DASH, formatDateTime, formatDuration } from '@/utils/format'
import { pushToast } from '@/components/toast'
import GlassCard from '@/components/GlassCard.vue'
import { notifyError } from '@/composables/useErrorText'
import { useAuthStore } from '@/stores/auth'
import { useOverviewStore } from '@/stores/overview'
import { useProbesStore } from '@/stores/probes'
import { confirmAction } from '@/composables/useConfirm'

// Hub-run probes send no live events, so the list is polled.
const REFRESH_MS = 30_000

const { t, locale } = useI18n()
const auth = useAuthStore()
const store = useProbesStore()
const directory = useOverviewStore()

const runner = ref<'all' | 'hub' | 'agent'>('all')
const kind = ref<ProbeKind | ''>('')
const search = ref('')
const wizardOpen = ref(false)
const editing = ref<Probe | null>(null)
const detailsOpen = ref(false)
const inspected = ref<Probe | null>(null)

const canEdit = computed(() => auth.atLeast('operator'))

const rows = computed(() => {
  const needle = search.value.trim().toLowerCase()
  return store.items
    .filter((p) => runner.value === 'all' || p.runner === runner.value)
    .filter((p) => kind.value === '' || p.kind === kind.value)
    .filter((p) => needle === '' || p.name.toLowerCase().includes(needle) || p.target.toLowerCase().includes(needle))
    .sort((a, b) => a.name.localeCompare(b.name))
})

// For icmp and container the kind alone does not tell an old agent from a
// missing permission, so the capabilities of those devices are fetched, once
// per device; a failed fetch is tried again on the next load and the status
// is guessed meanwhile.
const deviceCaps = ref<Record<number, string[]>>({})
const asking = new Set<number>()

function askCaps(): void {
  const ids = new Set<number>()
  for (const p of store.items) {
    if (p.device_id !== null && !p.agent_supported && (p.kind === 'icmp' || p.kind === 'container')) ids.add(p.device_id)
  }
  for (const id of ids) {
    if (id in deviceCaps.value || asking.has(id)) continue
    asking.add(id)
    apiFetch<Schemas['DeviceDetail']>('GET', `/api/v1/devices/${id}`)
      .then(
        (d) => {
          deviceCaps.value = { ...deviceCaps.value, [id]: d.device.capabilities }
        },
        () => {},
      )
      .finally(() => asking.delete(id))
  }
}
watch(() => store.items, askCaps)

// A manual refresh also forgets what was learned about the devices, so an
// agent upgraded during the visit is noticed.
function refresh(): void {
  deviceCaps.value = {}
  asking.clear()
  void store.loadAll()
}

function statusOf(p: Probe): ProbeStatus {
  return probeStatus(p, p.device_id === null ? null : (deviceCaps.value[p.device_id] ?? null))
}

function valueText(p: Probe): string {
  if (p.last_value === null) return DASH
  if (p.kind === 'tls' || p.kind === 'domain') return t('probeHub.value.daysLeft', { n: Math.floor(p.last_value) })
  if (p.kind === 'icmp') return t('probeHub.value.loss', { n: Math.round(p.last_value) })
  return DASH
}

function openNew(): void {
  editing.value = null
  wizardOpen.value = true
}
function openEdit(p: Probe): void {
  editing.value = p
  wizardOpen.value = true
}
function openDetails(p: Probe): void {
  inspected.value = p
  detailsOpen.value = true
}

async function remove(p: Probe): Promise<void> {
  if (!(await confirmAction({ title: t('p2common.confirmTitle'), message: t('p2common.confirmDelete', { name: p.name }), danger: true }))) return
  try {
    await store.remove(p.id)
    pushToast({ kind: 'success', message: t('probeHub.deleted') })
  } catch (err) {
    notifyError(err)
  }
}

// poll skips a tick while the tab is hidden or a load is still running.
function poll(): void {
  if (document.hidden || store.loading) return
  void store.loadAll()
}

let timer: ReturnType<typeof setInterval> | undefined
onMounted(() => {
  void store.loadAll()
  void directory.ensureLoaded().catch(() => {})
  timer = setInterval(poll, REFRESH_MS)
})
onBeforeUnmount(() => clearInterval(timer))
</script>

<template>
  <div class="page">
    <header class="page__head">
      <h1>{{ t('probeHub.title') }}</h1>
      <div class="row">
        <button type="button" class="btn" data-action="refresh" :disabled="store.loading" @click="refresh()">{{ t('p2common.actions.refresh') }}</button>
        <button v-if="canEdit" type="button" class="btn btn--primary" data-action="new" @click="openNew">{{ t('probeHub.new') }}</button>
      </div>
    </header>

    <div class="row">
      <label class="row">
        <span class="muted">{{ t('probeHub.filter.runner') }}</span>
        <select v-model="runner" class="select" data-filter="runner">
          <option value="all">{{ t('probeHub.filter.all') }}</option>
          <option value="hub">{{ t('probeHub.filter.hub') }}</option>
          <option value="agent">{{ t('probeHub.filter.agent') }}</option>
        </select>
      </label>
      <label class="row">
        <span class="muted">{{ t('probeHub.filter.kind') }}</span>
        <select v-model="kind" class="select" data-filter="kind">
          <option value="">{{ t('probeHub.filter.anyKind') }}</option>
          <option v-for="k in KINDS" :key="k.kind" :value="k.kind">{{ t(`probeHub.kinds.${k.kind}`) }}</option>
        </select>
      </label>
      <input v-model="search" type="search" class="input" data-filter="search" :placeholder="t('probeHub.filter.search')" :aria-label="t('probeHub.filter.search')" />
    </div>

    <GlassCard>
      <!-- A failed poll keeps the rows it already has and says they are stale. -->
      <HintBox v-if="store.failed && store.items.length === 0" kind="error" />
      <template v-else>
        <p v-if="store.failed" class="notice notice--warn" role="status" data-notice="stale">{{ t('probeHub.stale') }}<template v-if="store.loadedAt > 0"> {{ t('probeHub.lastUpdated', { time: formatDateTime(store.loadedAt, locale) }) }}</template></p>
        <p v-if="rows.length === 0" class="muted">{{ store.loading ? t('p2common.state.loading') : t('probeHub.empty') }}</p>
        <div v-else class="p2-table-wrap">
          <table class="p2-table">
            <thead>
              <tr>
                <th scope="col">{{ t('probeHub.col.status') }}</th>
                <th scope="col">{{ t('probeHub.col.name') }}</th>
                <th scope="col">{{ t('probeHub.col.kind') }}</th>
                <th scope="col">{{ t('probeHub.col.runsOn') }}</th>
                <th scope="col">{{ t('probeHub.col.target') }}</th>
                <th scope="col" class="p2-num">{{ t('probeHub.col.interval') }}</th>
                <th scope="col">{{ t('probeHub.col.value') }}</th>
                <th scope="col">{{ t('probeHub.col.checked') }}</th>
                <th scope="col">{{ t('probeHub.col.actions') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="p in rows" :key="p.id">
                <td><StatusPill :tone="probeStatusTone(statusOf(p))">{{ t(`probeHub.status.${statusOf(p)}`) }}</StatusPill></td>
                <th scope="row" data-col="name">{{ p.name }}</th>
                <td>{{ t(`probeHub.kinds.${p.kind}`) }}</td>
                <td>
                  <span v-if="p.runner === 'hub' || p.device_id === null">{{ t('probeHub.hub') }}</span>
                  <RouterLink v-else class="link" :to="{ name: 'device', params: { id: p.device_id } }">{{ directory.deviceName(p.device_id) }}</RouterLink>
                </td>
                <td class="mono">{{ p.target || DASH }}</td>
                <td class="p2-num">{{ formatDuration(p.interval_sec) }}</td>
                <td>{{ valueText(p) }}</td>
                <td>{{ p.last_checked_at > 0 ? formatDateTime(p.last_checked_at, locale) : DASH }}</td>
                <td>
                  <span class="row">
                    <button type="button" class="btn btn--ghost btn--sm" data-action="details" @click="openDetails(p)">{{ t('probeHub.details.action') }}</button>
                    <template v-if="canEdit">
                      <button type="button" class="btn btn--ghost btn--sm" data-action="edit" @click="openEdit(p)">{{ t('p2common.actions.edit') }}</button>
                      <button type="button" class="btn btn--danger btn--sm" data-action="delete" @click="remove(p)">{{ t('p2common.actions.delete') }}</button>
                    </template>
                  </span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </template>
    </GlassCard>

    <ProbeWizard v-if="canEdit" v-model:open="wizardOpen" :probe="editing" @saved="store.loadAll()" />
    <ProbeDetailsDialog v-model:open="detailsOpen" :probe="inspected" />
  </div>
</template>
