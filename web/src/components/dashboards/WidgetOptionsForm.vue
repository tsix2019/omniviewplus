<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  COMMON_METRICS,
  MAX_CHART_DEVICES,
  validateWidget,
  type AlertListOptions,
  type ChartOptions,
  type DashboardWidget,
  type StatOptions,
  type StatusListOptions,
  type TextOptions,
} from '@/models/dashboards'
import { RANGES, type RangeKey } from '@/models/metrics'
import AppDialog from '@/components/Dialog.vue'
import { useOverviewStore } from '@/stores/overview'

// The phase 1 labels of the ranges (the same keys as its RangeSelect).
const RANGE_LABEL_KEYS: Record<RangeKey, string> = {
  '1h': 'range.h1',
  '6h': 'range.h6',
  '24h': 'range.h24',
  '7d': 'range.d7',
  '30d': 'range.d30',
  '1y': 'range.y1',
}

const open = defineModel<boolean>('open', { required: true })
const props = defineProps<{ widget: DashboardWidget | null; cols: number }>()
const emit = defineEmits<{ save: [widget: DashboardWidget] }>()
const { t } = useI18n()
const directory = useOverviewStore()

const draft = ref<DashboardWidget | null>(null)
const errors = ref<string[]>([])

watch(
  [open, () => props.widget],
  ([isOpen]) => {
    if (!isOpen) return
    draft.value = props.widget ? (JSON.parse(JSON.stringify(props.widget)) as DashboardWidget) : null
    errors.value = []
  },
  { immediate: true },
)
onMounted(() => void directory.ensureLoaded().catch(() => undefined))

const chart = computed(() => (draft.value?.type === 'chart' ? (draft.value.options as ChartOptions) : null))
const stat = computed(() => (draft.value?.type === 'stat' ? (draft.value.options as StatOptions) : null))
const statusList = computed(() => (draft.value?.type === 'status_list' ? (draft.value.options as StatusListOptions) : null))
const alertList = computed(() => (draft.value?.type === 'alert_list' ? (draft.value.options as AlertListOptions) : null))
const text = computed(() => (draft.value?.type === 'text' ? (draft.value.options as TextOptions) : null))

// Dashboards keep the ids of deleted devices. They stay listed (as #id) so
// the user sees them and can untick them; until the device list has loaded
// nothing counts as deleted.
function isDeleted(id: number): boolean {
  return directory.data !== null && !directory.devices.some((d) => d.id === id)
}
const staleChartDevices = computed(() =>
  props.widget?.type === 'chart' ? (props.widget.options as ChartOptions).devices.filter(isDeleted) : [],
)
const staleStatDevice = computed(() => (stat.value && stat.value.device >= 1 && isDeleted(stat.value.device) ? stat.value.device : null))

// atCap: a chart shows at most MAX_CHART_DEVICES devices; the boxes not yet
// ticked are disabled then, so nothing is dropped silently.
const atCap = computed(() => (chart.value?.devices.length ?? 0) >= MAX_CHART_DEVICES)

function toggleDevice(id: number, on: boolean): void {
  if (!chart.value) return
  const rest = chart.value.devices.filter((d) => d !== id)
  chart.value.devices = on ? [...rest, id] : rest
}

function save(): void {
  if (!draft.value) return
  errors.value = validateWidget(draft.value, props.cols)
  if (errors.value.length > 0) return
  emit('save', draft.value)
  open.value = false
}
</script>

