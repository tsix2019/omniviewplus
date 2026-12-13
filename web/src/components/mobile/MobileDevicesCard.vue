<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, useTemplateRef } from 'vue'
import { useI18n } from 'vue-i18n'
import { apiFetch } from '@/api/client'
import DataTable from '@/components/DataTable.vue'
import Dialog from '@/components/Dialog.vue'
import GlassCard from '@/components/GlassCard.vue'
import QrCode from '@/components/QrCode.vue'
import type { Column } from '@/components/table'
import { pushToast } from '@/components/toast'
import { confirmAction } from '@/composables/useConfirm'
import { errorText } from '@/composables/useErrorText'
import {
  PAIR_POLL_MS,
  PAIR_TTL_MS,
  formatCountdown,
  formatPairCode,
  hubNow,
  newDeviceSince,
  secondsLeft,
  type MobileDevice,
  type PairStart,
} from '@/models/mobilePairing'
import { formatDateTime } from '@/utils/format'

// The signed-in user's phones, and pairing a new one by QR code. The QR text
// carries the code's secret key (&k=, P4-e): it lives in `pairing` only while
// the dialog shows it, is cleared on close, expiry and leaving the page, and
// is never logged, stored or put in a URL.
const { t, locale } = useI18n()

const devices = ref<MobileDevice[]>([])
const loaded = ref(false)
const pairing = ref<PairStart | null>(null)
const dialogOpen = ref(false)
const expired = ref(false)
const starting = ref(false)
const closeButton = useTemplateRef<HTMLButtonElement>('closeButton')
// Local times: when the pairing response arrived, and now (ticks each second).
const receivedAt = ref(0)
const now = ref(0)
// Seconds left on the hub's clock, so a browser clock that is off does not matter.
const remaining = computed(() => (pairing.value ? secondsLeft(pairing.value.expires_at, hubNow(pairing.value, receivedAt.value, now.value)) : 0))

// session grows whenever a pairing starts or ends; a poll answered after its
// pairing ended is dropped.
let session = 0
let alive = true
// Hub time at which the code was issued, and the phones known before it.
let since = 0
let before: MobileDevice[] = []
let tick: ReturnType<typeof setInterval> | undefined
let poll: ReturnType<typeof setInterval> | undefined

async function fetchDevices(): Promise<MobileDevice[]> {
  return (await apiFetch<{ items: MobileDevice[] }>('GET', '/api/v1/me/mobile-devices')).items
}

async function refresh(): Promise<void> {
  try {
    devices.value = await fetchDevices()
  } catch (e) {
    pushToast({ kind: 'error', message: t('mobileDevices.loadFailed', { message: errorText(e) }) })
  } finally {
    loaded.value = true
  }
}

function stopTimers(): void {
  if (tick !== undefined) clearInterval(tick)
  if (poll !== undefined) clearInterval(poll)
  tick = undefined
  poll = undefined
}

function endPairing(): void {
  stopTimers()
  session++
  pairing.value = null
}

function closeDialog(): void {
  endPairing()
  expired.value = false
  dialogOpen.value = false
}

async function checkPaired(s: number): Promise<void> {
  let list: MobileDevice[]
  try {
    list = await fetchDevices()
  } catch {
    return // the next round tries again
  }
  if (s !== session) return
  devices.value = list
  const added = newDeviceSince(before, list, since)
  if (!added) return
  closeDialog()
  pushToast({ kind: 'success', message: t('mobileDevices.pair.paired', { name: added.name }) })
}

async function startPairing(): Promise<void> {
  if (starting.value) return
  endPairing()
  // Closing the dialog (or leaving the page) while the request is out bumps
  // session: the code that comes back is then dropped, never shown.
  const s = session
  const renewing = expired.value
  starting.value = true
  let start: PairStart
  try {
    // A body keeps Content-Type: application/json on this cookie-session POST (CSRF rule).
    start = await apiFetch<PairStart>('POST', '/api/v1/mobile/pair/start', {})
  } catch (e) {
    pushToast({ kind: 'error', message: t('mobileDevices.pair.startFailed', { message: errorText(e) }) })
    return
  } finally {
    starting.value = false
  }
  if (!alive || s !== session) return
  pairing.value = start
  since = start.expires_at - PAIR_TTL_MS
  before = devices.value.slice()
  receivedAt.value = now.value = Date.now()
  expired.value = false
  dialogOpen.value = true
  tick = setInterval(() => {
    now.value = Date.now()
    if (remaining.value > 0) return
    endPairing()
    expired.value = true
    // A phone paired in the last seconds was not seen by a poll yet.
    void refresh()
  }, 1000)
  poll = setInterval(() => void checkPaired(s), PAIR_POLL_MS)
  if (renewing) {
    // The focused "New code" button is gone now.
    await nextTick()
    closeButton.value?.focus()
  }
}

