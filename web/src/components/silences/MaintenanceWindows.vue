<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import HintBox from '@/components/p2/HintBox.vue'
import StatusPill from '@/components/StatusPill.vue'
import { silenceStateTone } from '@/components/tone'
import {
  emptyWindowForm,
  isRecurring,
  toSilenceInput,
  validateWindow,
  weekdayNames,
  windowSummary,
  WINDOW_SCOPES,
  type Silence,
  type WindowForm,
} from '@/models/maintenance'
import { silenceState } from '@/models/silences'
import { DASH, formatDateTime } from '@/utils/format'
import { pushToast } from '@/components/toast'
import GlassCard from '@/components/GlassCard.vue'
import AppDialog from '@/components/Dialog.vue'
import { errorText, notifyError } from '@/composables/useErrorText'
import { useNow } from '@/composables/useNow'
import { useSilenceScope } from '@/composables/useSilenceScope'
import { useAuthStore } from '@/stores/auth'
import { localTimeZone, timeZones } from '@/utils/timezones'
import { useOverviewStore } from '@/stores/overview'
import { useProbesStore } from '@/stores/probes'
import { useSettingsStore } from '@/stores/settings'
import { confirmAction } from '@/composables/useConfirm'

// MaintenanceWindows lists and creates recurring silences. The silences page
// loads the stores it reads (settings silences, overview, probes), so that
// one GET of the silences serves both of its tables.

const { t, locale } = useI18n()
const auth = useAuthStore()
const store = useSettingsStore()
const directory = useOverviewStore()
const probes = useProbesStore()
const scopeText = useSilenceScope()
const now = useNow()
const zones = timeZones()

const dialogOpen = ref(false)
const form = ref<WindowForm>(emptyWindowForm(localTimeZone()))
const errors = ref<string[]>([])
const serverError = ref('')
const saving = ref(false)

const canEdit = computed(() => auth.atLeast('operator'))
const dayNames = computed(() => weekdayNames(locale.value))
const windows = computed(() => store.silences.filter(isRecurring))

watch(
  () => form.value.scopeType,
  () => {
    form.value.scopeValue = ''
  },
)

function scheduleText(s: Silence): string {
  const w = windowSummary(s, locale.value)
  const days = w.days === null ? t('maintenance.everyDay') : w.days.join(', ')
  const night = w.overnight ? ` ${t('maintenance.nextDay')}` : ''
  return `${days} ${w.start}–${w.end}${night} (${s.tz})`
}

// The hub stores "now" for an empty start, which is also created_at; only a
// start chosen later than that is worth showing.
function validText(s: Silence): string {
  const from = s.starts_at > s.created_at ? formatDateTime(s.starts_at, locale.value) : ''
  const to = s.ends_at > 0 ? formatDateTime(s.ends_at, locale.value) : ''
  if (from === '' && to === '') return t('maintenance.always')
  if (to === '') return t('maintenance.since', { time: from })
  if (from === '') return t('maintenance.until2', { time: to })
  return t('maintenance.range', { from, to })
}

function stateText(s: Silence): string {
  const state = silenceState(s, now.value)
  if (state === 'ended') return t('silences.state.ended')
  return state === 'active' ? t('maintenance.inWindow') : t('maintenance.waiting')
}

function openDialog(): void {
  form.value = emptyWindowForm(localTimeZone())
  errors.value = []
  serverError.value = ''
  dialogOpen.value = true
}

function toggleDay(day: number, on: boolean): void {
  const rest = form.value.days.filter((d) => d !== day)
  form.value.days = on ? [...rest, day].sort((a, b) => a - b) : rest
}

async function save(): Promise<void> {
  errors.value = validateWindow(form.value, Date.now())
  if (errors.value.length > 0) return
  saving.value = true
  serverError.value = ''
  try {
    await store.createSilence(toSilenceInput(form.value))
    pushToast({ kind: 'success', message: t('maintenance.created') })
    dialogOpen.value = false
  } catch (err) {
    serverError.value = errorText(err)
  } finally {
    saving.value = false
  }
}

async function remove(s: Silence): Promise<void> {
  if (!(await confirmAction({ title: t('p2common.confirmTitle'), message: t('p2common.confirmDelete', { name: scheduleText(s) }), danger: true }))) return
  try {
    await store.deleteSilence(s.id)
    pushToast({ kind: 'success', message: t('p2common.deleted') })
  } catch (err) {
    notifyError(err)
  }
}
</script>

