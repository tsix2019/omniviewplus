<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { apiFetch } from '@/api/client'
import { withQuery } from '@/api/query'
import type { ProbeHistory } from '@/api/types'
import AppDialog from '@/components/Dialog.vue'
import MetricChart from '@/components/MetricChart.vue'
import HintBox from '@/components/p2/HintBox.vue'
import type { Probe } from '@/models/probeWizard'
import { availability, probeSeries } from '@/models/probes'
import { formatDateTime, formatPercent } from '@/utils/format'

// Up to 6 h the history holds every result with its failure reason (raw).
const WINDOW_MS = 6 * 3_600_000

const open = defineModel<boolean>('open', { required: true })
const props = defineProps<{ probe: Probe | null }>()
const { t, locale } = useI18n()

const history = ref<ProbeHistory | null>(null)
const loading = ref(false)
const failed = ref(false)
let seq = 0

async function load(): Promise<void> {
  const mine = ++seq
  history.value = null
  failed.value = false
  if (!open.value || !props.probe) return
  loading.value = true
  const to = Date.now()
  try {
    const h = await apiFetch<ProbeHistory>('GET', withQuery(`/api/v1/probes/${props.probe.id}/history`, { from: to - WINDOW_MS, to }))
    if (mine === seq) history.value = h
  } catch {
    if (mine === seq) failed.value = true
  } finally {
    if (mine === seq) loading.value = false
  }
}

watch([open, () => props.probe?.id], () => void load(), { immediate: true })

const counts = computed(() => {
  const points = history.value?.points ?? []
  const n = points.reduce((sum, p) => sum + p.total, 0)
  const ok = points.reduce((sum, p) => sum + p.ok_count, 0)
  return { n, failed: n - ok }
})
// Points are oldest first; the reason of a failure is in its detail.
const lastFailure = computed(() => [...(history.value?.points ?? [])].reverse().find((p) => p.ok_count < p.total) ?? null)
const charts = computed(() => (history.value ? probeSeries(history.value, { latency: t('probeHub.details.latency'), success: t('probeHub.details.success') }) : null))
</script>

<template>
  <AppDialog v-model:open="open" :title="t('probeHub.details.title', { name: probe?.name ?? '' })" size="lg">
    <p class="muted">{{ t('probeHub.details.range') }}</p>
    <HintBox v-if="failed" kind="error" />
    <p v-else-if="loading" class="muted" role="status">{{ t('p2common.state.loading') }}</p>
    <p v-else-if="history && counts.n === 0" class="muted">{{ t('probeHub.details.empty') }}</p>
    <div v-else-if="history" class="stack">
      <p>{{ t('probeHub.details.checks', { n: counts.n, failed: counts.failed, value: formatPercent(availability(history)) }) }}</p>
      <section class="stack">
        <h3 class="probe-details__head">{{ t('probeHub.details.lastFailure') }}</h3>
        <p v-if="!lastFailure" class="muted">{{ t('probeHub.details.noFailure') }}</p>
        <template v-else>
          <p class="muted">{{ formatDateTime(lastFailure.ts, locale) }}</p>
          <!-- The reason comes from the probed service or the agent: text only. -->
          <p class="mono probe-details__reason" data-detail="last-failure">{{ lastFailure.detail || t('probeHub.details.noDetail') }}</p>
        </template>
      </section>
      <div v-if="charts" class="grid grid--charts">
        <MetricChart :title="t('probeHub.details.latency')" :series="charts.latency" unit="ms" />
        <MetricChart :title="t('probeHub.details.success')" :series="charts.success" unit="percent" :y-max="100" />
      </div>
    </div>
    <template #footer>
      <button type="button" class="btn btn--primary" @click="open = false">{{ t('p2common.actions.close') }}</button>
    </template>
  </AppDialog>
</template>

<style scoped>
.probe-details__head {
  margin: 0;
  font-size: var(--ovp-text-md);
}

.probe-details__reason {
  margin: 0;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
</style>
