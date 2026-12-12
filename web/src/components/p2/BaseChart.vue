<script setup lang="ts">
import { onBeforeUnmount, onMounted, useTemplateRef, watch } from 'vue'
import { echarts } from '@/charts/echarts'
import { readChartColors } from '@/charts/options'
import { resolvedTheme } from '@/composables/useTheme'
import { themeOption, type ChartTable } from '@/models/chartOptions'

const props = withDefaults(defineProps<{ option: Record<string, unknown>; label: string; table: ChartTable; height?: number }>(), {
  height: 220,
})

const el = useTemplateRef<HTMLDivElement>('el')
let chart: ReturnType<typeof echarts.init> | null = null
let observer: ResizeObserver | null = null

// themed adds the phase 1 chart colours of the current theme and honours
// reduced motion. Options of the caller win over these defaults.
function themed(option: Record<string, unknown>): Record<string, unknown> {
  const reduce = typeof matchMedia === 'function' && matchMedia('(prefers-reduced-motion: reduce)').matches
  return themeOption(option, readChartColors(), reduce)
}

onMounted(() => {
  if (!el.value) return
  chart = echarts.init(el.value, undefined, { renderer: 'canvas' })
  chart.setOption(themed(props.option))
  if (typeof ResizeObserver !== 'undefined') {
    observer = new ResizeObserver(() => chart?.resize())
    observer.observe(el.value)
  }
})

watch(
  () => props.option,
  (option) => chart?.setOption(themed(option), true),
)

// The colours come from CSS variables, so a theme switch needs a redraw.
watch(resolvedTheme, () => chart?.setOption(themed(props.option), true))

onBeforeUnmount(() => {
  observer?.disconnect()
  chart?.dispose()
  chart = null
})
</script>

<template>
  <figure class="p2-chart">
    <div ref="el" class="p2-chart__canvas" role="img" :aria-label="label" :style="{ height: `${height}px` }" />
    <table class="sr-only">
      <caption>{{ label }}</caption>
      <thead v-if="table.head.length > 0">
        <tr>
          <th v-for="(head, j) in table.head" :key="j" scope="col">{{ head }}</th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="(row, i) in table.rows" :key="i">
          <td v-for="(cell, j) in row" :key="j">{{ cell }}</td>
        </tr>
      </tbody>
    </table>
  </figure>
</template>
