<script setup lang="ts">
import { computed, onMounted, ref, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import GlassCard from '@/components/GlassCard.vue'
import { errorText } from '@/composables/useErrorText'
import {
  EXPIRY_DAYS,
  fmtFixed,
  FORECAST_DAYS,
  formatChange,
  formatDay,
  formatDayTime,
  formatPct,
  formatReportBytes,
  LOW_AVAILABILITY,
  periodLabel,
  reportHistory,
  zoneOf,
  type ReportDoc,
} from '@/models/reports'
import { DASH } from '@/utils/format'

// The stored reports of one report. Notifications link here as
// /settings/reports/<id>/history?period=<period_start>; the router passes
// both as props. The texts follow the panel's language (the email used the
// report's own), the numbers are formatted as in the email.
const props = defineProps<{ id: number; period?: number | null }>()
const { t } = useI18n()
const pickId = useId()

const docs = ref<ReportDoc[]>([])
const selected = ref<number | null>(null)
const loading = ref(true)
const loadError = ref('')
const periodMissing = ref(false)

const doc = computed<ReportDoc | null>(() => docs.value.find((d) => d.period_start === selected.value) ?? null)

onMounted(async () => {
  try {
    docs.value = await reportHistory(props.id)
    const wanted = props.period == null ? undefined : docs.value.find((d) => d.period_start === props.period)
    periodMissing.value = props.period != null && wanted === undefined && docs.value.length > 0
    selected.value = (wanted ?? docs.value[0])?.period_start ?? null
  } catch (err) {
    loadError.value = errorText(err)
  } finally {
    loading.value = false
  }
})

function onPick(): void {
  periodMissing.value = false
}

function days(v: number): string {
  const s = fmtFixed(v, 1)
  return s === DASH ? DASH : t('reports.doc.days', { n: s })
}

function scopeText(d: ReportDoc): string {
  if (d.scope_type === 'group') return t('reports.scopeGroup', { name: d.scope_name })
  if (d.scope_type === 'device') return t('reports.scopeDevice', { name: d.scope_name })
  return t('reports.scopeType.global')
}

const RESOURCE_KEYS = ['cpu', 'mem', 'disk'] as const
</script>

<template>
  <GlassCard :title="t('reports.historyTitle')">
    <template #actions>
      <RouterLink class="btn btn--sm btn--ghost" :to="{ name: 'settings-reports' }">{{ t('reports.back') }}</RouterLink>
    </template>

    <p v-if="loading" class="muted" role="status">{{ t('common.loading') }}</p>
    <p v-else-if="loadError" class="notice notice--crit" role="alert">{{ loadError }}</p>
    <p v-else-if="docs.length === 0" class="muted" data-test="history-empty">{{ t('reports.historyEmpty') }}</p>
    <template v-else>
      <div class="history__pick">
        <label :for="pickId">{{ t('reports.pick') }}</label>
        <select :id="pickId" v-model.number="selected" class="select" data-test="history-select" @change="onPick">
          <option v-for="d in docs" :key="d.period_start" :value="d.period_start">{{ periodLabel(d) }}</option>
        </select>
      </div>
      <p v-if="periodMissing" class="notice notice--warn" role="status" data-test="history-missing">{{ t('reports.periodMissing') }}</p>

      <article v-if="doc" class="history" data-test="history-doc">
        <header>
          <h3 class="history__title">{{ t('reports.docTitle', { kind: t(`reports.period.${doc.period}`), name: doc.name }) }}</h3>
          <p class="muted">
            {{ periodLabel(doc) }} ({{ zoneOf(doc.tz) }}) · {{ scopeText(doc) }} · {{ t('reports.devices', { n: doc.device_count }) }}
          </p>
          <p class="muted">{{ t('reports.generated', { time: formatDayTime(doc.generated_at, doc.tz), tz: zoneOf(doc.tz) }) }}</p>
        </header>

        <section>
          <h4>{{ t('reports.doc.availability') }}</h4>
          <div v-if="doc.availability.length > 0" class="p2-table-wrap">
            <table class="p2-table" data-test="history-availability">
              <thead>
                <tr>
                  <th scope="col">{{ t('reports.doc.device') }}</th>
                  <th scope="col" class="p2-num">{{ t('reports.doc.availability') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="a in doc.availability" :key="a.device_id">
                  <td>{{ a.device_name }}</td>
                  <td class="p2-num" :class="{ history__low: a.percent < LOW_AVAILABILITY }">{{ formatPct(a.percent, 2) }}</td>
                </tr>
              </tbody>
            </table>
          </div>
          <p v-else class="muted">{{ t('reports.doc.availabilityNone') }}</p>
        </section>

        <section>
          <h4>{{ t('reports.doc.alerts') }}</h4>
          <p data-test="history-alerts">
            {{ t('reports.doc.alertCounts', { total: doc.alerts.total, critical: doc.alerts.critical, warning: doc.alerts.warning, info: doc.alerts.info }) }}
          </p>
          <div v-if="doc.alerts.top_devices.length > 0" class="p2-table-wrap">
            <table class="p2-table">
              <caption class="history__caption">{{ t('reports.doc.topDevices') }}</caption>
              <thead>
                <tr>
                  <th scope="col">{{ t('reports.doc.device') }}</th>
                  <th scope="col" class="p2-num">{{ t('reports.doc.total') }}</th>
                  <th scope="col" class="p2-num">{{ t('reports.doc.critical') }}</th>
                  <th scope="col" class="p2-num">{{ t('reports.doc.warning') }}</th>
                  <th scope="col" class="p2-num">{{ t('reports.doc.info') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="a in doc.alerts.top_devices" :key="a.device_id">
                  <td>{{ a.device_name }}</td>
                  <td class="p2-num">{{ a.total }}</td>
                  <td class="p2-num">{{ a.critical }}</td>
                  <td class="p2-num">{{ a.warning }}</td>
                  <td class="p2-num">{{ a.info }}</td>
                </tr>
              </tbody>
            </table>
          </div>
        </section>

        <section>
          <h4>{{ t('reports.doc.resources') }}</h4>
          <template v-if="doc.resources.length > 0">
            <div class="p2-table-wrap">
              <table class="p2-table" data-test="history-resources">
                <thead>
                  <tr>
                    <th scope="col" rowspan="2">{{ t('reports.doc.device') }}</th>
                    <th v-for="k in RESOURCE_KEYS" :key="k" scope="colgroup" colspan="3" class="history__group">{{ t(`reports.doc.${k}`) }}</th>
                  </tr>
                  <tr>
                    <template v-for="k in RESOURCE_KEYS" :key="k">
                      <th scope="col" class="p2-num">{{ t('reports.doc.avg') }}</th>
                      <th scope="col" class="p2-num">{{ t('reports.doc.peak') }}</th>
                      <th scope="col" class="p2-num">{{ t('reports.doc.change') }}</th>
                    </template>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="r in doc.resources" :key="r.device_id">
                    <td>{{ r.device_name }}</td>
                    <template v-for="k in RESOURCE_KEYS" :key="k">
                      <td class="p2-num">{{ formatPct(r[k].avg, 1) }}</td>
                      <td class="p2-num">{{ formatPct(r[k].peak, 1) }}</td>
                      <td class="p2-num muted">{{ formatChange(r[k].avg_change) }}</td>
                    </template>
                  </tr>
                </tbody>
              </table>
            </div>
            <p class="muted history__note">{{ t('reports.doc.resourcesNote') }}</p>
          </template>
          <p v-else class="muted">{{ t('reports.doc.none') }}</p>
        </section>

        <section>
          <h4>{{ t('reports.doc.forecasts', { days: FORECAST_DAYS }) }}</h4>
          <div v-if="doc.disk_forecasts.length > 0" class="p2-table-wrap">
            <table class="p2-table" data-test="history-forecasts">
              <thead>
                <tr>
                  <th scope="col">{{ t('reports.doc.device') }}</th>
                  <th scope="col">{{ t('reports.doc.mount') }}</th>
                  <th scope="col" class="p2-num">{{ t('reports.doc.daysLeft') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="f in doc.disk_forecasts" :key="`${f.device_id}:${f.mount}`">
                  <td>{{ f.device_name }}</td>
                  <td class="mono">{{ f.mount }}</td>
                  <td class="p2-num history__low">{{ days(f.days) }}</td>
                </tr>
              </tbody>
            </table>
          </div>
          <p v-else class="muted">{{ t('reports.doc.none') }}</p>
        </section>

        <section>
          <h4>{{ t('reports.doc.expiring', { days: EXPIRY_DAYS }) }}</h4>
          <div v-if="doc.expiring.length > 0" class="p2-table-wrap">
            <table class="p2-table" data-test="history-expiring">
              <thead>
                <tr>
                  <th scope="col">{{ t('reports.doc.name') }}</th>
                  <th scope="col">{{ t('reports.doc.kind') }}</th>
                  <th scope="col">{{ t('reports.doc.device') }}</th>
                  <th scope="col" class="p2-num">{{ t('reports.doc.daysLeft') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="e in doc.expiring" :key="e.probe_id">
                  <td>{{ e.name }}</td>
                  <td>{{ e.kind === 'domain' ? t('reports.doc.kindDomain') : t('reports.doc.kindTls') }}</td>
                  <td>{{ e.device_id === 0 ? t('reports.doc.hub') : e.device_name }}</td>
                  <td class="p2-num">{{ days(e.days_left) }}</td>
                </tr>
              </tbody>
            </table>
          </div>
          <p v-else class="muted">{{ t('reports.doc.none') }}</p>
        </section>

        <section>
          <h4>{{ t('reports.doc.traffic') }}</h4>
          <div v-if="doc.traffic.length > 0" class="p2-table-wrap">
            <table class="p2-table" data-test="history-traffic">
              <thead>
                <tr>
                  <th scope="col">{{ t('reports.doc.device') }}</th>
                  <th scope="col">{{ t('reports.doc.cycleStart') }}</th>
                  <th scope="col" class="p2-num">{{ t('reports.doc.used') }}</th>
                  <th scope="col" class="p2-num">{{ t('reports.doc.quota') }}</th>
                  <th scope="col" class="p2-num">{{ t('reports.doc.share') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="tr in doc.traffic" :key="tr.device_id">
                  <td>{{ tr.device_name }}</td>
                  <td>{{ formatDay(tr.cycle_start, doc.tz) }}</td>
                  <td class="p2-num">{{ formatReportBytes(tr.used_bytes) }}</td>
                  <td class="p2-num">{{ tr.quota_bytes > 0 ? formatReportBytes(tr.quota_bytes) : t('reports.doc.noQuota') }}</td>
                  <td class="p2-num">{{ formatPct(tr.percent, 1) }}</td>
                </tr>
              </tbody>
            </table>
          </div>
          <p v-else class="muted">{{ t('reports.doc.none') }}</p>
        </section>
      </article>
    </template>
  </GlassCard>
</template>

<style scoped>
.history__pick {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--ovp-space-2);
}

.history__pick .select {
  width: auto;
}

.history {
  display: flex;
  flex-direction: column;
  gap: var(--ovp-space-5);
}

.history section {
  display: flex;
  flex-direction: column;
  gap: var(--ovp-space-2);
}

.history__title {
  font-size: var(--ovp-text-lg);
}

.history__group {
  text-align: center;
}

.history__caption {
  text-align: start;
  font-weight: var(--ovp-weight-medium);
  padding-bottom: var(--ovp-space-1);
}

.history__low {
  color: var(--ovp-crit);
  font-weight: var(--ovp-weight-medium);
}

.history__note {
  font-size: var(--ovp-text-xs);
}
</style>
