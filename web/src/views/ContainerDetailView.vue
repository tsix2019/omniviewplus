<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import LogViewer from '@/components/containers/LogViewer.vue'
import MetricPanel from '@/components/deep/MetricPanel.vue'
import HintBox from '@/components/p2/HintBox.vue'
import RangeSelect from '@/components/RangeSelect.vue'
import StatusPill from '@/components/StatusPill.vue'
import type { Tone } from '@/components/tone'
import { CAP, hasCap, type LatestValue } from '@/models/capabilities'
import { isContainerName } from '@/models/logStream'
import { valueOf } from '@/models/metricHistory'
import type { RangeKey } from '@/models/metrics'
import { apiFetch } from '@/api/client'
import { openStream } from '@/api/sse'
import type { Schemas } from '@/api/types'
import GlassCard from '@/components/GlassCard.vue'
import { useAuthStore } from '@/stores/auth'
import { useSnapshotStore } from '@/stores/snapshots'
import { formatBytes, formatDateTime, formatPercent, formatRate } from '@/utils/format'

const route = useRoute()
const { t, locale } = useI18n()
const snapshots = useSnapshotStore()
const auth = useAuthStore()

const deviceId = computed(() => Number(route.params.id))
// vue-router has already decoded the parameter. A name the hub would refuse
// is not used for any request; links and URLs built from it are encoded again
// (RouterLink params, logStreamUrl, withQuery).
const name = computed(() => String(route.params.name ?? ''))
const validName = computed(() => isContainerName(name.value))
const detail = ref<Schemas['DeviceDetail'] | null>(null)
const failed = ref(false)
const live = ref<LatestValue[]>([])
const range = ref<RangeKey>('1h')
let stop: () => void = () => {}
let seq = 0

function ownLatest(values: LatestValue[]): LatestValue[] {
  return values.filter((v) => v.label === name.value && v.metric.startsWith('container.'))
}

function applyMetrics(event: Schemas['StreamMetrics']): void {
  let next = live.value
  for (const sample of event.samples) {
    if (sample.label !== name.value || !sample.metric.startsWith('container.')) continue
    next = next.filter((v) => v.metric !== sample.metric)
    next.push({ metric: sample.metric, label: sample.label, ts: event.ts, value: sample.value })
  }
  live.value = next
}

// fetchDetail loads the device; an answer for an earlier route is dropped.
async function fetchDetail(id: number, mine: number): Promise<boolean> {
  try {
    const res = await apiFetch<Schemas['DeviceDetail']>('GET', `/api/v1/devices/${id}`)
    if (mine !== seq) return false
    detail.value = res
    live.value = ownLatest(res.latest)
    failed.value = false
    return true
  } catch {
    // A failed refresh keeps what is shown; only a first load shows the error.
    if (mine === seq && detail.value === null) failed.value = true
    return false
  }
}

async function load(): Promise<void> {
  stop()
  stop = () => {}
  const mine = ++seq
  detail.value = null
  failed.value = false
  live.value = []
  if (!validName.value) return
  const id = deviceId.value
  if (!(await fetchDetail(id, mine))) return
  void snapshots.load(id, 'containers')
  stop = openStream(
    [`device:${id}`],
    (event, data) => {
      if (event === 'snapshot') void snapshots.onEvent(id, data)
      if (event === 'metrics') applyMetrics(data as Schemas['StreamMetrics'])
    },
    {
      events: ['snapshot'],
      // While the stream was down or paused, metrics and snapshot events
      // may have been missed: fetch both again (A8-6).
      onPoll: () => {
        void fetchDetail(id, mine)
        void snapshots.load(id, 'containers')
      },
    },
  )
}

watch([deviceId, name], load, { immediate: true })
onBeforeUnmount(() => {
  seq++
  stop()
})

const entry = computed(() => snapshots.get(deviceId.value, 'containers'))
const container = computed(() => entry.value?.data?.containers.find((c) => c.name === name.value) ?? null)
const canLogs = computed(() => auth.atLeast('operator'))
const hasLogs = computed(() => detail.value !== null && hasCap(detail.value.device, CAP.logsContainer))

function m(metric: string): number | undefined {
  return valueOf(live.value, metric, name.value)
}
function stateTone(state: string): Tone {
  if (state === 'running') return 'ok'
  if (state === 'restarting' || state === 'paused') return 'warn'
  if (state === 'dead') return 'crit'
  return 'muted'
}
function healthTone(health: string): Tone {
  if (health === 'healthy') return 'ok'
  if (health === 'unhealthy') return 'crit'
  return 'warn'
}
function portText(p: Schemas['ContainerPort']): string {
  return p.public > 0 ? `${p.ip}:${p.public}→${p.private}/${p.proto}` : `${p.private}/${p.proto}`
}
</script>

