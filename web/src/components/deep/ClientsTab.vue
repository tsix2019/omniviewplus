<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ApiError } from '@/api/client'
import GlassCard from '@/components/GlassCard.vue'
import MetricChart from '@/components/MetricChart.vue'
import HintBox from '@/components/p2/HintBox.vue'
import RangeSelect from '@/components/RangeSelect.vue'
import { notifyError } from '@/composables/useErrorText'
import { CAP, hasCap, type Device, type LatestValue } from '@/models/capabilities'
import {
  CLIENTS_REFRESH_MS,
  clientName,
  fetchClientHistory,
  fetchClients,
  historySeries,
  loadClientSettings,
  saveClientSettings,
  type ClientHistory,
  type ClientList,
  type ClientSettings,
} from '@/models/clients'
import type { RangeKey } from '@/models/metrics'
import { useAuthStore } from '@/stores/auth'
import { DASH, formatBytes, formatDuration, formatRate } from '@/utils/format'

const props = defineProps<{ device: Device; latest: LatestValue[] }>()
const { t } = useI18n()
const auth = useAuthStore()

// tabs.ts lists this tab only for operators on devices that report client
// data. The checks repeat here because the role or the capability can change
// while the tab is open; the hub enforces the role on every request anyway.
const allowed = computed(() => auth.atLeast('operator'))
const enabled = computed(() => hasCap(props.device, CAP.snapshotClients))
const isAdmin = computed(() => auth.atLeast('admin'))

const list = ref<ClientList | null>(null)
const failed = ref(false)
// forbidden: the hub refused (403) although the stored role allows it.
const forbidden = ref(false)
const selected = ref<string | null>(null)
const selectedName = ref('')
const range = ref<RangeKey>('24h')
const history = ref<ClientHistory | null>(null)
const historyNotice = ref('')
const settings = ref<ClientSettings | null>(null)
const saving = ref(false)

// Polling: once a minute (the agent's own interval), never while the page is
// hidden, and one catch-up request when it is shown again after a skipped
// tick. Each view is audited by the hub (deduplicated over 15 minutes), so
// the tab does not poll faster than the data changes.
let timer: ReturnType<typeof setInterval> | undefined
let missed = false
// seq discards answers that arrive after a newer request or after a stop.
let seq = 0
let historySeq = 0

async function load(): Promise<void> {
  const mine = ++seq
  const id = props.device.id
  try {
    const next = await fetchClients(id)
    if (mine !== seq) return
    // Masking changes every key, so an open chart would ask for a key the hub
    // no longer knows.
    if (list.value && next.mask_mac !== list.value.mask_mac) selected.value = null
    list.value = next
    failed.value = false
  } catch (e) {
    if (mine !== seq) return
    if (e instanceof ApiError && e.status === 403) {
      forbidden.value = true
      stop()
      return
    }
    failed.value = true
  }
}

function tick(): void {
  if (document.visibilityState === 'hidden') {
    missed = true
    return
  }
  void load()
}

function onVisibility(): void {
  if (timer === undefined || document.visibilityState === 'hidden' || !missed) return
  missed = false
  void load()
}

function stop(): void {
  if (timer !== undefined) clearInterval(timer)
  timer = undefined
  missed = false
  seq++
  historySeq++
}

watch(
  [() => props.device.id, allowed, enabled],
  () => {
    stop()
    list.value = null
    failed.value = false
    forbidden.value = false
    selected.value = null
    settings.value = null
    if (!allowed.value || !enabled.value) return
    void load()
    timer = setInterval(tick, CLIENTS_REFRESH_MS)
    if (isAdmin.value) {
      // Only for the retention shown in the masking card; the card works
      // without it.
      loadClientSettings().then(
        (s) => (settings.value = s),
        () => {},
      )
    }
  },
  { immediate: true },
)

async function loadHistory(): Promise<void> {
  const mine = ++historySeq
  history.value = null
  historyNotice.value = ''
  const key = selected.value
  if (key === null) return
  try {
    const h = await fetchClientHistory(props.device.id, key, range.value)
    if (mine === historySeq) history.value = h
  } catch (e) {
    if (mine !== historySeq) return
    if (e instanceof ApiError && e.status === 404) {
      historyNotice.value = t('clients.historyGone')
      return
    }
    historyNotice.value = t('clients.historyFailed')
    notifyError(e)
  }
}

watch([selected, range], () => void loadHistory())
onMounted(() => document.addEventListener('visibilitychange', onVisibility))
onBeforeUnmount(() => {
  stop()
  document.removeEventListener('visibilitychange', onVisibility)
})

