<script setup lang="ts">
import { computed, nextTick, reactive, ref, useTemplateRef } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { ApiError } from '@/api/client'
import FormField from '@/components/FormField.vue'
import AuthFrame from '@/components/layout/AuthFrame.vue'
import OidcLoginBlock from '@/components/sso/OidcLoginBlock.vue'
import { errorText } from '@/composables/useErrorText'
import { safeRedirect } from '@/models/guard'
import { PASSWORD_LOGIN_DISABLED, readOidcQuery } from '@/models/sso'
import { useAuthStore } from '@/stores/auth'

const { t } = useI18n()
const auth = useAuthStore()
const route = useRoute()
const router = useRouter()
// The ?oidc_error= notice is about the last single sign-on attempt; once a
// password attempt starts, only that attempt's error is shown.
const oidcDismissed = ref(false)
const oidcError = computed(() => (oidcDismissed.value ? null : readOidcQuery(route.query).error))
const redirect = computed(() => safeRedirect(route.query.redirect))
const form = reactive({ username: '', password: '', totp: '' })
const step = ref<'password' | 'totp'>('password')
const error = ref('')
const busy = ref(false)
const codeInput = useTemplateRef<HTMLInputElement>('code')

async function submit(): Promise<void> {
  error.value = ''
  oidcDismissed.value = true
  busy.value = true
  try {
    const result = await auth.login(form.username.trim(), form.password, step.value === 'totp' ? form.totp.trim() : undefined)
    if (result === 'totp_required') {
      step.value = 'totp'
      await nextTick()
      codeInput.value?.focus()
      return
    }
    await router.replace(redirect.value)
  } catch (e) {
    error.value = errorText(e)
    if (e instanceof ApiError && e.code === 'invalid_totp') form.totp = ''
    // The refusal comes after the code was accepted, so that code is used up:
    // go back to the first step, where single sign-on is offered again.
    if (e instanceof ApiError && e.code === PASSWORD_LOGIN_DISABLED && step.value === 'totp') {
      step.value = 'password'
      form.password = ''
      form.totp = ''
    }
  } finally {
    busy.value = false
  }
}

function restart(): void {
  step.value = 'password'
  form.password = ''
  form.totp = ''
  error.value = ''
}
</script>

<template>
  <AuthFrame :title="step === 'password' ? t('login.title') : t('login.totpTitle')" :subtitle="step === 'totp' ? t('login.totpHint') : ''">
    <OidcLoginBlock :oidc-error="oidcError" :redirect="redirect" :hide-oidc="step === 'totp'">
      <form class="stack" novalidate @submit.prevent="submit">
        <template v-if="step === 'password'">
          <FormField v-slot="f" :label="t('login.username')" required>
            <input :id="f.id" v-model="form.username" class="input" autocomplete="username" autocapitalize="off" spellcheck="false" required />
          </FormField>
          <FormField v-slot="f" :label="t('login.password')" required>
            <input :id="f.id" v-model="form.password" class="input" type="password" autocomplete="current-password" required />
          </FormField>
        </template>
        <FormField v-else v-slot="f" :label="t('login.code')" required>
          <input
            :id="f.id"
            ref="code"
            v-model="form.totp"
            class="input mono"
            autocomplete="one-time-code"
            autocapitalize="off"
            spellcheck="false"
            required
          />
        </FormField>
        <p v-if="error" class="notice notice--crit" role="alert">{{ error }}</p>
        <button type="submit" class="btn btn--primary" :disabled="busy">
          {{ step === 'password' ? t('login.submit') : t('login.verify') }}
        </button>
        <button v-if="step === 'totp'" type="button" class="btn btn--ghost" @click="restart">{{ t('login.otherAccount') }}</button>
      </form>
    </OidcLoginBlock>
  </AuthFrame>
</template>
