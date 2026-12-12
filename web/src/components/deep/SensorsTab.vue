<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import RangeSelect from '@/components/RangeSelect.vue'
import type { Device, LatestValue } from '@/models/capabilities'
import { formatUnit } from '@/models/chartOptions'
import { valuesByLabel } from '@/models/metricHistory'
import type { RangeKey } from '@/models/metrics'
import GlassCard from '@/components/GlassCard.vue'
import MetricPanel from './MetricPanel.vue'

const props = defineProps<{ device: Device; latest: LatestValue[] }>()
const { t } = useI18n()

const range = ref<RangeKey>('24h')
const temps = computed(() => valuesByLabel(props.latest, 'temp.celsius'))
const fans = computed(() => valuesByLabel(props.latest, 'fan.rpm'))
</script>

<template>
  <div class="stack">
    <RangeSelect v-model="range" />
    <GlassCard>
      <h3 class="p2-panel__title">{{ t('deep.sensors.temperature') }}</h3>
      <p v-if="temps.length === 0" class="muted">{{ t('deep.sensors.noTemps') }}</p>
      <div v-else class="p2-grid">
        <div v-for="s in temps" :key="s.label" class="p2-tile">
          <span class="p2-tile__label" :title="s.label">{{ s.label }}</span>
          <span class="p2-tile__value">{{ formatUnit(s.value, 'celsius') }}</span>
        </div>
      </div>
      <MetricPanel :device-id="device.id" metric="temp.celsius" unit="celsius" :title="t('deep.sensors.temperature')" :range="range" />
    </GlassCard>
    <GlassCard>
      <h3 class="p2-panel__title">{{ t('deep.sensors.fans') }}</h3>
      <p v-if="fans.length === 0" class="muted">{{ t('deep.sensors.noFans') }}</p>
      <div v-else class="p2-grid">
        <div v-for="s in fans" :key="s.label" class="p2-tile">
          <span class="p2-tile__label" :title="s.label">{{ s.label }}</span>
          <span class="p2-tile__value">{{ formatUnit(s.value, 'rpm') }}</span>
        </div>
      </div>
      <MetricPanel :device-id="device.id" metric="fan.rpm" unit="rpm" :title="t('deep.sensors.fans')" :range="range" />
    </GlassCard>
  </div>
</template>