const all = computed(() => list.value?.items ?? [])
const ranking = computed(() => all.value.filter((c) => c.active))
const historyTitle = computed(() => t('clients.historyOf', { name: selectedName.value }))
const series = computed(() => (history.value ? historySeries(history.value, t('clients.download'), t('clients.upload')) : []))
const maskOn = computed(() => settings.value?.mask_mac ?? list.value?.mask_mac ?? false)
const retention = computed(() => (settings.value ? formatDuration(settings.value.retention_hours * 3600) : ''))

function select(key: string, name: string): void {
  selectedName.value = name
  selected.value = key
}

async function toggleMask(ev: Event): Promise<void> {
  const box = ev.target as HTMLInputElement
  saving.value = true
  try {
    settings.value = await saveClientSettings(box.checked)
    selected.value = null
    await load()
  } catch (e) {
    box.checked = maskOn.value
    notifyError(e)
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <div class="stack">
    <HintBox v-if="!allowed || forbidden" kind="forbidden" :message="t('clients.forRole')" />
    <HintBox v-else-if="!enabled" kind="unsupported" :message="t('clients.notEnabled')" />
    <template v-else>
      <HintBox v-if="failed && !list" kind="error" :message="t('clients.loadFailed')" />
      <p v-else-if="!list" class="muted">{{ t('common.loading') }}</p>
      <template v-else>
        <GlassCard :title="t('clients.ranking')" data-test="clients-ranking">
          <p v-if="ranking.length === 0" class="muted">{{ t('clients.noActive') }}</p>
          <div v-else class="p2-table-wrap">
            <table class="p2-table" :aria-label="t('clients.ranking')">
              <thead>
                <tr>
                  <th scope="col">{{ t('clients.client') }}</th>
                  <th scope="col" class="p2-num">{{ t('clients.download') }}</th>
                  <th scope="col" class="p2-num">{{ t('clients.upload') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="c in ranking" :key="c.key">
                  <td>
                    <button type="button" class="clients__name" :aria-pressed="selected === c.key" @click="select(c.key, clientName(c))">
                      {{ clientName(c) }}
                    </button>
                  </td>
                  <td class="p2-num">{{ formatRate(c.rx_bps) }}</td>
                  <td class="p2-num">{{ formatRate(c.tx_bps) }}</td>
                </tr>
              </tbody>
            </table>
          </div>
        </GlassCard>

        <GlassCard v-if="selected" :title="historyTitle" data-test="clients-history">
          <template #actions>
            <RangeSelect v-model="range" />
            <button type="button" class="btn btn--sm btn--ghost" @click="selected = null">{{ t('common.close') }}</button>
          </template>
          <MetricChart :title="historyTitle" :series="series" unit="bps" :loading="history === null" :notice="historyNotice" />
        </GlassCard>

        <GlassCard :title="t('clients.periodTotals')" data-test="clients-totals">
          <p class="muted">{{ t('clients.periodNote') }}</p>
          <p v-if="all.length === 0" class="muted">{{ t('clients.none') }}</p>
          <div v-else class="p2-table-wrap">
            <table class="p2-table" :aria-label="t('clients.periodTotals')">
              <thead>
                <tr>
                  <th scope="col">{{ t('clients.client') }}</th>
                  <th scope="col">{{ t('clients.mac') }}</th>
                  <th scope="col">{{ t('clients.ip') }}</th>
                  <th scope="col" class="p2-num">{{ t('clients.download') }}</th>
                  <th scope="col" class="p2-num">{{ t('clients.upload') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="c in all" :key="c.key">
                  <td>
                    <button type="button" class="clients__name" :aria-pressed="selected === c.key" @click="select(c.key, clientName(c))">
                      {{ clientName(c) }}
                    </button>
                  </td>
                  <td><code>{{ c.mac }}</code></td>
                  <td>{{ c.ip || DASH }}</td>
                  <td class="p2-num">{{ formatBytes(c.rx_total) }}</td>
                  <td class="p2-num">{{ formatBytes(c.tx_total) }}</td>
                </tr>
              </tbody>
            </table>
          </div>
        </GlassCard>

        <GlassCard v-if="isAdmin" :title="t('clients.maskTitle')" data-test="clients-mask">
          <label class="check">
            <input type="checkbox" :checked="maskOn" :disabled="saving" @change="toggleMask" />
            {{ t('clients.maskMac') }}
          </label>
          <p class="muted">{{ t('clients.maskExplain') }}</p>
          <p v-if="retention" class="muted">{{ t('clients.retention', { period: retention }) }}</p>
        </GlassCard>

        <p class="muted">{{ t('clients.privacyNote') }}</p>
      </template>
    </template>
  </div>
</template>

<style scoped>
.clients__name {
  background: none;
  border: 0;
  padding: 0;
  color: inherit;
  font: inherit;
  text-align: start;
  text-decoration: underline;
  overflow-wrap: anywhere;
  cursor: pointer;
}
.clients__name[aria-pressed='true'] {
  font-weight: var(--ovp-weight-medium);
}
</style>