<template>
  <GlassCard :title="t('maintenance.title')">
    <template v-if="canEdit" #actions>
      <button type="button" class="btn btn--primary btn--sm" data-action="add" @click="openDialog">{{ t('maintenance.add') }}</button>
    </template>
    <p class="muted">{{ t('maintenance.intro') }}</p>
    <HintBox v-if="windows.length === 0 && store.silencesFailed" kind="error" />
    <p v-else-if="windows.length === 0" class="muted">{{ t('maintenance.empty') }}</p>
    <div v-else class="p2-table-wrap">
      <table class="p2-table">
        <caption class="sr-only">{{ t('maintenance.title') }}</caption>
        <thead>
          <tr>
            <th scope="col">{{ t('maintenance.col.scope') }}</th>
            <th scope="col">{{ t('maintenance.col.schedule') }}</th>
            <th scope="col">{{ t('maintenance.col.valid') }}</th>
            <th scope="col">{{ t('maintenance.col.reason') }}</th>
            <th scope="col">{{ t('maintenance.col.state') }}</th>
            <th v-if="canEdit" scope="col">{{ t('maintenance.col.actions') }}</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="s in windows" :key="s.id">
            <td>{{ scopeText(s) }}</td>
            <td>{{ scheduleText(s) }}</td>
            <td>{{ validText(s) }}</td>
            <td>{{ s.reason || DASH }}</td>
            <td>
              <StatusPill :tone="silenceStateTone(silenceState(s, now))">{{ stateText(s) }}</StatusPill>
            </td>
            <td v-if="canEdit">
              <button type="button" class="btn btn--sm btn--danger" data-action="delete" @click="remove(s)">{{ t('p2common.actions.delete') }}</button>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <AppDialog v-model:open="dialogOpen" :title="t('maintenance.dialogTitle')">
      <form class="p2-form" novalidate @submit.prevent="save">
        <label class="p2-field">
          <span>{{ t('maintenance.col.scope') }}</span>
          <select v-model="form.scopeType" class="select" data-field="scopeType">
            <option v-for="s in WINDOW_SCOPES" :key="s" :value="s">{{ t(`maintenance.scope.${s}`) }}</option>
          </select>
        </label>
        <label v-if="form.scopeType !== 'global'" class="p2-field">
          <span>{{ t('maintenance.scopeValue') }}</span>
          <select v-model="form.scopeValue" class="select" data-field="scopeValue">
            <template v-if="form.scopeType === 'group'">
              <option v-for="g in directory.groups" :key="g" :value="g">{{ g }}</option>
            </template>
            <template v-else-if="form.scopeType === 'device'">
              <option v-for="d in directory.devices" :key="d.id" :value="String(d.id)">{{ d.name }}</option>
            </template>
            <template v-else>
              <option v-for="p in probes.items" :key="p.id" :value="String(p.id)">{{ p.name }}</option>
            </template>
          </select>
        </label>
        <fieldset class="p2-field p2-field--wide">
          <legend>{{ t('maintenance.recur.label') }}</legend>
          <label class="check"><input v-model="form.recur" type="radio" value="weekly" data-field="recur-weekly" /> {{ t('maintenance.recur.weekly') }}</label>
          <label class="check"><input v-model="form.recur" type="radio" value="daily" data-field="recur-daily" /> {{ t('maintenance.recur.daily') }}</label>
        </fieldset>
        <fieldset v-if="form.recur === 'weekly'" class="p2-field p2-field--wide">
          <legend>{{ t('maintenance.days') }}</legend>
          <div class="row">
            <label v-for="(name, day) in dayNames" :key="day" class="check">
              <input
                type="checkbox"
                :data-day="day"
                :checked="form.days.includes(day)"
                @change="toggleDay(day, ($event.target as HTMLInputElement).checked)"
              />
              {{ name }}
            </label>
          </div>
        </fieldset>
        <label class="p2-field">
          <span>{{ t('maintenance.start') }}</span>
          <input v-model="form.start" class="input" type="time" data-field="start" />
        </label>
        <label class="p2-field">
          <span>{{ t('maintenance.duration') }}</span>
          <input v-model.number="form.durationMin" class="input" type="number" min="1" max="1440" data-field="duration" />
        </label>
        <label class="p2-field">
          <span>{{ t('maintenance.tz') }}</span>
          <input v-model="form.tz" class="input" list="maintenance-zones" maxlength="64" autocomplete="off" data-field="tz" />
          <datalist id="maintenance-zones">
            <option v-for="z in zones" :key="z" :value="z" />
          </datalist>
          <small>{{ t('maintenance.tzHint') }}</small>
        </label>
        <label class="p2-field">
          <span>{{ t('maintenance.from') }}</span>
          <input v-model="form.from" class="input" type="datetime-local" data-field="from" />
        </label>
        <label class="p2-field">
          <span>{{ t('maintenance.until') }}</span>
          <input v-model="form.until" class="input" type="datetime-local" data-field="until" />
        </label>
        <label class="p2-field p2-field--wide">
          <span>{{ t('maintenance.reason') }}</span>
          <input v-model="form.reason" class="input" maxlength="200" data-field="reason" />
        </label>
        <ul v-if="errors.length > 0 || serverError !== ''" class="p2-field--wide p2-error" role="alert">
          <li v-for="key in errors" :key="key">{{ t(key) }}</li>
          <li v-if="serverError !== ''">{{ serverError }}</li>
        </ul>
      </form>
      <template #footer>
        <button type="button" class="btn" @click="dialogOpen = false">{{ t('p2common.actions.cancel') }}</button>
        <button type="button" class="btn btn--primary" data-action="save" :disabled="saving" @click="save">{{ t('p2common.actions.save') }}</button>
      </template>
    </AppDialog>
  </GlassCard>
</template>
