<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ANOMALY_DIRECTIONS, directionOf, validateAnomaly, withDirection, type AnomalyFields, type Direction } from '@/models/anomalyRule'
import FormField from '../FormField.vue'

// The fields of an anomaly rule: sensitivity, duration (in minutes here,
// seconds in the model) and direction. It sends no requests.
const model = defineModel<AnomalyFields>({ required: true })
const { t } = useI18n()

// An empty input is NaN, which validateAnomaly refuses.
function parse(text: string): number {
  return text.trim() === '' ? Number.NaN : Number(text.trim())
}

// The inputs keep what the user typed; the model holds the parsed values.
const sensitivity = ref(String(model.value.threshold))
const minutes = ref(String(model.value.duration_sec / 60))

watch(
  () => model.value.threshold,
  (v) => {
    if (!Number.isNaN(v) && !Object.is(parse(sensitivity.value), v)) sensitivity.value = String(v)
  },
)
watch(
  () => model.value.duration_sec,
  (v) => {
    if (!Number.isNaN(v) && Math.round(parse(minutes.value) * 60) !== v) minutes.value = String(v / 60)
  },
)

const errors = computed(() => validateAnomaly(model.value))
const direction = computed(() => directionOf(model.value))

function setSensitivity(text: string): void {
  sensitivity.value = text
  model.value = { ...model.value, threshold: parse(text) }
}

function setMinutes(text: string): void {
  minutes.value = text
  model.value = { ...model.value, duration_sec: Math.round(parse(text) * 60) }
}

function setDirection(d: string): void {
  model.value = withDirection(model.value, d as Direction)
}
</script>

<template>
  <div class="stack anomaly">
    <div class="notice notice--info anomaly__about" role="note" data-test="anomaly-about">
      <p>{{ t('anomaly.explain') }}</p>
      <p>{{ t('anomaly.historyHint') }}</p>
      <p>{{ t('anomaly.floorHint') }}</p>
    </div>
    <div class="grid anomaly__fields">
      <FormField
        v-slot="f"
        :label="t('anomaly.sensitivity')"
        :hint="t('anomaly.sensitivityHelp')"
        :error="errors.includes('threshold') ? t('anomaly.sensitivityInvalid') : ''"
        required
      >
        <input
          :id="f.id"
          class="input"
          type="number"
          inputmode="decimal"
          min="1"
          max="10"
          step="any"
          data-field="anomaly-sensitivity"
          :value="sensitivity"
          :aria-describedby="f.describedby"
          :aria-invalid="f.invalid"
          @input="setSensitivity(($event.target as HTMLInputElement).value)"
        />
      </FormField>
      <FormField
        v-slot="f"
        :label="t('anomaly.duration')"
        :hint="t('anomaly.durationHelp')"
        :error="errors.includes('duration') ? t('anomaly.durationInvalid') : ''"
        required
      >
        <input
          :id="f.id"
          class="input"
          type="number"
          inputmode="decimal"
          min="1"
          max="1440"
          step="any"
          data-field="anomaly-duration"
          :value="minutes"
          :aria-describedby="f.describedby"
          :aria-invalid="f.invalid"
          @input="setMinutes(($event.target as HTMLInputElement).value)"
        />
      </FormField>
      <FormField v-slot="f" :label="t('anomaly.direction')">
        <select :id="f.id" class="select" data-field="anomaly-direction" :value="direction" @change="setDirection(($event.target as HTMLSelectElement).value)">
          <option v-for="d in ANOMALY_DIRECTIONS" :key="d" :value="d">{{ t(`anomaly.directions.${d}`) }}</option>
        </select>
      </FormField>
    </div>
  </div>
</template>

<style scoped>
.anomaly__about {
  display: flex;
  flex-direction: column;
  gap: var(--ovp-space-1);
  font-size: var(--ovp-text-sm);
}

.anomaly__about p {
  margin: 0;
}

.anomaly__fields {
  grid-template-columns: repeat(auto-fit, minmax(160px, 1fr));
}
</style>
