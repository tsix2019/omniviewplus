<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { DeviceSummary, Schemas } from '@/api/types'
import { errorText } from '@/composables/useErrorText'
import { useFieldErrors } from '@/composables/useFieldErrors'
import { hasErrors, maxLength, required, type FormErrors } from '@/models/validation'
import { useSettingsStore } from '@/stores/settings'
import Dialog from '../Dialog.vue'
import FormField from '../FormField.vue'
import { pushToast } from '../toast'

const props = defineProps<{ open: boolean; device: DeviceSummary | null; groups: string[] }>()
const emit = defineEmits<{ 'update:open': [value: boolean]; created: [value: Schemas['DeviceCreated']]; saved: [] }>()
const { t } = useI18n()
const fe = useFieldErrors()
const store = useSettingsStore()
const form = reactive({ name: '', group: '', note: '' })
const tried = ref(false)
const busy = ref(false)
const error = ref('')

function validate(): FormErrors<'name' | 'group' | 'note'> {
  const e: FormErrors<'name' | 'group' | 'note'> = {}
  const name = required(form.name) ?? maxLength(form.name.trim(), 64)
  if (name) e.name = name
  const group = maxLength(form.group.trim(), 64)
  if (group) e.group = group
  const note = maxLength(form.note, 512)
  if (note) e.note = note
  return e
}
const errors = computed(() => (tried.value ? validate() : {}))

watch(
  () => props.open,
  (open) => {
    if (!open) return
    form.name = props.device?.name ?? ''
    form.group = props.device?.group ?? ''
    form.note = props.device?.note ?? ''
    tried.value = false
    error.value = ''
  },
  { immediate: true },
)

async function submit(): Promise<void> {
  if (busy.value) return
  tried.value = true
  error.value = ''
  if (hasErrors(validate())) return
  busy.value = true
  const body = { name: form.name.trim(), group: form.group.trim(), note: form.note }
  try {
    if (props.device) {
      await store.patchDevice(props.device.id, body)
      pushToast({ kind: 'success', message: t('common.saved') })
      emit('saved')
    } else {
      emit('created', await store.createDevice(body))
    }
    emit('update:open', false)
  } catch (e) {
    error.value = errorText(e)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <Dialog :open="open" :title="device ? t('settings.devices.edit') : t('settings.devices.add')" @update:open="(v) => emit('update:open', v)">
    <form id="device-form" class="stack" novalidate @submit.prevent="submit">
      <FormField v-slot="f" :label="t('settings.devices.name')" :error="fe(errors.name)" required>
        <input :id="f.id" v-model="form.name" class="input" :aria-describedby="f.describedby" :aria-invalid="f.invalid" />
      </FormField>
      <FormField v-slot="f" :label="t('settings.devices.group')" :hint="t('settings.devices.groupHint')" :error="fe(errors.group)">
        <input :id="f.id" v-model="form.group" class="input" list="device-groups" :aria-describedby="f.describedby" :aria-invalid="f.invalid" />
        <datalist id="device-groups">
          <option v-for="g in groups" :key="g" :value="g" />
        </datalist>
      </FormField>
      <FormField v-slot="f" :label="t('settings.devices.note')" :error="fe(errors.note)">
        <textarea :id="f.id" v-model="form.note" class="textarea" rows="2" :aria-describedby="f.describedby" :aria-invalid="f.invalid" />
      </FormField>
      <p v-if="error" class="notice notice--crit" role="alert">{{ error }}</p>
    </form>
    <template #footer>
      <button type="button" class="btn" @click="emit('update:open', false)">{{ t('common.cancel') }}</button>
      <button type="submit" form="device-form" class="btn btn--primary" :disabled="busy">{{ device ? t('common.save') : t('settings.devices.create') }}</button>
    </template>
  </Dialog>
</template>
