<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, useTemplateRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { echarts } from '@/charts/echarts'
import { buildLineOption, chartSummary, chartTable, readChartColors, type ChartSeries } from '@/charts/options'
import { resolvedTheme } from '@/composables/useTheme'
import type { ValueUnit } from '@/utils/format'

const props = withDefaults(
  defineProps<{ title: string; series: ChartSeries[]; unit: ValueUnit; height?: number; yMax?: number; loading?: boolean; unsupported?: boolean; notice?: string }>(),
  { height: 220, yMax: undefined, loading: false, unsupported: false, notice: '' },
)
const { t, locale } = useI18n()
const el = useTemplateRef<HTMLDivElement>('el')
const hasData = computed(() => props.series.some((s) => s.points.length > 0))
const summary = computed(() => chartSummary(props.title, props.series, props.unit, { latest: t('chart.latest'), max: t('chart.max') }))
const table = computed(() => chartTable(props.series, props.unit, locale.value))
const ready = ref(false)

type Instance = ReturnType<typeof echarts.init>
let chart: Instance | null = null
let observer: ResizeObserver | null = null
let frame: number | null = null

function render(): void {
  frame = null
  if (!el.value || !hasData.value || props.unsupported || props.notice) {
    chart?.dispose()
    chart = null
    return
  }
  if (!chart) chart = echarts.init(el.value, undefined, { renderer: 'canvas' })
  chart.setOption(buildLineOption(props.series, props.unit, readChartColors(), { locale: locale.value, yMax: props.yMax }), { notMerge: true })
}

onMounted(() => {
  ready.value = true
  render()
})

// The canvas exists only while there is data, and every chart starts empty,
// so the observer follows the element instead of the first mount.
watch(
  el,
  (node, old) => {
    if (typeof ResizeObserver === 'undefined') return
    observer ??= new ResizeObserver(() => chart?.resize())
    if (old) observer.unobserve(old)
    if (node) observer.observe(node)
  },
  { flush: 'post', immediate: true },
)

watch([() => props.series, () => props.unit, () => props.yMax, () => props.unsupported, () => props.notice, resolvedTheme, locale], () => {
  if (ready.value && frame === null) frame = requestAnimationFrame(render)
}, { deep: true })

onBeforeUnmount(() => {
  if (frame !== null) cancelAnimationFrame(frame)
  frame = null
  observer?.disconnect()
  chart?.dispose()
  chart = null
})
</script>

<template>
  <figure class="chart">
    <figcaption class="chart__title">{{ title }}</figcaption>
    <p v-if="unsupported" class="chart__state">{{ t('metrics.unsupported') }}</p>
    <p v-else-if="notice" class="chart__state">{{ notice }}</p>
    <p v-else-if="loading && !hasData" class="chart__state">{{ t('common.loading') }}</p>
    <p v-else-if="!hasData" class="chart__state">{{ t('common.noData') }}</p>
    <template v-else>
      <div ref="el" class="chart__canvas" role="img" :aria-label="summary" :style="{ height: `${height}px` }" />
      <details class="chart__table">
        <summary>{{ t('chart.showTable') }}</summary>
        <div class="chart__scroll">
          <table>
            <thead>
              <tr>
                <th v-for="(h, i) in table.headers" :key="i" scope="col">{{ i === 0 ? t('chart.time') : h }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="(row, i) in table.rows" :key="i">
                <td v-for="(cell, j) in row" :key="j">{{ cell }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </details>
    </template>
  </figure>
</template>

<style scoped>
.chart {
  display: flex;
  flex-direction: column;
  gap: var(--ovp-space-2);
  min-width: 0;
}

.chart__title {
  font-size: var(--ovp-text-sm);
  font-weight: var(--ovp-weight-medium);
}

.chart__canvas {
  width: 100%;
}

.chart__state {
  display: grid;
  place-items: center;
  min-height: 120px;
  border: 1px dashed var(--ovp-border-strong);
  border-radius: var(--ovp-radius-md);
  color: var(--ovp-text-2);
  font-size: var(--ovp-text-sm);
}

.chart__table summary {
  cursor: pointer;
  color: var(--ovp-text-2);
  font-size: var(--ovp-text-xs);
}

.chart__scroll {
  max-height: 240px;
  overflow: auto;
}

.chart__table table {
  width: 100%;
  border-collapse: collapse;
  font-size: var(--ovp-text-xs);
  font-variant-numeric: tabular-nums;
}

.chart__table th,
.chart__table td {
  padding: 2px var(--ovp-space-2);
  border-bottom: 1px solid var(--ovp-border);
  text-align: end;
  white-space: nowrap;
}

.chart__table th:first-child,
.chart__table td:first-child {
  text-align: start;
}
</style>
