<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseChart from '@/components/p2/BaseChart.vue'
import HintBox from '@/components/p2/HintBox.vue'
import type { Device, LatestValue } from '@/models/capabilities'
import { barChart, ringChart } from '@/models/chartOptions'
import { labelsOf } from '@/models/metricHistory'
import { canReset, GIB, gibToBytes, historyBars, usageView } from '@/models/traffic'
import { formatBytes, formatDate, formatNumber, formatPercent } from '@/utils/format'
import { ApiError } from '@/api/client'
import { pushToast } from '@/components/toast'
import GlassCard from '@/components/GlassCard.vue'
import AppDialog from '@/components/Dialog.vue'
import { useAuthStore } from '@/stores/auth'
import { useTrafficStore } from '@/stores/traffic'
import TrafficPlanDialog from './TrafficPlanDialog.vue'
import { confirmAction } from '@/composables/useConfirm'

const props = defineProps<{ device: Device; latest: LatestValue[] }>()
const { t, locale } = useI18n()
const auth = useAuthStore()
const store = useTrafficStore()

const entry = computed(() => store.get(props.device.id))
const status = computed(() => entry.value?.status ?? null)
const plan = computed(() => status.value?.plan ?? null)
const view = computed(() => (status.value ? usageView(status.value) : null))
const canEdit = computed(() => auth.atLeast('operator'))
const ifaces = computed(() => labelsOf(props.latest, 'net.rx_total').filter((l) => l !== ''))

const ring = computed(() => {
  const v = view.value
  if (!v || v.quota <= 0) return null
  return ringChart(v.used, v.quota, t('traffic.used'), t('traffic.left'), 'bytes')
})
const bars = computed(() => {
  const h = historyBars(entry.value?.history ?? [], locale.value)
  return h.categories.length === 0 ? null : barChart(h.categories, h.values, 'bytes', t('traffic.cycleStart'), t('traffic.used'))
})

const daysLeftText = computed(() => {
  const d = view.value?.daysLeft ?? null
  if (d === null) return t('traffic.noExpiry')
  return d < 0 ? t('traffic.expired') : formatNumber(d, 1)
})
const cycleText = computed(() => {
  const v = view.value
  if (!v) return ''
  const end = v.end === null ? t('traffic.untilReset') : formatDate(v.end, locale.value)
  return `${formatDate(v.start, locale.value)} – ${end}`
})

const planOpen = ref(false)
const calibrateOpen = ref(false)
// v-model.number leaves an empty field as ''.
const calibrateGiB = ref<number | ''>(0)
// The usage the field was filled with: saving it unchanged sends these
// exact bytes instead of the two-decimal GiB value shown.
let calibrateOrig: { gib: number; bytes: number } | null = null
const calibrateError = ref('')
const busy = ref(false)

watch(
  () => props.device.id,
  (id) => void store.load(id),
  { immediate: true },
)

function failed(err: unknown): void {
  pushToast({ kind: 'error', message: t('p2common.failed', { message: err instanceof ApiError ? err.message : String(err) }) })
}

function openCalibrate(): void {
  const used = view.value?.used ?? 0
  const gib = Math.round((used / GIB) * 100) / 100
  calibrateOrig = { gib, bytes: used }
  calibrateGiB.value = gib
  calibrateError.value = ''
  calibrateOpen.value = true
}

async function saveCalibration(): Promise<void> {
  const value = calibrateGiB.value
  const bytes = value === '' ? null : calibrateOrig && value === calibrateOrig.gib ? calibrateOrig.bytes : gibToBytes(value)
  if (bytes === null) {
    calibrateError.value = t('traffic.errors.calibrate')
    return
  }
  busy.value = true
  try {
    await store.calibrate(props.device.id, bytes)
    pushToast({ kind: 'success', message: t('traffic.calibrated') })
    calibrateOpen.value = false
  } catch (err) {
    failed(err)
  } finally {
    busy.value = false
  }
}

async function resetCycle(): Promise<void> {
  if (!(await confirmAction({ title: t('p2common.confirmTitle'), message: t('traffic.confirmReset'), danger: true }))) return
  try {
    await store.reset(props.device.id)
    pushToast({ kind: 'success', message: t('traffic.resetDone') })
  } catch (err) {
    failed(err)
  }
}

async function deletePlan(): Promise<void> {
  if (!(await confirmAction({ title: t('p2common.confirmTitle'), message: t('traffic.confirmDeletePlan'), danger: true }))) return
  try {
    await store.removePlan(props.device.id)
    pushToast({ kind: 'success', message: t('traffic.planDeleted') })
  } catch (err) {
    failed(err)
  }
}
</script>

