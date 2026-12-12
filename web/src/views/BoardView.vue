<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { apiFetch } from '@/api/client'
import { fetchAllSeries } from '@/api/metricsPages'
import type { MetricsResponse } from '@/api/types'
import DataTable from '@/components/DataTable.vue'
import GlassCard from '@/components/GlassCard.vue'
import MetricChart from '@/components/MetricChart.vue'
import RangeSelect from '@/components/RangeSelect.vue'
import type { Column, SortState } from '@/components/table'
import { errorText, notifyError } from '@/composables/useErrorText'
import { BOARD_METRICS, boardMetric, boardPath, boardQueryToRoute, boardSeries, parseBoardQuery, rankRows, type BoardQuery, type RankRow } from '@/models/board'
import { useOverviewStore } from '@/stores/overview'
import { DASH, formatValue } from '@/utils/format'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const overview = useOverviewStore()
const state = reactive<BoardQuery>(parseBoardQuery(route.query))
const resp = ref<MetricsResponse | null>(null)
const loading = ref(false)
const loadError = ref('')
// truncated: the board stopped at MAX_SERIES while the hub had more pages.
const truncated = ref(false)
const sort = ref<SortState | null>({ key: 'latest', dir: 'desc' })
let generation = 0
const metric = computed(() => boardMetric(state.metric))
const name = (id: number) => overview.deviceName(id)

// load fetches the board data, following the hub's pages up to MAX_SERIES.
async function load(): Promise<void> {
  const gen = ++generation
  loading.value = true
  try {
    const r = await fetchAllSeries(boardPath(metric.value, state.devices, state.range, Date.now()), (p) => apiFetch('GET', p))
    if (gen !== generation) return
    // A later page that failed leaves the pages before it on screen, with
    // both the error and the truncation notice.
    resp.value = r.resp
    truncated.value = r.truncated
    loadError.value = r.error === null ? '' : errorText(r.error)
    if (r.error !== null) notifyError(r.error)
  } catch (e) {
    if (gen !== generation) return
    resp.value = null
    truncated.value = false
    loadError.value = errorText(e)
    notifyError(e)
  } finally {
    if (gen === generation) loading.value = false
  }
}

watch(
  () => ({ ...state, devices: [...state.devices] }),
  (s) => {
    void router.replace({ query: boardQueryToRoute(s) })
    void load()
  },
  { deep: true },
)

let timer: ReturnType<typeof setInterval> | null = null
onMounted(() => {
  overview.ensureLoaded().catch(notifyError)
  void load()
  // A load still following its pages makes the tick wait for the next one,
  // so slow chains never pile up.
  timer = setInterval(() => {
    if (!loading.value) void load()
  }, 60_000)
})
onBeforeUnmount(() => {
  if (timer) clearInterval(timer)
})

const allDevices = computed({
  get: () => state.devices.length === 0,
  set: (v: boolean) => {
    if (v) state.devices = []
  },
})

function toggleDevice(id: number, on: boolean): void {
  state.devices = on ? [...state.devices, id] : state.devices.filter((d) => d !== id)
}

const series = computed(() => (resp.value ? boardSeries(resp.value, name) : []))
const rows = computed(() => (resp.value ? rankRows(resp.value, name) : []))
const columns = computed<Column<RankRow>[]>(() => [
  { key: 'name', label: t('board.device'), sortable: true },
  { key: 'label', label: t('board.label'), sortable: true },
  { key: 'latest', label: t('board.latest'), sortable: true, align: 'end', text: (r) => formatValue(metric.value.unit, r.latest) },
  { key: 'avg', label: t('board.avg'), sortable: true, align: 'end', text: (r) => formatValue(metric.value.unit, r.avg) },
  { key: 'max', label: t('board.max'), sortable: true, align: 'end', text: (r) => formatValue(metric.value.unit, r.max) },
])
</script>

<template>
  <div class="page">
    <header class="page__head">
      <div class="page__title">
        <h1>{{ t('board.title') }}</h1>
        <p class="muted">{{ t('board.subtitle') }}</p>
      </div>
      <RouterLink class="btn btn--sm" :to="{ name: 'dashboards' }">{{ t('dashboards.nav') }}</RouterLink>
    </header>

    <GlassCard>
      <div class="board__controls">
        <label class="stack board__metric">
          <span class="muted">{{ t('board.metricLabel') }}</span>
          <select v-model="state.metric" class="select">
            <option v-for="m in BOARD_METRICS" :key="m.metric" :value="m.metric">{{ t(`board.metric.${m.key}`) }}</option>
          </select>
        </label>
        <RangeSelect v-model="state.range" />
      </div>
      <fieldset class="board__devices">
        <legend class="muted">{{ t('board.devices') }}</legend>
        <label class="check"><input v-model="allDevices" type="checkbox" /> {{ t('board.allDevices') }}</label>
        <label v-for="d in overview.devices" :key="d.id" class="check">
          <input type="checkbox" :checked="state.devices.includes(d.id)" @change="toggleDevice(d.id, ($event.target as HTMLInputElement).checked)" />
          {{ d.name }}
        </label>
      </fieldset>
    </GlassCard>

    <GlassCard :title="t(`board.metric.${metric.key}`)">
      <p v-if="loadError" class="notice notice--crit" role="alert">{{ loadError }}</p>
      <p v-if="truncated" class="notice notice--warn" data-notice="truncated">{{ t('board.truncated', { n: resp?.series.length ?? 0 }) }}</p>
      <MetricChart v-if="resp || !loadError" :title="t(`board.metric.${metric.key}`)" :series="series" :unit="metric.unit" :y-max="metric.yMax" :height="360" :loading="loading" />
    </GlassCard>

    <GlassCard :title="t('board.ranking')" :padded="true">
      <DataTable v-model:sort="sort" :columns="columns" :rows="rows" :row-key="(r: RankRow) => r.key" :caption="t('board.ranking')" :empty-text="t('common.noData')">
        <template #cell-name="{ row }">
          <RouterLink class="link" :to="{ name: 'device', params: { id: row.device_id } }">{{ row.name }}</RouterLink>
        </template>
        <template #cell-label="{ row }">{{ row.label || DASH }}</template>
      </DataTable>
    </GlassCard>
  </div>
</template>

<style scoped>
.board__controls {
  display: flex;
  flex-wrap: wrap;
  align-items: flex-end;
  gap: var(--ovp-space-4);
}

.board__metric {
  gap: var(--ovp-space-1);
  min-width: 220px;
}

.board__devices {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(180px, 1fr));
  gap: var(--ovp-space-2);
  margin: 0;
  padding: var(--ovp-space-3) 0 0;
  border: 0;
  border-top: 1px solid var(--ovp-border);
}

.board__devices legend {
  padding: 0;
  margin-bottom: var(--ovp-space-2);
  font-size: var(--ovp-text-sm);
}
</style>