async function revoke(d: MobileDevice): Promise<void> {
  const ok = await confirmAction({
    title: t('mobileDevices.revokeTitle'),
    message: t('mobileDevices.confirmRevoke', { name: d.name }),
    confirmLabel: t('mobileDevices.revoke'),
    danger: true,
  })
  if (!ok) return
  try {
    await apiFetch<void>('DELETE', `/api/v1/me/mobile-devices/${d.id}`)
  } catch (e) {
    pushToast({ kind: 'error', message: t('mobileDevices.revokeFailed', { message: errorText(e) }) })
    return
  }
  devices.value = devices.value.filter((x) => x.id !== d.id)
  pushToast({ kind: 'success', message: t('mobileDevices.revoked') })
}

const columns = computed<Column<MobileDevice>[]>(() => [
  { key: 'name', label: t('mobileDevices.columns.name') },
  { key: 'platform', label: t('mobileDevices.columns.platform'), text: (d) => t(`mobileDevices.platform.${d.platform}`) },
  // DataTable shows an empty version as a dash.
  { key: 'app_version', label: t('mobileDevices.columns.appVersion') },
  {
    key: 'last_seen',
    label: t('mobileDevices.columns.lastSeen'),
    text: (d) => (d.last_seen > 0 ? formatDateTime(d.last_seen, locale.value) : t('mobileDevices.never')),
  },
  { key: 'push', label: t('mobileDevices.columns.push'), text: (d) => (d.push_enabled ? t('mobileDevices.pushOn') : t('mobileDevices.pushOff')) },
  { key: 'actions', label: t('mobileDevices.columns.actions') },
])

onMounted(refresh)
onBeforeUnmount(() => {
  alive = false
  closeDialog()
})
</script>

<template>
  <GlassCard :title="t('mobileDevices.title')">
    <template #actions>
      <button type="button" class="btn btn--sm" :disabled="starting" @click="startPairing">{{ t('mobileDevices.add') }}</button>
    </template>
    <p class="muted">{{ t('mobileDevices.intro') }}</p>
    <DataTable
      :columns="columns"
      :rows="devices"
      :row-key="(d: MobileDevice) => d.id"
      :caption="t('mobileDevices.title')"
      :empty-text="loaded ? t('mobileDevices.empty') : ''"
    >
      <template #cell-actions="{ row }">
        <button type="button" class="btn btn--sm btn--ghost" :aria-label="t('mobileDevices.revokeNamed', { name: row.name })" @click="revoke(row)">
          {{ t('mobileDevices.revoke') }}
        </button>
      </template>
    </DataTable>

    <Dialog :open="dialogOpen" :title="t('mobileDevices.pair.title')" @update:open="(v) => !v && closeDialog()">
      <div v-if="pairing" class="stack">
        <p>{{ t('mobileDevices.pair.scan') }}</p>
        <QrCode class="pair__qr" :text="pairing.qr" :label="t('mobileDevices.pair.qrLabel')" :size="220" />
        <p>{{ t('mobileDevices.pair.orCode') }}</p>
        <dl class="kv">
          <dt>{{ t('mobileDevices.pair.address') }}</dt>
          <dd class="mono">{{ pairing.hub_url }}</dd>
          <dt>{{ t('mobileDevices.pair.code') }}</dt>
          <dd class="mono pair__code">{{ formatPairCode(pairing.code) }}</dd>
        </dl>
        <p class="muted">{{ t('mobileDevices.pair.expiresIn', { time: formatCountdown(remaining) }) }} {{ t('mobileDevices.pair.waiting') }}</p>
      </div>
      <p v-else-if="expired" class="notice notice--warn" aria-hidden="true">{{ t('mobileDevices.pair.expired') }}</p>
      <!-- Mounted while the dialog is open, so screen readers announce the expiry. -->
      <p class="sr-only" aria-live="polite">{{ expired ? t('mobileDevices.pair.expired') : '' }}</p>
      <template #footer>
        <button v-if="expired" type="button" class="btn btn--primary" :disabled="starting" @click="startPairing">{{ t('mobileDevices.pair.renew') }}</button>
        <button ref="closeButton" type="button" class="btn" @click="closeDialog">{{ t('mobileDevices.pair.close') }}</button>
      </template>
    </Dialog>
  </GlassCard>
</template>

<style scoped>
.pair__qr {
  margin-inline: auto;
}

.pair__code {
  font-size: 1.4em;
  letter-spacing: 0.15em;
}
</style>
