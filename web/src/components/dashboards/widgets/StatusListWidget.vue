<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import HintBox from '@/components/p2/HintBox.vue'
import StatusPill from '@/components/StatusPill.vue'
import { probeStatusTone, statusTone, type Tone } from '@/components/tone'
import type { StatusListOptions } from '@/models/dashboards'
import { probeStatus } from '@/models/probeWizard'
import { useOverviewStore } from '@/stores/overview'
import { useProbesStore } from '@/stores/probes'
import { shareLoad } from './sharedLoad'

const REFRESH_MS = 60_000

interface Row {
  key: string
  name: string
  tone: Tone
  text: string
  to: string
}

const props = defineProps<{ options: StatusListOptions; title: string; height: number }>()
const { t } = useI18n()
const directory = useOverviewStore()
const probes = useProbesStore()

const rows = computed<Row[]>(() => {
  const group = props.options.group
  if (props.options.show === 'devices') {
    return directory.devices
      .filter((d) => group === '' || d.group === group)
      .map((d) => ({ key: `d${d.id}`, name: d.name, tone: statusTone(d.status), text: t(`status.${d.status}`), to: `/devices/${d.id}` }))
      .sort((a, b) => a.name.localeCompare(b.name))
  }
  const groupOf = (id: number | null) => (id === null ? '' : (directory.devices.find((d) => d.id === id)?.group ?? ''))
  return probes.items
    .filter((p) => group === '' || (p.device_id !== null && groupOf(p.device_id) === group))
    .map((p) => {
      const s = probeStatus(p)
      return { key: `p${p.id}`, name: p.name, tone: probeStatusTone(s), text: t(`probeHub.status.${s}`), to: '/probes' }
    })
    .sort((a, b) => a.name.localeCompare(b.name))
})

const failed = computed(() =>
  props.options.show === 'devices' ? directory.data === null && directory.loadError !== null : probes.failed && probes.items.length === 0,
)

// Hub probes publish no live events, so the probe list is polled.
function loadProbes(): void {
  if (props.options.show === 'probes') void shareLoad('probes', () => probes.loadAll())
}

// The device statuses come from the overview store's shared live connection,
// which every widget and page using it holds together.
let timer: ReturnType<typeof setInterval> | undefined
onMounted(() => {
  directory.startLive()
  void directory.ensureLoaded().catch(() => undefined)
  timer = setInterval(() => {
    if (!document.hidden) loadProbes()
  }, REFRESH_MS)
})
watch(() => props.options.show, loadProbes, { immediate: true })
onBeforeUnmount(() => {
  clearInterval(timer)
  directory.stopLive()
})
</script>

<template>
  <HintBox v-if="failed" kind="error" />
  <HintBox v-else-if="rows.length === 0" kind="no_data" :message="t('dashboards.widget.noItems')" />
  <ul v-else class="dash-list" :style="{ maxHeight: `${height}px` }">
    <li v-for="row in rows" :key="row.key" class="row">
      <StatusPill :tone="row.tone">{{ row.text }}</StatusPill>
      <RouterLink :to="row.to">{{ row.name }}</RouterLink>
    </li>
  </ul>
</template>

<style scoped>
.dash-list { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: var(--ovp-space-1); overflow: auto; }
</style>
