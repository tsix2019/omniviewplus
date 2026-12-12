<script setup lang="ts">
import { onMounted, ref } from 'vue'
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

onMounted(async () => {
  try {
    // A public page: a failure here must not reach the global error routing.
    providers.value = await apiFetch<AuthProviders>('GET', '/api/v1/auth/providers', undefined, { silent: true })
  } catch {
    providers.value = null // keep the plain password form
  }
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
    <template v-if="providers?.oidc.enabled">
      <button v-if="!hideOidc" type="button" class="btn btn--primary sso-login__button" data-action="oidc" @click="start">
        {{ providers.oidc.label || t('sso.login.button') }}
      </button>
      <details v-if="providers.password_admin_only" class="sso-login__admin">
        <summary>{{ t('sso.login.adminOnly') }}</summary>
        <slot />
      </details>
      <template v-else>
        <p v-if="!hideOidc" class="sso-login__or muted" role="separator">{{ t('sso.login.or') }}</p>
        <slot />
      </template>
    </template>
    <slot v-else />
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

.sso-login__admin summary {
  cursor: pointer;
  color: var(--ovp-text-2);
  margin-bottom: var(--ovp-space-3);
}
</style>
