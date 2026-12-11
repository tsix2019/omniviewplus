<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Role, Schemas, User } from '@/api/types'
import { errorText } from '@/composables/useErrorText'
import { useFieldErrors } from '@/composables/useFieldErrors'
import { ROLES } from '@/models/roles'
import { hasErrors, type FormErrors } from '@/models/validation'
import { useSettingsStore } from '@/stores/settings'
import Dialog from '../Dialog.vue'
import FormField from '../FormField.vue'
import { pushToast } from '../toast'

const props = defineProps<{ open: boolean; user: User | null }>()
const emit = defineEmits<{ 'update:open': [value: boolean] }>()
const { t } = useI18n()
const fe = useFieldErrors()
const store = useSettingsStore()
const form = reactive({ username: '', password: '', role: 'viewer' as Role, disabled: false })
const tried = ref(false)
const busy = ref(false)
const error = ref('')

function validate(): FormErrors<'username' | 'password'> {
  const e: FormErrors<'username' | 'password'> = {}
  if (!props.user && !/^[A-Za-z0-9_.-]{1,64}$/.test(form.username)) e.username = { key: 'setup.usernameInvalid' }
  if ((!props.user || form.password !== '') && (form.password.length < 10 || form.password.length > 256)) e.password = { key: 'validation.passwordLength' }
  return e
}
const errors = computed(() => (tried.value ? validate() : {}))

watch(
  () => props.open,
  (open) => {
    if (!open) {
      // Do not keep an initial or reset password after the dialog closes.
      Object.assign(form, { username: '', password: '', role: 'viewer', disabled: false })
      tried.value = false
      busy.value = false
      error.value = ''
      return
    }
    Object.assign(form, { username: props.user?.username ?? '', password: '', role: props.user?.role ?? 'viewer', disabled: props.user?.disabled ?? false })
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
  try {
    if (props.user) {
      const patch: Schemas['PatchUserRequest'] = {}
      if (form.role !== props.user.role) patch.role = form.role
      if (form.disabled !== props.user.disabled) patch.disabled = form.disabled
      if (form.password !== '') patch.password = form.password
      if (Object.keys(patch).length > 0) await store.patchUser(props.user.id, patch)
    } else {
      await store.createUser({ username: form.username, password: form.password, role: form.role })
    }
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
  <Dialog :open="open" :title="user ? t('users.edit', { name: user.username }) : t('users.add')" @update:open="(v) => emit('update:open', v)">
    <form id="user-form" class="stack" novalidate @submit.prevent="submit">
      <FormField v-if="!user" v-slot="f" :label="t('users.username')" :error="fe(errors.username)" required>
        <input :id="f.id" v-model="form.username" class="input" autocomplete="off" autocapitalize="off" :aria-describedby="f.describedby" :aria-invalid="f.invalid" />
      </FormField>
      <FormField v-slot="f" :label="t('users.role')">
        <select :id="f.id" v-model="form.role" class="select">
          <option v-for="r in ROLES" :key="r" :value="r">{{ t(`roles.${r}`) }}</option>
        </select>
      </FormField>
      <FormField
        v-slot="f"
        :label="user ? t('users.resetPassword') : t('users.initialPassword')"
        :hint="user ? t('users.resetHint') : t('users.initialHint')"
        :error="fe(errors.password)"
        :required="!user"
      >
        <input :id="f.id" v-model="form.password" class="input" type="password" autocomplete="new-password" :aria-describedby="f.describedby" :aria-invalid="f.invalid" />
      </FormField>
      <label v-if="user" class="check"><input v-model="form.disabled" type="checkbox" /> {{ t('users.disabled') }}</label>
      <p v-if="error" class="notice notice--crit" role="alert">{{ error }}</p>
    </form>
    <template #footer>
      <button type="button" class="btn" @click="emit('update:open', false)">{{ t('common.cancel') }}</button>
      <button type="submit" form="user-form" class="btn btn--primary" :disabled="busy">{{ t('common.save') }}</button>
    </template>
  </Dialog>
</template>
