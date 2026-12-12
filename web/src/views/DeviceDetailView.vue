<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import HistoryCharts from '@/components/device/HistoryCharts.vue'
import InventoryPanel from '@/components/device/InventoryPanel.vue'
import LiveCards from '@/components/device/LiveCards.vue'
import ProbesPanel from '@/components/device/ProbesPanel.vue'
import RecentAlerts from '@/components/device/RecentAlerts.vue'
import DeviceDeepSection from '@/components/deep/DeviceDeepSection.vue'
import GlassCard from '@/components/GlassCard.vue'
import RangeSelect from '@/components/RangeSelect.vue'
import StatusPill from '@/components/StatusPill.vue'
import { pushToast } from '@/components/toast'
import { statusTone } from '@/components/tone'
import { confirmAction } from '@/composables/useConfirm'
import { notifyError } from '@/composables/useErrorText'
import { useNow } from '@/composables/useNow'
import { buildHistoryCharts, type RangeKey } from '@/models/metrics'
import { useAuthStore } from '@/stores/auth'
import { useDeviceStore } from '@/stores/device'
import { formatRelative } from '@/utils/format'

const { t, locale } = useI18n()
const route = useRoute()
const store = useDeviceStore()
const auth = useAuthStore()
const now = useNow()
const refreshing = ref(false)
let inventoryTimer: ReturnType<typeof setTimeout> | null = null

function clearInventoryTimer(): void {
  if (inventoryTimer !== null) clearTimeout(inventoryTimer)
  inventoryTimer = null
}

const deviceId = computed(() => Number(route.params.id))
watch(
  deviceId,
  (id) => {
    clearInventoryTimer()
    if (Number.isInteger(id) && id > 0) store.open(id).catch(notifyError)
  },
  { immediate: true },
)
onBeforeUnmount(() => {
  clearInventoryTimer()
  store.close()
})

const device = computed(() => store.detail?.device ?? null)
const canOperate = computed(() => auth.atLeast('operator'))
const canUpgrade = computed(() => device.value?.online === true && device.value.install_type === 'binary')

function seriesName(metric: string, label: string): string {
  switch (metric) {
    case 'cpu.usage':
      return t('metrics.cpu')
    case 'mem.usage':
      return t('metrics.memory')
    case 'load.1':
      return t('metrics.load1')
    case 'load.5':
      return t('metrics.load5')
    case 'load.15':
      return t('metrics.load15')
    case 'net.rx_bps':
      return t('metrics.rx')
    case 'net.tx_bps':
      return t('metrics.tx')
    case 'diskio.read_bps':
      return t('metrics.read')
    case 'diskio.write_bps':
      return t('metrics.write')
    case 'cpu.core.usage':
      return t('metrics.core', { n: label })
    default:
      return label || metric
  }
}

const charts = computed(() => buildHistoryCharts(store.history, device.value?.unsupported ?? [], seriesName, store.historyTooMany))
const range = computed<RangeKey>({
  get: () => store.range,
  set: (r) => {
    store.setRange(r).catch(notifyError)
  },
})

async function refreshInventory(): Promise<void> {
  refreshing.value = true
  try {
    const sent = await store.refreshInventory()
    pushToast({ kind: sent ? 'info' : 'error', message: sent ? t('device.inventoryRequested') : t('device.inventoryOffline') })
    if (sent) {
      clearInventoryTimer()
      inventoryTimer = setTimeout(() => {
        inventoryTimer = null
        void store.loadInventory().catch(() => {})
      }, 3000)
    }
  } catch (e) {
    notifyError(e)
  } finally {
    refreshing.value = false
  }
}

async function upgrade(): Promise<void> {
  if (!device.value) return
  const ok = await confirmAction({ title: t('device.upgrade'), message: t('device.upgradeConfirm', { name: device.value.name }), confirmLabel: t('device.upgrade') })
  if (!ok) return
  try {
    const r = await store.upgradeAgent()
    pushToast({ kind: 'success', message: t('device.upgradeSent', { from: r.from_version, to: r.version }) })
  } catch (e) {
    notifyError(e)
  }
}
</script>

<template>
  <div class="page">
    <RouterLink class="link" :to="{ name: 'overview' }">← {{ t('device.back') }}</RouterLink>

    <GlassCard v-if="store.notFound">
      <p>{{ t('device.notFound') }}</p>
    </GlassCard>

    <template v-else-if="device && store.detail">
      <header class="page__head">
        <div class="page__title">
          <div class="row">
            <h1>{{ device.name }}</h1>
            <StatusPill :tone="statusTone(device.status)">{{ t(`status.${device.status}`) }}</StatusPill>
          </div>
          <p class="muted">
            {{ [device.hostname, device.last_ip, [device.platform || device.os, device.kernel].filter((s) => s).join(' '), t('device.agentVersion', { v: device.agent_version || '—' })].filter((s) => s).join(' · ') }}
            <template v-if="!device.online && device.last_seen > 0"> · {{ t('overview.lastSeen', { time: formatRelative(device.last_seen, now, locale) }) }}</template>
          </p>
        </div>
        <div v-if="canOperate" class="page__actions">
          <button type="button" class="btn" :disabled="!canUpgrade" :title="canUpgrade ? '' : t('device.upgradeUnavailable')" @click="upgrade">{{ t('device.upgrade') }}</button>
          <RouterLink class="btn" :to="{ name: 'settings-devices' }">{{ t('device.manage') }}</RouterLink>
        </div>
      </header>

      <LiveCards :device="device" :latest="store.detail.latest" />

      <GlassCard :title="t('device.history')">
        <template #actions>
          <RangeSelect v-model="range" />
        </template>
        <HistoryCharts :charts="charts" :loading="store.historyLoading" />
      </GlassCard>

      <p class="row"><RouterLink class="link" :to="{ name: 'probes' }">{{ t('probeHub.nav') }} →</RouterLink></p>
      <div class="grid detail__split">
        <ProbesPanel :can-edit="canOperate" />
        <RecentAlerts :alerts="store.alerts" />
      </div>

      <InventoryPanel :inventory="store.inventory" :can-refresh="canOperate" :refreshing="refreshing" @refresh="refreshInventory" />
      <GlassCard :title="t('deep.title')">
        <DeviceDeepSection :device="device" :latest="store.detail.latest" />
      </GlassCard>
    </template>

    <p v-else class="muted">{{ t('common.loading') }}</p>
  </div>
</template>

<style scoped>
.detail__split {
  grid-template-columns: minmax(0, 3fr) minmax(0, 2fr);
  align-items: start;
}

@media (max-width: 1079.98px) {
  .detail__split {
    grid-template-columns: 1fr;
  }
}
</style>
