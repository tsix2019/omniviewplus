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
// loaded turns true with the first answer: until then "no data" would be wrong.
const loaded = ref(false)
let seq = 0

async function load(): Promise<void> {
  const mine = ++seq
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
  }
}

watch(() => [props.deviceId, props.metric, props.range, props.label], load, { immediate: true })

const chart = computed(() => lineChart(series.value, props.unit, t('p2common.time'), locale.value))
</script>

<template>
  <section class="p2-panel">
    <h4 class="p2-panel__title">{{ title }}</h4>
    <p v-if="!loaded" class="muted" role="status">{{ t('p2common.state.loading') }}</p>
    <p v-else-if="failed" class="muted">{{ t('p2common.hint.error') }}</p>
    <p v-else-if="series.length === 0" class="muted">{{ t('p2common.hint.no_data') }}</p>
    <BaseChart v-else :option="chart.option" :table="chart.table" :label="title" />
  </section>
</template>
