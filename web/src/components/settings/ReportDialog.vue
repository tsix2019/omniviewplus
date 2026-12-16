<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Channel } from '@/api/types'
import AppDialog from '@/components/Dialog.vue'
import FormField from '@/components/FormField.vue'
import { pushToast } from '@/components/toast'
import { errorText } from '@/composables/useErrorText'
import {
  createReport,
  emptyForm,
  formFromReport,
  isReportLocale,
  needsChannelChoice,
  PERIODS,
  REPORT_LOCALE_LABEL_KEYS,
  REPORT_LOCALES,
  REPORT_SCOPES,
  toInput,
  updateReport,
  validateForm,
  weekdayNames,
  type FormError,
  type Report,
  type ReportForm,
} from '@/models/reports'
import { useOverviewStore } from '@/stores/overview'
import { localTimeZone, timeZones } from '@/utils/timezones'

// ReportDialog creates a report (report null) or replaces a stored one.
const open = defineModel<boolean>('open', { required: true })
const props = defineProps<{ report: Report | null; channels: Channel[] }>()
const emit = defineEmits<{ saved: [report: Report] }>()

const { t, locale } = useI18n()
const directory = useOverviewStore()
const zones = timeZones()

const form = ref<ReportForm>(emptyForm(localTimeZone(), locale.value))
const tried = ref(false)
const serverError = ref('')
const saving = ref(false)

watch(
  open,
  (isOpen) => {
    if (!isOpen) return
    form.value = props.report ? formFromReport(props.report) : emptyForm(localTimeZone(), locale.value)
    tried.value = false
    serverError.value = ''
  },
  { immediate: true },
)

const errors = computed<FormError[]>(() => (tried.value ? validateForm(form.value) : []))
function fe(e: FormError): string {
  return errors.value.includes(e) ? t(`reports.errors.${e}`) : ''
}

const dayNames = computed(() => weekdayNames(locale.value))

// The phone app never receives reports (decision P5-f) and the hub refuses a
// list of app channels only, so app channels are not offered; one a stored
// report already names stays listed so that it can be unchecked.
const offered = computed(() => props.channels.filter((c) => c.type !== 'app' || form.value.channelIds.includes(c.id)))

// A language the hub knows but this panel does not stays selectable.
const localeOptions = computed(() => {
  const list: string[] = [...REPORT_LOCALES]
  if (!list.includes(form.value.locale)) list.push(form.value.locale)
  return list.map((l) => ({ value: l, label: isReportLocale(l) ? t(REPORT_LOCALE_LABEL_KEYS[l]) : l }))
})

// Without an enabled email or chat channel the report reaches nobody.
const anyEnabled = computed(() => props.channels.some((c) => c.type !== 'app' && c.enabled))

const askChannels = computed(() => form.value.enabled && form.value.channelsRequired && form.value.channelIds.length === 0)

function onScopeType(): void {
  form.value.scopeValue = ''
}

function toggleChannel(id: number, on: boolean): void {
  const rest = form.value.channelIds.filter((x) => x !== id)
  form.value.channelIds = on ? [...rest, id] : rest
}

