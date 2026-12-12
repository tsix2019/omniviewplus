<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseChart from '@/components/p2/BaseChart.vue'
import HintBox from '@/components/p2/HintBox.vue'
import { lineChart, type ChartSpec } from '@/models/chartOptions'
import { unitForMetric, type ChartOptions } from '@/models/dashboards'
import { toLineSeries, type MetricsResponse } from '@/models/metricHistory'
import { rangeWindow } from '@/models/metrics'
import { withQuery } from '@/api/query'
import { useOverviewStore } from '@/stores/overview'
import { sharedGet, sharedNow } from './sharedLoad'

const REFRESH_MS = 60_000
const NOTE_HEIGHT = 24

const props = defineProps<{ options: ChartOptions; title: string; height: number }>()
const { t, locale } = useI18n()
const directory = useOverviewStore()

const spec = ref<ChartSpec | null>(null)
const failed = ref(false)
// missing lists the chosen devices that no longer exist: dashboards keep the
// ids of deleted devices.
const missing = ref<number[]>([])
let seq = 0

// load asks for every chosen device in one request: the hub skips ids that
// no longer exist instead of failing the whole widget.
async function load(): Promise<void> {
  const o = props.options
  const mine = ++seq
  if (o.devices.length === 0) {
    spec.value = null
    missing.value = []
    return
  }
  try {
    const { from, to } = rangeWindow(o.range, sharedNow())
    const path = withQuery('/api/v1/metrics', { metric: o.metric, label: o.label, device: o.devices, from, to })
    // Without the device names the lines are named #id; that is no reason to fail.
    const [, res] = await Promise.all([directory.ensureLoaded().catch(() => undefined), sharedGet<MetricsResponse>(path)])
    if (mine !== seq) return
    const order = new Map(o.devices.map((id, i) => [id, i]))
    const sorted = [...res.series].sort((a, b) => (order.get(a.device_id) ?? 0) - (order.get(b.device_id) ?? 0))
    const series = toLineSeries({ ...res, series: sorted }, o.stat, (s) => directory.deviceName(s.device_id))
    const drawn = new Set(res.series.map((s) => s.device_id))
    const known = new Set(directory.devices.map((d) => d.id))
    missing.value = directory.data ? o.devices.filter((id) => !drawn.has(id) && !known.has(id)) : []
    spec.value = lineChart(series, unitForMetric(o.metric), t('p2common.time'), locale.value)
    failed.value = false
  } catch {
    if (mine === seq) failed.value = true
  }
}

watch(() => props.options, () => void load(), { deep: true, immediate: true })
let timer: ReturnType<typeof setInterval> | undefined
onMounted(() => {
  timer = setInterval(() => {
    if (!document.hidden) void load()
  }, REFRESH_MS)
})
onBeforeUnmount(() => clearInterval(timer))
</script>

<template>
  <HintBox v-if="options.devices.length === 0" kind="no_data" :message="t('dashboards.widget.notConfigured')" />
  <HintBox v-else-if="failed" kind="error" />
  <p v-else-if="!spec" class="muted">{{ t('p2common.state.loading') }}</p>
  <template v-else>
    <HintBox v-if="spec.table.rows.length === 0" kind="no_data" />
    <BaseChart
      v-else
      :option="spec.option"
      :table="spec.table"
      :label="title || options.metric"
      :height="Math.max(height - (missing.length > 0 ? NOTE_HEIGHT : 0), 120)"
    />
    <p v-if="missing.length > 0" class="muted dash-note">
      {{ t('dashboards.widget.missingDevices', { ids: missing.map((id) => `#${id}`).join(', ') }) }}
    </p>
  </template>
</template>

<style scoped>
.dash-note { margin: 0; font-size: var(--ovp-text-xs); }
</style>