<template>
  <div class="page">
    <header class="page__head">
      <h1>{{ t('containerLogs.pageTitle', { name }) }}</h1>
      <RouterLink class="link" :to="{ name: 'device', params: { id: deviceId } }">{{ t('containerLogs.backToDevice') }}</RouterLink>
    </header>

    <HintBox v-if="!validName" kind="error" :message="t('containerLogs.invalidName')" />
    <HintBox v-else-if="failed" kind="error" />
    <template v-else-if="detail">
      <GlassCard>
        <h2 class="p2-panel__title">{{ t('containerLogs.info') }}</h2>
        <p v-if="!entry || entry.status === 'loading'" class="muted">{{ t('p2common.state.loading') }}</p>
        <HintBox v-else-if="entry.status === 'error' && !entry.data" kind="error" />
        <p v-else-if="!container" class="muted">{{ t('containerLogs.notFound') }}</p>
        <template v-else>
          <dl class="p2-grid">
            <div><dt class="muted">{{ t('containerLogs.image') }}</dt><dd>{{ container.image }}</dd></div>
            <div>
              <dt class="muted">{{ t('containerLogs.state') }}</dt>
              <dd><StatusPill :tone="stateTone(container.state)">{{ container.state }}</StatusPill></dd>
            </div>
            <div>
              <dt class="muted">{{ t('containerLogs.health') }}</dt>
              <dd>
                <StatusPill v-if="container.health !== ''" :tone="healthTone(container.health)">{{ container.health }}</StatusPill>
                <span v-else>—</span>
              </dd>
            </div>
            <div><dt class="muted">{{ t('containerLogs.created') }}</dt><dd>{{ formatDateTime(container.created_at, locale) }}</dd></div>
            <div><dt class="muted">{{ t('containerLogs.restarts') }}</dt><dd>{{ container.restarts }}</dd></div>
            <div><dt class="muted">{{ t('containerLogs.ports') }}</dt><dd>{{ container.ports.map(portText).join(', ') || '—' }}</dd></div>
            <div><dt class="muted">{{ t('containerLogs.id') }}</dt><dd class="p2-break">{{ container.id }}</dd></div>
          </dl>
          <div class="p2-grid">
            <div class="p2-tile" data-live="cpu">
              <span class="p2-tile__label">{{ t('containerLogs.cpu') }}</span>
              <span class="p2-tile__value">{{ formatPercent(m('container.cpu')) }}</span>
            </div>
            <div class="p2-tile" data-live="mem">
              <span class="p2-tile__label">{{ t('containerLogs.memory') }}</span>
              <span class="p2-tile__value">{{ formatBytes(m('container.mem')) }} / {{ formatBytes(m('container.mem_limit')) }}</span>
            </div>
            <div class="p2-tile" data-live="rx">
              <span class="p2-tile__label">{{ t('containerLogs.rx') }}</span>
              <span class="p2-tile__value">{{ formatRate(m('container.rx_bps')) }}</span>
            </div>
            <div class="p2-tile" data-live="tx">
              <span class="p2-tile__label">{{ t('containerLogs.tx') }}</span>
              <span class="p2-tile__value">{{ formatRate(m('container.tx_bps')) }}</span>
            </div>
          </div>
        </template>
      </GlassCard>

      <GlassCard>
        <div class="page__head">
          <h2 class="p2-panel__title">{{ t('containerLogs.history') }}</h2>
          <RangeSelect v-model="range" />
        </div>
        <div class="p2-form">
          <MetricPanel :device-id="deviceId" metric="container.cpu" unit="percent" :title="t('containerLogs.cpu')" :range="range" :label="name" />
          <MetricPanel :device-id="deviceId" metric="container.mem" unit="bytes" :title="t('containerLogs.memory')" :range="range" :label="name" />
          <MetricPanel :device-id="deviceId" metric="container.rx_bps" unit="bps" :title="t('containerLogs.rx')" :range="range" :label="name" />
          <MetricPanel :device-id="deviceId" metric="container.tx_bps" unit="bps" :title="t('containerLogs.tx')" :range="range" :label="name" />
        </div>
      </GlassCard>

      <GlassCard>
        <h2 class="p2-panel__title">{{ t('containerLogs.title') }}</h2>
        <HintBox v-if="!canLogs" kind="forbidden" :message="t('containerLogs.needsOperator')" />
        <HintBox v-else-if="!hasLogs" kind="unsupported" :message="t('containerLogs.fail.capability_missing')" />
        <LogViewer v-else :device-id="deviceId" :name="name" />
      </GlassCard>
    </template>
    <p v-else class="muted">{{ t('p2common.state.loading') }}</p>
  </div>
</template>

<style scoped>
.p2-break {
  word-break: break-all;
}
</style>