async function save(): Promise<void> {
  tried.value = true
  if (validateForm(form.value).length > 0 || needsChannelChoice(form.value)) return
  saving.value = true
  serverError.value = ''
  try {
    const input = toInput(form.value)
    const saved = props.report ? await updateReport(props.report.id, input) : await createReport(input)
    pushToast({ kind: 'success', message: t('reports.saved') })
    emit('saved', saved)
    open.value = false
  } catch (err) {
    serverError.value = errorText(err)
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <AppDialog v-model:open="open" size="lg" :title="report ? t('reports.editTitle') : t('reports.new')">
    <form id="report-form" class="stack" novalidate @submit.prevent="save">
      <FormField v-slot="f" :label="t('reports.field.name')" :error="fe('name')" required>
        <input :id="f.id" v-model="form.name" class="input" autocomplete="off" data-field="name" :aria-describedby="f.describedby" :aria-invalid="f.invalid" />
      </FormField>

      <div class="grid report__two">
        <FormField v-slot="f" :label="t('reports.field.period')" :hint="t('reports.help.period')">
          <select :id="f.id" v-model="form.period" class="select" data-field="period" :aria-describedby="f.describedby">
            <option v-for="p in PERIODS" :key="p" :value="p">{{ t(`reports.period.${p}`) }}</option>
          </select>
        </FormField>
        <FormField v-if="form.period === 'weekly'" v-slot="f" :label="t('reports.field.weekday')" :error="fe('weekday')">
          <select :id="f.id" v-model.number="form.sendWeekday" class="select" data-field="weekday" :aria-describedby="f.describedby" :aria-invalid="f.invalid">
            <option v-for="(name, i) in dayNames" :key="i" :value="i + 1">{{ name }}</option>
          </select>
        </FormField>
        <FormField v-else v-slot="f" :label="t('reports.field.day')" :hint="t('reports.help.day')" :error="fe('day')">
          <input :id="f.id" v-model.number="form.sendDay" class="input" type="number" min="1" max="28" step="1" data-field="day" :aria-describedby="f.describedby" :aria-invalid="f.invalid" />
        </FormField>
      </div>

      <div class="grid report__two">
        <FormField v-slot="f" :label="t('reports.field.time')" :error="fe('time')">
          <input :id="f.id" v-model="form.time" class="input" type="time" step="60" data-field="time" :aria-describedby="f.describedby" :aria-invalid="f.invalid" />
        </FormField>
        <FormField v-slot="f" :label="t('reports.field.tz')" :hint="t('reports.help.tz')" :error="fe('tz')">
          <input
            :id="f.id"
            v-model="form.tz"
            class="input"
            list="report-zones"
            maxlength="64"
            autocomplete="off"
            data-field="tz"
            :aria-describedby="f.describedby"
            :aria-invalid="f.invalid"
          />
          <datalist id="report-zones">
            <option v-for="z in zones" :key="z" :value="z" />
          </datalist>
        </FormField>
      </div>

      <div class="grid report__two">
        <FormField v-slot="f" :label="t('reports.field.scope')">
          <select :id="f.id" v-model="form.scopeType" class="select" data-field="scopeType" @change="onScopeType">
            <option v-for="s in REPORT_SCOPES" :key="s" :value="s">{{ t(`reports.scopeType.${s}`) }}</option>
          </select>
        </FormField>
        <FormField v-if="form.scopeType === 'group'" v-slot="f" :label="t('reports.field.group')" :error="fe('scope')" required>
          <select :id="f.id" v-model="form.scopeValue" class="select" data-field="scopeValue" :aria-describedby="f.describedby" :aria-invalid="f.invalid">
            <option v-for="g in directory.groups" :key="g" :value="g">{{ g }}</option>
          </select>
        </FormField>
        <FormField v-else-if="form.scopeType === 'device'" v-slot="f" :label="t('reports.field.device')" :error="fe('scope')" required>
          <select :id="f.id" v-model="form.scopeValue" class="select" data-field="scopeValue" :aria-describedby="f.describedby" :aria-invalid="f.invalid">
            <option v-for="d in directory.devices" :key="d.id" :value="String(d.id)">{{ d.name }}</option>
          </select>
        </FormField>
      </div>

      <fieldset class="report__channels">
        <legend>{{ t('reports.field.channels') }}</legend>
        <p class="muted report__hint">{{ t('reports.help.channels') }}</p>
        <p v-if="!anyEnabled" class="notice notice--warn" data-test="no-channels">{{ t('reports.help.noChannels') }}</p>
        <label v-for="c in offered" :key="c.id" class="check">
          <input
            type="checkbox"
            :checked="form.channelIds.includes(c.id)"
            :data-channel="c.id"
            @change="toggleChannel(c.id, ($event.target as HTMLInputElement).checked)"
          />
          {{ c.name }} <span class="tag">{{ t(`channels.type.${c.type}`) }}</span>
          <span v-if="!c.enabled" class="tag">{{ t('reports.channelDisabled') }}</span>
        </label>
        <template v-if="askChannels">
          <p class="notice notice--warn" data-test="channels-required">{{ t('reports.channelsRequired') }}</p>
          <label class="check">
            <input v-model="form.allChannels" type="checkbox" data-field="allChannels" />
            {{ t('reports.allChannelsConfirm') }}
          </label>
        </template>
        <p v-if="fe('channels')" class="p2-error" role="alert">{{ fe('channels') }}</p>
      </fieldset>

      <div class="grid report__two">
        <FormField v-slot="f" :label="t('reports.field.locale')" :hint="t('reports.help.locale')">
          <select :id="f.id" v-model="form.locale" class="select" data-field="locale" :aria-describedby="f.describedby">
            <option v-for="o in localeOptions" :key="o.value" :value="o.value">{{ o.label }}</option>
          </select>
        </FormField>
      </div>

      <div>
        <label class="check"><input v-model="form.enabled" type="checkbox" data-field="enabled" /> {{ t('reports.field.enabled') }}</label>
        <p class="muted report__hint">{{ t('reports.help.enabled') }}</p>
      </div>

      <p v-if="serverError" class="notice notice--crit" role="alert">{{ serverError }}</p>
    </form>
    <template #footer>
      <button type="button" class="btn" @click="open = false">{{ t('common.cancel') }}</button>
      <button type="submit" form="report-form" class="btn btn--primary" data-action="save" :disabled="saving">{{ t('common.save') }}</button>
    </template>
  </AppDialog>
</template>

<style scoped>
.report__two {
  grid-template-columns: repeat(auto-fit, minmax(200px, 1fr));
}

.report__channels {
  display: flex;
  flex-direction: column;
  gap: var(--ovp-space-2);
  margin: 0;
  padding: var(--ovp-space-3);
  border: 1px solid var(--ovp-border);
  border-radius: var(--ovp-radius-md);
}

.report__channels legend {
  padding: 0 var(--ovp-space-1);
  font-size: var(--ovp-text-sm);
  font-weight: var(--ovp-weight-medium);
}

.report__hint {
  font-size: var(--ovp-text-xs);
}
</style>
