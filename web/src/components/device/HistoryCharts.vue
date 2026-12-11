<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { HistoryChart } from '@/models/metrics'
import MetricChart from '../MetricChart.vue'

defineProps<{ charts: HistoryChart[]; loading: boolean }>()
const { t } = useI18n()
</script>

<template>
  <div class="grid grid--charts">
    <MetricChart
      v-for="c in charts"
      :key="c.id"
      :title="t(c.title.key, c.title.params ?? {})"
      :series="c.series"
      :unit="c.unit"
      :y-max="c.yMax"
      :unsupported="c.unsupported"
      :notice="c.tooMany ? t('device.tooManySeries') : ''"
      :loading="loading"
    />
  </div>
</template>
