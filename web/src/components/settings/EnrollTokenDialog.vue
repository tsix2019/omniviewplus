<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Schemas } from '@/api/types'
import { errorText } from '@/composables/useErrorText'
import { useFieldErrors } from '@/composables/useFieldErrors'
import { hasErrors, intInRange, maxLength, required, type FormErrors } from '@/models/validation'
import { useSettingsStore } from '@/stores/settings'
import Dialog from '../Dialog.vue'
import FormField from '../FormField.vue'

const props = defineProps<{ open: boolean; groups: string[] }>()
const emit = defineEmits<{ 'update:open': [value: boolean]; created: [value: Schemas['EnrollTokenCreated']] }>()
const { t } = useI18n()
const fe = useFieldErrors()
const store = useSettingsStore()
const form = reactive({ name: '', group: '', days: '30', maxUses: '0' })
const tried = ref(false)
const busy = ref(false)
const error = ref('')

type Field = 'name' | 'group' | 'days' | 'maxUses'
function validate(): FormErrors<Field> {
  const e: FormErrors<Field> = {}
  const name = required(form.name) ?? maxLength(form.name.trim(), 64)
  if (name) e.name = name
  const group = maxLength(form.group.trim(), 64)
  if (group) e.group = group
  const days = intInRange(form.days, 0, 3650)
  if (days) e.days = days
  const uses = intInRange(form.maxUses, 0, 100000)
  if (uses) e.maxUses = uses
  return e
}
const errors = computed(() => (tried.value ? validate() : {}))

watch(
  () => props.open,
  (open) => {
    if (!open) return
    Object.assign(form, { name: '', group: '', days: '30', maxUses: '0' })
    tried.value = false
    error.value = ''
  },
)

async function submit(): Promise<void> {
  if (busy.value) return
  tried.value = true
  error.value = ''
  if (hasErrors(validate())) return
  busy.value = true
  const days = Number(form.days)
  try {
    const created = await store.createEnrollToken({
      name: form.name.trim(),
      group: form.group.trim(),
      expires_at: days > 0 ? Date.now() + days * 86_400_000 : null,
      max_uses: Number(form.maxUses),
    })
    emit('created', created)
    emit('update:open', false)
  } catch (e) {
    error.value = errorText(e)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <Dialog :open="open" :title="t('settings.enroll.add')" @update:open="(v) => emit('update:open', v)">
    <form id="enroll-form" class="stack" novalidate @submit.prevent="submit">
      <FormField v-slot="f" :label="t('settings.enroll.name')" :error="fe(errors.name)" required>
        <input :id="f.id" v-model="form.name" class="input" :aria-describedby="f.describedby" :aria-invalid="f.invalid" />
      </FormField>
      <FormField v-slot="f" :label="t('settings.devices.group')" :hint="t('settings.enroll.groupHint')" :error="fe(errors.group)">
        <input :id="f.id" v-model="form.group" class="input" list="enroll-groups" :aria-describedby="f.describedby" :aria-invalid="f.invalid" />
        <datalist id="enroll-groups">
          <option v-for="g in groups" :key="g" :value="g" />
        </datalist>
      </FormField>
      <FormField v-slot="f" :label="t('settings.enroll.days')" :hint="t('settings.enroll.daysHint')" :error="fe(errors.days)">
        <input :id="f.id" v-model="form.days" class="input" inputmode="numeric" :aria-describedby="f.describedby" :aria-invalid="f.invalid" />
      </FormField>
      <FormField v-slot="f" :label="t('settings.enroll.maxUses')" :hint="t('settings.enroll.maxUsesHint')" :error="fe(errors.maxUses)">
        <input :id="f.id" v-model="form.maxUses" class="input" inputmode="numeric" :aria-describedby="f.describedby" :aria-invalid="f.invalid" />
      </FormField>
      <p v-if="error" class="notice notice--crit" role="alert">{{ error }}</p>
    </form>
    <template #footer>
      <button type="button" class="btn" @click="emit('update:open', false)">{{ t('common.cancel') }}</button>
      <button type="submit" form="enroll-form" class="btn btn--primary" :disabled="busy">{{ t('settings.enroll.create') }}</button>
    </template>
  </Dialog>
</template>
