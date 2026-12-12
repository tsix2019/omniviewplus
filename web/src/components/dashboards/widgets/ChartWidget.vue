<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseChart from '@/components/p2/BaseChart.vue'
import HintBox from '@/components/p2/HintBox.vue'
import { lineChart, type ChartSpec } from '@/models/chartOptions'
import { chartRefreshMs, unitForMetric, type ChartOptions } from '@/models/dashboards'
import { toLineSeries, type MetricsResponse } from '@/models/metricHistory'
import { rangeWindow } from '@/models/metrics'
import { fetchAllSeries } from '@/api/metricsPages'
import { withQuery } from '@/api/query'
import { useOverviewStore } from '@/stores/overview'
import { usePolling } from './usePolling'
import { sharedGet, sharedNow } from './sharedLoad'

const NOTE_HEIGHT = 24

const props = defineProps<{ options: ChartOptions; title: string; height: number }>()
const { t, locale } = useI18n()
const directory = useOverviewStore()

const spec = ref<ChartSpec | null>(null)
const failed = ref(false)
// truncated: the chart stopped at MAX_SERIES while the hub had more pages;
// shown is how many series it read.
const truncated = ref(false)
const shown = ref(0)
// missing lists the chosen devices that no longer exist: dashboards keep the
// ids of deleted devices.
const missing = ref<number[]>([])
let seq = 0

// load asks for every chosen device in one query, following its pages: the
// hub skips ids that no longer exist instead of failing the whole widget.
async function load(): Promise<void> {
  const o = props.options
  const mine = ++seq
  if (o.devices.length === 0) {
    spec.value = null
    missing.value = []
    truncated.value = false
    shown.value = 0
    return
  }
  try {
    const { from, to } = rangeWindow(o.range, sharedNow())
    const path = withQuery('/api/v1/metrics', { metric: o.metric, label: o.label, device: o.devices, from, to })
    // Without the device names the lines are named #id; that is no reason to fail.
    const [, paged] = await Promise.all([directory.ensureLoaded().catch(() => undefined), fetchAllSeries(path, sharedGet)])
    if (mine !== seq) return
    if (paged.error !== null) throw paged.error // a chart fails as a whole
    const res: MetricsResponse = paged.resp
    truncated.value = paged.truncated
    shown.value = res.series.length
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

// notes is the number of note lines under the chart.
const notes = computed(() => (missing.value.length > 0 ? 1 : 0) + (truncated.value ? 1 : 0))

// By value: entering or leaving edit mode passes a copy of equal options.
watch(() => JSON.stringify(props.options), () => void load(), { immediate: true })
usePolling(load, { interval: () => chartRefreshMs(props.options.range) })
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
      :height="Math.max(height - notes * NOTE_HEIGHT, 120)"
    />
    <p v-if="truncated" class="muted dash-note" data-notice="truncated">{{ t('board.truncated', { n: shown }) }}</p>
    <p v-if="missing.length > 0" class="muted dash-note">
      {{ t('dashboards.widget.missingDevices', { ids: missing.map((id) => `#${id}`).join(', ') }) }}
    </p>
  </template>
</template>

<style scoped>
.dash-note { margin: 0; font-size: var(--ovp-text-xs); }
</style>
