<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import RangeSelect from '@/components/RangeSelect.vue'
import type { Device, LatestValue } from '@/models/capabilities'
import { formatUnit } from '@/models/chartOptions'
import { labelsOf, valueOf } from '@/models/metricHistory'
import { formatBytes } from '@/utils/format'
import type { RangeKey } from '@/models/metrics'
import GlassCard from '@/components/GlassCard.vue'
import MetricPanel from './MetricPanel.vue'

const props = defineProps<{ device: Device; latest: LatestValue[] }>()
const { t } = useI18n()

const range = ref<RangeKey>('24h')

const gpus = computed(() =>
  labelsOf(props.latest, 'gpu.').map((label) => {
    const used = valueOf(props.latest, 'gpu.mem_used', label)
    const total = valueOf(props.latest, 'gpu.mem_total', label)
    return {
      label,
      usage: valueOf(props.latest, 'gpu.usage', label),
      temp: valueOf(props.latest, 'gpu.temp', label),
      power: valueOf(props.latest, 'gpu.power', label),
      used,
      total,
      memPct: used !== undefined && total !== undefined && total > 0 ? Math.min((used / total) * 100, 100) : null,
    }
  }),
)

function show(v: number | undefined, unit: 'percent' | 'celsius' | 'watt'): string {
  return v === undefined ? '—' : formatUnit(v, unit)
}
</script>

<template>
  <div class="stack">
    <RangeSelect v-model="range" />
    <GlassCard v-for="g in gpus" :key="g.label">
      <h3 class="p2-panel__title">{{ g.label }}</h3>
      <div class="p2-grid">
        <div class="p2-tile">
          <span class="p2-tile__label">{{ t('deep.gpu.usage') }}</span>
          <span class="p2-tile__value">{{ show(g.usage, 'percent') }}</span>
        </div>
        <div class="p2-tile">
          <span class="p2-tile__label">{{ t('deep.gpu.memory') }}</span>
          <span class="p2-tile__value">{{ formatBytes(g.used) }} / {{ formatBytes(g.total) }}</span>
          <div v-if="g.memPct !== null" class="p2-bar"><span :style="{ width: `${g.memPct}%` }" /></div>
        </div>
        <div class="p2-tile">
          <span class="p2-tile__label">{{ t('deep.gpu.temperature') }}</span>
          <span class="p2-tile__value">{{ show(g.temp, 'celsius') }}</span>
        </div>
        <div class="p2-tile">
          <span class="p2-tile__label">{{ t('deep.gpu.power') }}</span>
          <span class="p2-tile__value">{{ show(g.power, 'watt') }}</span>
        </div>
      </div>
    </GlassCard>
    <GlassCard>
      <MetricPanel :device-id="device.id" metric="gpu.usage" unit="percent" :title="t('deep.gpu.usageHistory')" :range="range" />
      <MetricPanel :device-id="device.id" metric="gpu.temp" unit="celsius" :title="t('deep.gpu.tempHistory')" :range="range" />
    </GlassCard>
  </div>
</template>
