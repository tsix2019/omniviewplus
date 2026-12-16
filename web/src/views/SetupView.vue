<script setup lang="ts">
import { computed, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import FormField from '@/components/FormField.vue'
import AuthFrame from '@/components/layout/AuthFrame.vue'
import { errorText } from '@/composables/useErrorText'
import { isLocale } from '@/i18n'
import { useAuthStore } from '@/stores/auth'

const USERNAME = /^[A-Za-z0-9_.-]{1,64}$/

const { t, locale } = useI18n()
const auth = useAuthStore()
const router = useRouter()
const step = ref<1 | 2>(1)
const form = reactive({ code: '', username: 'admin', password: '', confirm: '' })
const tried = ref(false)
const error = ref('')
const busy = ref(false)

const errors = computed(() => ({
  code: form.code.trim() !== '' ? '' : t('setup.codeRequired'),
  username: USERNAME.test(form.username) ? '' : t('setup.usernameInvalid'),
  password: form.password.length >= 10 ? '' : t('validation.passwordLength'),
  confirm: form.confirm === form.password ? '' : t('validation.passwordMismatch'),
}))
const shown = computed(() => (tried.value ? errors.value : { code: '', username: '', password: '', confirm: '' }))

async function submit(): Promise<void> {
  tried.value = true
  error.value = ''
  if (Object.values(errors.value).some((e) => e !== '')) return
  busy.value = true
  try {
    await auth.setup({
      username: form.username,
      password: form.password,
      locale: isLocale(locale.value) ? locale.value : 'en',
      setup_code: form.code.trim(),
    })
    await router.replace({ name: 'overview' })
  } catch (e) {
    error.value = errorText(e)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <AuthFrame :title="step === 1 ? t('setup.welcomeTitle') : t('setup.adminTitle')" :subtitle="t('setup.step', { n: step, total: 2 })">
    <div v-if="step === 1" class="stack">
      <p>{{ t('setup.welcomeBody') }}</p>
      <p class="muted">{{ t('setup.languageHint') }}</p>
      <button type="button" class="btn btn--primary" @click="step = 2">{{ t('common.next') }}</button>
    </div>
    <form v-else class="stack" novalidate @submit.prevent="submit">
      <FormField v-slot="f" :label="t('setup.code')" :hint="t('setup.codeHint')" :error="shown.code" required>
        <input
          :id="f.id"
          v-model="form.code"
          class="input setup__code"
          name="setup_code"
          autocomplete="off"
          autocapitalize="characters"
          spellcheck="false"
          placeholder="XXXX-XXXX-XXXX"
          :aria-describedby="f.describedby"
          :aria-invalid="f.invalid"
        />
      </FormField>
      <FormField v-slot="f" :label="t('setup.username')" :error="shown.username" required>
        <input
          :id="f.id"
          v-model="form.username"
          class="input"
          autocomplete="username"
          autocapitalize="off"
          spellcheck="false"
          :aria-describedby="f.describedby"
          :aria-invalid="f.invalid"
        />
      </FormField>
      <FormField v-slot="f" :label="t('setup.password')" :hint="t('validation.passwordLength')" :error="shown.password" required>
        <input
          :id="f.id"
          v-model="form.password"
          class="input"
          type="password"
          autocomplete="new-password"
          :aria-describedby="f.describedby"
          :aria-invalid="f.invalid"
        />
      </FormField>
      <FormField v-slot="f" :label="t('setup.confirm')" :error="shown.confirm" required>
        <input
          :id="f.id"
          v-model="form.confirm"
          class="input"
          type="password"
          autocomplete="new-password"
          :aria-describedby="f.describedby"
          :aria-invalid="f.invalid"
        />
      </FormField>
      <p v-if="error" class="notice notice--crit" role="alert">{{ error }}</p>
      <div class="row setup__actions">
        <button type="button" class="btn" @click="step = 1">{{ t('common.back') }}</button>
        <button type="submit" class="btn btn--primary" :disabled="busy">{{ t('setup.create') }}</button>
      </div>
    </form>
  </AuthFrame>
</template>

<style scoped>
.setup__actions {
  justify-content: space-between;
}

.setup__code {
  font-family: var(--ovp-font-mono);
}
</style>