<template>
  <AppDialog v-model:open="open" :title="t('dashboards.options.title')">
    <form v-if="draft" class="p2-form" @submit.prevent="save">
      <label class="p2-field p2-field--wide">
        <span>{{ t('dashboards.options.widgetTitle') }}</span>
        <input v-model="draft.title" class="input" maxlength="100" data-field="title" />
      </label>

      <template v-if="chart">
        <fieldset class="p2-field p2-field--wide">
          <legend>{{ t('dashboards.options.devices') }}</legend>
          <div class="row">
            <label v-for="d in directory.devices" :key="d.id" class="row">
              <input
                type="checkbox"
                :data-device="d.id"
                :checked="chart.devices.includes(d.id)"
                :disabled="atCap && !chart.devices.includes(d.id)"
                @change="toggleDevice(d.id, ($event.target as HTMLInputElement).checked)" />
              {{ d.name }}
            </label>
            <label v-for="id in staleChartDevices" :key="`stale-${id}`" class="row muted">
              <input
                type="checkbox"
                :data-device="id"
                :checked="chart.devices.includes(id)"
                :disabled="atCap && !chart.devices.includes(id)"
                @change="toggleDevice(id, ($event.target as HTMLInputElement).checked)" />
              {{ t('dashboards.widget.deletedDevice', { id }) }}
            </label>
          </div>
        </fieldset>
        <label class="p2-field">
          <span>{{ t('dashboards.options.metric') }}</span>
          <input v-model="chart.metric" class="input" list="dash-metrics" data-field="metric" />
        </label>
        <label class="p2-field">
          <span>{{ t('dashboards.options.label') }}</span>
          <input v-model="chart.label" class="input" maxlength="128" data-field="label" />
        </label>
        <label class="p2-field">
          <span>{{ t('dashboards.options.range') }}</span>
          <select v-model="chart.range" class="select" data-field="range">
            <option v-for="r in RANGES" :key="r" :value="r">{{ t(RANGE_LABEL_KEYS[r]) }}</option>
          </select>
        </label>
        <label class="p2-field">
          <span>{{ t('dashboards.options.stat') }}</span>
          <select v-model="chart.stat" class="select" data-field="stat">
            <option value="avg">{{ t('dashboards.options.stats.avg') }}</option>
            <option value="max">{{ t('dashboards.options.stats.max') }}</option>
          </select>
        </label>
      </template>

      <template v-else-if="stat">
        <label class="p2-field">
          <span>{{ t('dashboards.options.device') }}</span>
          <select v-model.number="stat.device" class="select" data-field="device">
            <option :value="0" disabled>{{ t('dashboards.options.chooseDevice') }}</option>
            <option v-for="d in directory.devices" :key="d.id" :value="d.id">{{ d.name }}</option>
            <option v-if="staleStatDevice !== null" :value="staleStatDevice">{{ t('dashboards.widget.deletedDevice', { id: staleStatDevice }) }}</option>
          </select>
        </label>
        <label class="p2-field">
          <span>{{ t('dashboards.options.metric') }}</span>
          <input v-model="stat.metric" class="input" list="dash-metrics" data-field="metric" />
        </label>
        <label class="p2-field">
          <span>{{ t('dashboards.options.label') }}</span>
          <input v-model="stat.label" class="input" maxlength="128" data-field="label" />
        </label>
      </template>

      <template v-else-if="statusList">
        <label class="p2-field">
          <span>{{ t('dashboards.options.group') }}</span>
          <select v-model="statusList.group" class="select" data-field="group">
            <option value="">{{ t('dashboards.options.allGroups') }}</option>
            <option v-for="g in directory.groups" :key="g" :value="g">{{ g }}</option>
            <option v-if="statusList.group !== '' && !directory.groups.includes(statusList.group)" :value="statusList.group">{{ statusList.group }}</option>
          </select>
        </label>
        <label class="p2-field">
          <span>{{ t('dashboards.options.show') }}</span>
          <select v-model="statusList.show" class="select" data-field="show">
            <option value="devices">{{ t('dashboards.options.shows.devices') }}</option>
            <option value="probes">{{ t('dashboards.options.shows.probes') }}</option>
          </select>
        </label>
      </template>

      <template v-else-if="alertList">
        <label class="p2-field">
          <span>{{ t('dashboards.options.state') }}</span>
          <select v-model="alertList.state" class="select" data-field="state">
            <option value="firing">{{ t('dashboards.options.states.firing') }}</option>
            <option value="resolved">{{ t('dashboards.options.states.resolved') }}</option>
            <option value="all">{{ t('dashboards.options.states.all') }}</option>
          </select>
        </label>
        <label class="p2-field">
          <span>{{ t('dashboards.options.limit') }}</span>
          <input v-model.number="alertList.limit" class="input" type="number" min="1" max="50" data-field="limit" />
        </label>
      </template>

      <label v-else-if="text" class="p2-field p2-field--wide">
        <span>{{ t('dashboards.options.text') }}</span>
        <textarea v-model="text.text" class="textarea" maxlength="4000" rows="6" data-field="text" />
      </label>

      <datalist id="dash-metrics">
        <option v-for="m in COMMON_METRICS" :key="m" :value="m" />
      </datalist>

      <ul v-if="errors.length > 0" class="p2-field--wide p2-error" role="alert">
        <li v-for="key in errors" :key="key">{{ t(key) }}</li>
      </ul>
    </form>
    <template #footer>
      <button type="button" class="btn" @click="open = false">{{ t('p2common.actions.cancel') }}</button>
      <button type="button" class="btn btn--primary" data-action="save" @click="save">{{ t('p2common.actions.save') }}</button>
    </template>
  </AppDialog>
</template>
