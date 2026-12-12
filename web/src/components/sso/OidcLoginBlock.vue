<script setup lang="ts">
import { computed, onMounted, ref, useId, useTemplateRef } from 'vue'
import { useI18n } from 'vue-i18n'
import { apiFetch } from '@/api/client'
import { oidcErrorKey, oidcStartUrl, type AuthProviders } from '@/models/sso'

const props = withDefaults(
  defineProps<{ oidcError: string | null; redirect?: string; hideOidc?: boolean; navigate?: (url: string) => void }>(),
  {
    redirect: '/',
    hideOidc: false,
    navigate: (url: string) => window.location.assign(url),
  },
)
const { t } = useI18n()
const providers = ref<AuthProviders | null>(null)
const passwordId = useId()
const passwordBox = useTemplateRef<HTMLElement>('password')
// With password sign-in limited to admins, the form is folded behind a
// disclosure button. The form itself always stays in the same element, so
// the providers arriving never re-mounts it or takes the focus away.
const showPassword = ref(false)
const oidcOn = computed(() => providers.value?.oidc.enabled === true)
const adminOnly = computed(() => oidcOn.value && providers.value?.password_admin_only === true)

onMounted(async () => {
  try {
    // A public page: a failure here must not reach the global error routing.
    providers.value = await apiFetch<AuthProviders>('GET', '/api/v1/auth/providers', undefined, { silent: true })
  } catch {
    providers.value = null // keep the plain password form
  }
  // Someone already typing in the form keeps it open.
  if (passwordBox.value?.contains(document.activeElement)) showPassword.value = true
})

// start leaves the SPA for the hub's same-origin start URL, which answers
// with a redirect to the provider (a fetch cannot follow it).
function start(): void {
  props.navigate(oidcStartUrl(props.redirect))
}
</script>

<template>
  <div class="sso-login">
    <p v-if="oidcError" class="notice notice--crit" role="alert">{{ t(oidcErrorKey(oidcError)) }}</p>
    <button v-if="oidcOn && !hideOidc" type="button" class="btn btn--primary sso-login__button" data-action="oidc" @click="start">
      {{ providers?.oidc.label || t('sso.login.button') }}
    </button>
    <button
      v-if="adminOnly"
      type="button"
      class="btn btn--ghost sso-login__admin"
      data-action="admin-password"
      :aria-expanded="showPassword || hideOidc ? 'true' : 'false'"
      :aria-controls="passwordId"
      @click="showPassword = !showPassword"
    >
      {{ t('sso.login.adminOnly') }}
    </button>
    <p v-else-if="oidcOn && !hideOidc" class="sso-login__or muted">{{ t('sso.login.or') }}</p>
    <div :id="passwordId" ref="password" :hidden="adminOnly && !showPassword && !hideOidc">
      <slot />
    </div>
  </div>
</template>

<style scoped>
.sso-login {
  display: flex;
  flex-direction: column;
  gap: var(--ovp-space-3);
}

.sso-login__button {
  width: 100%;
}

.sso-login__or {
  text-align: center;
  margin: 0;
}

.sso-login__admin {
  align-self: center;
  color: var(--ovp-text-2);
}
</style>
