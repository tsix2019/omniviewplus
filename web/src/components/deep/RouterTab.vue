<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import GlassCard from '@/components/GlassCard.vue'
import RangeSelect from '@/components/RangeSelect.vue'
import StatusPill from '@/components/StatusPill.vue'
import type { Device, LatestValue } from '@/models/capabilities'
import { formatUnit } from '@/models/chartOptions'
import { valueOf } from '@/models/metricHistory'
import type { RangeKey } from '@/models/metrics'
import { conntrackUsage, formatMs, wanRows, wifiRows, wifiTotal } from '@/models/router'
import MetricPanel from './MetricPanel.vue'

const props = defineProps<{ device: Device; latest: LatestValue[] }>()
const { t } = useI18n()

const range = ref<RangeKey>('24h')
const wans = computed(() => wanRows(props.latest))
const wifi = computed(() => wifiRows(props.latest))
const conn = computed(() => conntrackUsage(props.latest))
const leases = computed(() => valueOf(props.latest, 'dhcp.leases', ''))

function connText(): string {
  const c = conn.value
  if (!c) return '—'
  return c.max === null ? String(Math.round(c.count)) : `${Math.round(c.count)} / ${Math.round(c.max)}`
}
</script>

<template>
  <div class="stack">
    <RangeSelect v-model="range" />

    <GlassCard>
      <h3 class="p2-panel__title">{{ t('deep.router.wan') }}</h3>
      <p v-if="wans.length === 0" class="muted">{{ t('deep.router.noWan') }}</p>
      <table v-else class="p2-table">
        <thead>
          <tr>
            <th scope="col">{{ t('deep.router.iface') }}</th>
            <th scope="col">{{ t('deep.router.status') }}</th>
            <th scope="col">{{ t('deep.router.mwan3') }}</th>
            <th scope="col">{{ t('deep.router.probes') }}</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="w in wans" :key="w.iface">
            <td>{{ w.iface }}</td>
            <td>
              <StatusPill :tone="w.up ? 'ok' : 'crit'">{{ w.up ? t('deep.router.up') : t('deep.router.down') }}</StatusPill>
            </td>
            <td>
              <StatusPill v-if="w.mwan3Online !== null" :tone="w.mwan3Online ? 'ok' : 'warn'">
                {{ w.mwan3Online ? t('deep.router.online') : t('deep.router.offline') }}
              </StatusPill>
              <span v-else class="muted">—</span>
            </td>
            <td>
              <span v-if="w.targets.length === 0" class="muted">{{ t('deep.router.notPinged') }}</span>
              <div v-for="tg in w.targets" :key="tg.target">
                {{ tg.target }}: {{ tg.latencyMs === null ? '—' : formatMs(tg.latencyMs) }} /
                {{ tg.lossPct === null ? '—' : formatUnit(tg.lossPct, 'percent') }}
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </GlassCard>

    <GlassCard>
      <div class="p2-grid">
        <div class="p2-tile">
          <span class="p2-tile__label">{{ t('deep.router.connections') }}</span>
          <span class="p2-tile__value">{{ connText() }}</span>
        </div>
        <div class="p2-tile">
          <span class="p2-tile__label">{{ t('deep.router.dhcpLeases') }}</span>
          <span class="p2-tile__value">{{ leases === undefined ? '—' : Math.round(leases) }}</span>
        </div>
        <div class="p2-tile">
          <span class="p2-tile__label">{{ t('deep.router.wifiClients') }}</span>
          <span class="p2-tile__value">{{ wifi.length === 0 ? '—' : wifiTotal(wifi) }}</span>
        </div>
      </div>
    </GlassCard>

    <GlassCard>
      <h3 class="p2-panel__title">{{ t('deep.router.wifi') }}</h3>
      <p v-if="wifi.length === 0" class="muted">{{ t('deep.router.noWifi') }}</p>
      <table v-else class="p2-table">
        <thead>
          <tr>
            <th scope="col">{{ t('deep.router.radio') }}</th>
            <th scope="col">{{ t('deep.router.ssid') }}</th>
            <th scope="col">{{ t('deep.router.clients') }}</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="row in wifi" :key="`${row.radio}:${row.ssid}`">
            <td>{{ row.radio }}</td>
            <td>{{ row.ssid }}</td>
            <td>{{ Math.round(row.clients) }}</td>
          </tr>
        </tbody>
      </table>
    </GlassCard>

    <GlassCard>
      <MetricPanel :device-id="device.id" metric="wan.latency_ms" unit="none" :title="t('deep.router.latencyHistory')" :range="range" />
      <MetricPanel :device-id="device.id" metric="wan.loss_pct" unit="percent" :title="t('deep.router.lossHistory')" :range="range" />
      <MetricPanel v-if="conn" :device-id="device.id" metric="conntrack.count" unit="none" :title="t('deep.router.connectionsHistory')" :range="range" />
      <MetricPanel v-if="wifi.length > 0" :device-id="device.id" metric="wifi.clients" unit="none" :title="t('deep.router.wifiHistory')" :range="range" />
    </GlassCard>
  </div>
</template>
