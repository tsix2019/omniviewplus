<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseChart from '@/components/p2/BaseChart.vue'
import { lineChart, type LineSeries, type Unit } from '@/models/chartOptions'
import { fetchDeviceHistory, toLineSeries } from '@/models/metricHistory'
import type { RangeKey } from '@/models/metrics'

const props = defineProps<{ deviceId: number; metric: string; unit: Unit; title: string; range: RangeKey; label?: string }>()
const { t, locale } = useI18n()

const series = ref<LineSeries[]>([])
const failed = ref(false)
// busy is true while a request is out; after the first answer it dims the
// old chart instead of replacing it, so a range or metric switch is visible.
const busy = ref(false)
// loaded turns true with the first answer: until then "no data" would be wrong.
const loaded = ref(false)
let seq = 0

async function load(): Promise<void> {
  const mine = ++seq
  busy.value = true
  try {
    const res = await fetchDeviceHistory(props.deviceId, props.metric, props.range, props.label)
    if (mine !== seq) return
    series.value = toLineSeries(res, 'avg', (s) => (s.label === '' ? props.title : s.label)).filter((s) => s.points.length > 0)
    failed.value = false
    loaded.value = true
  } catch {
    if (mine !== seq) return
    failed.value = true
    loaded.value = true
  } finally {
    if (mine === seq) busy.value = false
  }
}

watch(() => [props.deviceId, props.metric, props.range, props.label], load, { immediate: true })

const chart = computed(() => lineChart(series.value, props.unit, t('p2common.time'), locale.value))
</script>

<template>
  <section class="p2-panel p2-panel--busyable" :aria-busy="busy && loaded" :data-loading="busy && loaded ? '' : undefined">
    <h4 class="p2-panel__title">{{ title }}</h4>
    <p v-if="!loaded" class="muted" role="status">{{ t('p2common.state.loading') }}</p>
    <p v-else-if="failed" class="muted">{{ t('p2common.hint.error') }}</p>
    <p v-else-if="series.length === 0" class="muted">{{ t('p2common.hint.no_data') }}</p>
    <BaseChart v-else :option="chart.option" :table="chart.table" :label="title" />
    <div v-if="busy && loaded" class="p2-loading-overlay" role="status" :aria-label="t('p2common.state.loading')"><span class="p2-spinner" aria-hidden="true" /></div>
  </section>
</template>
