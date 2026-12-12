<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseChart from '@/components/p2/BaseChart.vue'
import HintBox from '@/components/p2/HintBox.vue'
import { formatUnit, lineChart, sparkChart } from '@/models/chartOptions'
import { unitForMetric, type StatOptions } from '@/models/dashboards'
import { valueOf, type MetricsResponse } from '@/models/metricHistory'
import { rangeWindow } from '@/models/metrics'
import { withQuery } from '@/api/query'
import { ApiError } from '@/api/client'
import type { Schemas } from '@/api/types'
import { useOverviewStore } from '@/stores/overview'
import { sharedGet, sharedNow } from './sharedLoad'

const REFRESH_MS = 60_000

const props = defineProps<{ options: StatOptions; title: string; height: number }>()
const { t, locale } = useI18n()
const directory = useOverviewStore()

const value = ref<number | undefined>(undefined)
const points = ref<Array<[number, number]>>([])
const failed = ref(false)
// missing: the device was deleted; dashboards keep the ids of deleted devices.
const missing = ref(false)
const loaded = ref(false)
let seq = 0

const unit = computed(() => unitForMetric(props.options.metric))
const spark = computed(() => sparkChart(points.value))
const table = computed(() => lineChart([{ name: props.options.metric, points: points.value }], unit.value, t('p2common.time'), locale.value).table)
// The sparkline gets what the label and the value leave, and is left out
// when that is too little to read.
const sparkHeight = computed(() => Math.min(props.height - 64, 80))
const valueText = computed(() => (value.value === undefined ? '—' : formatUnit(value.value, unit.value)))

async function load(): Promise<void> {
  const o = props.options
  const mine = ++seq
  if (o.device < 1) return
  try {
    const [, detail, history] = await Promise.all([
      directory.ensureLoaded().catch(() => undefined),
      sharedGet<Schemas['DeviceDetail']>(`/api/v1/devices/${o.device}`),
      sharedGet<MetricsResponse>(withQuery(`/api/v1/devices/${o.device}/metrics`, { metric: o.metric, label: o.label, ...rangeWindow('24h', sharedNow()) })),
    ])
    if (mine !== seq) return
    value.value = valueOf(detail.latest, o.metric, o.label)
    points.value = history.series[0]?.points.map((p) => [p.ts, p.avg] as [number, number]) ?? []
    failed.value = false
    missing.value = false
  } catch (err) {
    if (mine !== seq) return
    missing.value = err instanceof ApiError && err.status === 404
    failed.value = !missing.value
  } finally {
    if (mine === seq) loaded.value = true
  }
}

watch(() => props.options, () => void load(), { deep: true, immediate: true })
let timer: ReturnType<typeof setInterval> | undefined
onMounted(() => {
  // A deleted device stays deleted: only new options (the watch) load again.
  timer = setInterval(() => {
    if (!document.hidden && !missing.value) void load()
  }, REFRESH_MS)
})
onBeforeUnmount(() => clearInterval(timer))
</script>

<template>
  <HintBox v-if="options.device < 1" kind="no_data" :message="t('dashboards.widget.notConfigured')" />
  <HintBox v-else-if="missing" kind="no_data" :message="t('dashboards.widget.deviceMissing')" />
  <HintBox v-else-if="failed" kind="error" />
  <div v-else class="dash-stat">
    <span class="p2-tile__label">{{ directory.deviceName(options.device) }} · {{ options.metric }}{{ options.label ? ` (${options.label})` : '' }}</span>
    <span class="dash-stat__value">{{ loaded ? valueText : t('p2common.state.loading') }}</span>
    <BaseChart v-if="points.length > 1 && sparkHeight >= 24" :option="spark" :table="table" :label="title || options.metric" :height="sparkHeight" />
  </div>
</template>

<style scoped>
.dash-stat { display: flex; flex-direction: column; gap: var(--ovp-space-1); }
.dash-stat__value { font-size: var(--ovp-text-2xl); line-height: 1.2; font-variant-numeric: tabular-nums; }
</style>
