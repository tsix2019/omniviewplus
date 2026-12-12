<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { DEFAULT_ESCALATION_SEC, MAX_ESCALATION_MIN, validMinutes } from '@/models/escalation'

const afterSec = defineModel<number>('afterSec', { required: true })
const channelIds = defineModel<number[]>('channelIds', { required: true })
// invalid is true while the delay text is not 1-10080 minutes; the form
// must not save then. afterSec always holds a value the hub accepts, so
// clearing the input never turns escalation off.
const invalid = defineModel<boolean>('invalid', { default: false })
defineProps<{ channels: Array<{ id: number; name: string }> }>()
const { t } = useI18n()

const MIN_SEC = 60
const MAX_SEC = MAX_ESCALATION_MIN * 60

const enabled = ref(afterSec.value > 0)
// The API also accepts delays that are not whole minutes. Such a delay is
// shown floored, with a note, and is kept as it is until the user edits it.
const storedSeconds = afterSec.value > 0 && afterSec.value % 60 !== 0 ? afterSec.value : 0
const text = ref(String(Math.max(1, Math.floor((afterSec.value > 0 ? afterSec.value : DEFAULT_ESCALATION_SEC) / 60))))
const edited = ref(false)
const delayError = computed(() => enabled.value && !validMinutes(text.value))

watch(
  delayError,
  (bad) => {
    invalid.value = bad
  },
  { immediate: true },
)

function toggle(on: boolean): void {
  edited.value = true
  enabled.value = on
  if (on) {
    text.value = String(DEFAULT_ESCALATION_SEC / 60)
    afterSec.value = DEFAULT_ESCALATION_SEC
  } else {
    afterSec.value = 0
    channelIds.value = []
  }
}

function setMinutes(raw: string): void {
  edited.value = true
  text.value = raw
  const n = Number(raw.trim())
  const sec = Number.isFinite(n) ? Math.round(n * 60) : MIN_SEC
  afterSec.value = Math.min(MAX_SEC, Math.max(MIN_SEC, sec))
}

function toggleChannel(id: number, on: boolean): void {
  const rest = channelIds.value.filter((c) => c !== id)
  channelIds.value = on ? [...rest, id] : rest
}
</script>

<template>
  <fieldset class="escalation">
    <legend>{{ t('escalation.title') }}</legend>
    <label class="check">
      <input type="checkbox" data-field="escalate" :checked="enabled" @change="toggle(($event.target as HTMLInputElement).checked)" />
      {{ t('escalation.enable') }}
    </label>
    <template v-if="enabled">
      <label class="p2-field">
        <span>{{ t('escalation.delay') }}</span>
        <input
          class="input"
          type="number"
          inputmode="numeric"
          min="1"
          :max="MAX_ESCALATION_MIN"
          data-field="escalate-delay"
          :value="text"
          :aria-invalid="delayError"
          @input="setMinutes(($event.target as HTMLInputElement).value)"
        />
      </label>
      <small v-if="storedSeconds > 0 && !edited">{{ t('escalation.secondsNote', { n: storedSeconds }) }}</small>
      <p v-if="delayError" class="p2-error" role="alert">{{ t('escalation.errors.delay') }}</p>
      <div class="p2-field">
        <span>{{ t('escalation.channels') }}</span>
        <div class="row">
          <label v-for="c in channels" :key="c.id" class="check">
            <input
              type="checkbox"
              :data-channel="c.id"
              :checked="channelIds.includes(c.id)"
              @change="toggleChannel(c.id, ($event.target as HTMLInputElement).checked)"
            />
            {{ c.name }}
          </label>
        </div>
        <small>{{ t('escalation.channelsHelp') }}</small>
      </div>
    </template>
  </fieldset>
</template>

<style scoped>
.escalation {
  display: flex;
  flex-direction: column;
  gap: var(--ovp-space-2);
  margin: 0;
  padding: var(--ovp-space-3);
  border: 1px solid var(--ovp-border);
  border-radius: var(--ovp-radius-md);
}

.escalation legend {
  padding: 0 var(--ovp-space-1);
  font-size: var(--ovp-text-sm);
  font-weight: var(--ovp-weight-medium);
}

.escalation .row {
  flex-wrap: wrap;
}
</style>