<template>
  <div class="stack">
    <p v-if="!entry || (entry.state === 'loading' && !status)" class="muted">{{ t('p2common.state.loading') }}</p>
    <HintBox v-else-if="entry.state === 'error' && !status" kind="error" />
    <template v-else-if="!view || !plan">
      <HintBox kind="no_data" :message="t('traffic.notConfigured')" />
      <div v-if="canEdit" class="row">
        <button type="button" class="btn btn--primary" data-action="setup" @click="planOpen = true">{{ t('traffic.setUp') }}</button>
      </div>
    </template>
    <template v-else>
      <GlassCard>
        <div class="row traffic-top">
          <div v-if="ring" class="traffic-ring">
            <BaseChart
              :option="ring.option"
              :table="ring.table"
              :label="t('traffic.ringLabel', { used: formatBytes(view.used), quota: formatBytes(view.quota) })"
              :height="180"
            />
          </div>
          <dl class="p2-grid traffic-tiles">
            <div class="p2-tile"><dt class="p2-tile__label">{{ t('traffic.used') }}</dt><dd class="p2-tile__value">{{ formatBytes(view.used) }}</dd></div>
            <div class="p2-tile"><dt class="p2-tile__label">{{ t('traffic.rx') }}</dt><dd class="p2-tile__value">{{ formatBytes(view.rx) }}</dd></div>
            <div class="p2-tile"><dt class="p2-tile__label">{{ t('traffic.tx') }}</dt><dd class="p2-tile__value">{{ formatBytes(view.tx) }}</dd></div>
            <div class="p2-tile"><dt class="p2-tile__label">{{ t('traffic.quota') }}</dt><dd class="p2-tile__value">{{ view.quota > 0 ? formatBytes(view.quota) : t('traffic.noQuota') }}</dd></div>
            <div v-if="view.pct !== null" class="p2-tile"><dt class="p2-tile__label">{{ t('traffic.quotaPct') }}</dt><dd class="p2-tile__value">{{ formatPercent(view.pct) }}</dd></div>
            <div class="p2-tile"><dt class="p2-tile__label">{{ t('traffic.daysLeft') }}</dt><dd class="p2-tile__value">{{ daysLeftText }}</dd></div>
            <div class="p2-tile"><dt class="p2-tile__label">{{ t('traffic.cycle') }}</dt><dd class="p2-tile__value traffic-small">{{ cycleText }}</dd></div>
            <div v-if="plan.price !== ''" class="p2-tile"><dt class="p2-tile__label">{{ t('traffic.price') }}</dt><dd class="p2-tile__value traffic-small">{{ plan.price }}</dd></div>
          </dl>
        </div>
        <div v-if="canEdit" class="row">
          <button type="button" class="btn" data-action="edit" @click="planOpen = true">{{ t('traffic.editPlan') }}</button>
          <button type="button" class="btn" data-action="calibrate" @click="openCalibrate">{{ t('traffic.calibrate') }}</button>
          <button v-if="canReset(plan)" type="button" class="btn" data-action="reset" @click="resetCycle">{{ t('traffic.reset') }}</button>
          <button type="button" class="btn btn--danger" data-action="delete" @click="deletePlan">{{ t('traffic.deletePlan') }}</button>
        </div>
      </GlassCard>
      <GlassCard v-if="bars">
        <h3 class="p2-panel__title">{{ t('traffic.history') }}</h3>
        <BaseChart :option="bars.option" :table="bars.table" :label="t('traffic.historyLabel')" />
        <p class="muted traffic-small">{{ t('traffic.historyHelp') }}</p>
      </GlassCard>
    </template>

    <TrafficPlanDialog v-if="canEdit" v-model:open="planOpen" :device-id="device.id" :plan="plan" :ifaces="ifaces" />

    <AppDialog v-model:open="calibrateOpen" :title="t('traffic.calibrateTitle')">
      <p class="muted">{{ t('traffic.calibrateHelp') }}</p>
      <label class="p2-field">
        <span>{{ t('traffic.calibrateValue') }}</span>
        <input v-model.number="calibrateGiB" class="input" type="number" min="0" step="any" data-field="calibrate" />
      </label>
      <p v-if="calibrateError !== ''" class="p2-error" role="alert">{{ calibrateError }}</p>
      <template #footer>
        <button type="button" class="btn" @click="calibrateOpen = false">{{ t('p2common.actions.cancel') }}</button>
        <button type="button" class="btn btn--primary" data-action="calibrate-save" :disabled="busy" @click="saveCalibration">
          {{ t('p2common.actions.save') }}
        </button>
      </template>
    </AppDialog>
  </div>
</template>

<style scoped>
.traffic-top { align-items: flex-start; }
.traffic-ring { flex: 0 0 200px; }
.traffic-tiles { flex: 1 1 320px; margin: 0; }
.traffic-tiles dd { margin: 0; }
.traffic-small { font-size: var(--ovp-text-sm); }
</style>
