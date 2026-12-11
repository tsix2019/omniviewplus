<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { errorText } from '@/composables/useErrorText'
import { useFieldErrors } from '@/composables/useFieldErrors'
import { SCOPE_TYPES } from '@/models/rules'
import { emptySilenceForm, formToSilenceInput, SILENCE_DURATIONS, validateSilenceForm, type SilenceForm } from '@/models/silences'
import { hasErrors } from '@/models/validation'
import { useOverviewStore } from '@/stores/overview'
import { useSettingsStore } from '@/stores/settings'
import Dialog from '../Dialog.vue'
import FormField from '../FormField.vue'
import { pushToast } from '../toast'

const props = defineProps<{ open: boolean }>()
const emit = defineEmits<{ 'update:open': [value: boolean] }>()
const { t } = useI18n()
const fe = useFieldErrors()
const store = useSettingsStore()
const overview = useOverviewStore()
const form = reactive<SilenceForm>(emptySilenceForm(Date.now()))
const tried = ref(false)
const busy = ref(false)
const error = ref('')
const errors = computed(() => (tried.value ? validateSilenceForm(form, Date.now()) : {}))

watch(
  () => props.open,
  (open) => {
    if (!open) return
    Object.assign(form, emptySilenceForm(Date.now()))
    tried.value = false
    error.value = ''
  },
)

async function submit(): Promise<void> {
  if (busy.value) return
  tried.value = true
  error.value = ''
  const now = Date.now()
  if (hasErrors(validateSilenceForm(form, now))) return
  busy.value = true
  try {
    await store.createSilence(formToSilenceInput(form, now))
    pushToast({ kind: 'success', message: t('common.saved') })
    emit('update:open', false)
  } catch (e) {
    error.value = errorText(e)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <Dialog :open="open" :title="t('silences.add')" @update:open="(v) => emit('update:open', v)">
    <form id="silence-form" class="stack" novalidate @submit.prevent="submit">
      <FormField v-slot="f" :label="t('rules.scope.label')">
        <select :id="f.id" v-model="form.scope_type" class="select" @change="form.scope_value = ''">
          <option v-for="s in SCOPE_TYPES" :key="s" :value="s">{{ t(`rules.scope.${s}`) }}</option>
        </select>
      </FormField>
      <FormField v-if="form.scope_type === 'group'" v-slot="f" :label="t('rules.scope.group')" :error="fe(errors.scope_value)" required>
        <select :id="f.id" v-model="form.scope_value" class="select" :aria-describedby="f.describedby" :aria-invalid="f.invalid">
          <option v-for="g in overview.groups" :key="g" :value="g">{{ g }}</option>
        </select>
      </FormField>
      <FormField v-else-if="form.scope_type === 'device'" v-slot="f" :label="t('rules.scope.device')" :error="fe(errors.scope_value)" required>
        <select :id="f.id" v-model="form.scope_value" class="select" :aria-describedby="f.describedby" :aria-invalid="f.invalid">
          <option v-for="d in overview.devices" :key="d.id" :value="String(d.id)">{{ d.name }}</option>
        </select>
      </FormField>
      <label class="check"><input v-model="form.startNow" type="checkbox" /> {{ t('silences.startNow') }}</label>
      <FormField v-if="!form.startNow" v-slot="f" :label="t('silences.startsAt')" :error="fe(errors.startsAt)" required>
        <input :id="f.id" v-model="form.startsAt" class="input" type="datetime-local" :aria-describedby="f.describedby" :aria-invalid="f.invalid" />
      </FormField>
      <FormField v-slot="f" :label="t('silences.duration')">
        <select :id="f.id" v-model="form.duration" class="select">
          <option v-for="d in SILENCE_DURATIONS" :key="d" :value="d">{{ t(`silences.durations.${d === 'custom' ? 'custom' : `d${d}`}`) }}</option>
        </select>
      </FormField>
      <FormField v-if="form.duration === 'custom'" v-slot="f" :label="t('silences.endsAt')" :error="fe(errors.endsAt)" required>
        <input :id="f.id" v-model="form.endsAt" class="input" type="datetime-local" :aria-describedby="f.describedby" :aria-invalid="f.invalid" />
      </FormField>
      <p v-else-if="errors.endsAt" class="notice notice--crit">{{ fe(errors.endsAt) }}</p>
      <FormField v-slot="f" :label="t('silences.reason')" :error="fe(errors.reason)">
        <input :id="f.id" v-model="form.reason" class="input" :aria-describedby="f.describedby" :aria-invalid="f.invalid" />
      </FormField>
      <p v-if="error" class="notice notice--crit" role="alert">{{ error }}</p>
    </form>
    <template #footer>
      <button type="button" class="btn" @click="emit('update:open', false)">{{ t('common.cancel') }}</button>
      <button type="submit" form="silence-form" class="btn btn--primary" :disabled="busy">{{ t('silences.create') }}</button>
    </template>
  </Dialog>
</template>
