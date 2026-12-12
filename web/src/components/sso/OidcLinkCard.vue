<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ApiError, apiFetch } from '@/api/client'
import Dialog from '@/components/Dialog.vue'
import FormField from '@/components/FormField.vue'
import GlassCard from '@/components/GlassCard.vue'
import StatusPill from '@/components/StatusPill.vue'
import { pushToast } from '@/components/toast'
import { confirmAction } from '@/composables/useConfirm'
import { errorText } from '@/composables/useErrorText'
import { isNavigableUrl, oidcErrorKey, PASSWORD_LOGIN_DISABLED, type MyOIDCLink } from '@/models/sso'
import { useAuthStore } from '@/stores/auth'

const props = withDefaults(defineProps<{ oidcError: string | null; linked: boolean; navigate?: (url: string) => void }>(), {
  navigate: (url: string) => window.location.assign(url),
})
const { t } = useI18n()
const auth = useAuthStore()

const state = ref<MyOIDCLink | null>(null)
const error = ref(props.oidcError ? t(oidcErrorKey(props.oidcError, 'account')) : '')
const busy = ref(false)
// A stored link of an earlier issuer (D21): it signs in nobody but can be removed.
const dormant = computed(() => state.value !== null && !state.value.linked && state.value.can_unlink)
// The stored user can be stale (two-step turned on in another tab): once the
// hub answers invalid_totp, the code field stays.
const codeAsked = ref(false)
const needsCode = computed(() => auth.user?.totp_enabled === true || codeAsked.value)

// The password and code live only in this dialog's local state, never in a store.
const dialog = reactive({ open: false, password: '', code: '', busy: false, error: '' })
watch(
  () => dialog.open,
  (open) => {
    if (!open) Object.assign(dialog, { password: '', code: '', error: '' })
  },
)
const canSubmit = computed(() => !dialog.busy && dialog.password !== '' && (!needsCode.value || dialog.code.trim() !== ''))

// Unlink refusals read better with the reason they block.
const UNLINK_TEXT: Record<string, string> = {
  no_password: 'sso.account.noPassword',
  [PASSWORD_LOGIN_DISABLED]: 'sso.account.passwordLoginDisabled',
}

onMounted(async () => {
  try {
    state.value = await apiFetch<MyOIDCLink>('GET', '/api/v1/me/oidc')
  } catch {
    state.value = null
  }
})

function openLink(): void {
  error.value = ''
  Object.assign(dialog, { open: true, password: '', code: '', error: '' })
}

async function link(): Promise<void> {
  if (!canSubmit.value) return
  dialog.busy = true
  dialog.error = ''
  const body: { current_password: string; totp?: string } = { current_password: dialog.password }
  if (needsCode.value) body.totp = dialog.code.trim()
  try {
    const res = await apiFetch<{ redirect_url: string }>('POST', '/api/v1/me/oidc/link', body)
    // Closed while the request ran: the user cancelled, so stay on the page.
    if (!dialog.open) return
    if (!isNavigableUrl(res.redirect_url)) {
      dialog.error = t('sso.errors.unknown')
      return
    }
    dialog.open = false
    props.navigate(res.redirect_url)
  } catch (err) {
    if (!dialog.open) return
    dialog.error = errorText(err)
    if (err instanceof ApiError && err.code === 'invalid_totp') {
      dialog.code = ''
      codeAsked.value = true
    }
  } finally {
    dialog.busy = false
  }
}

async function unlink(): Promise<void> {
  const old = dormant.value
  const ok = await confirmAction({
    title: old ? t('sso.account.removeOld') : t('sso.account.unlink'),
    message: old ? t('sso.account.confirmRemoveOld') : t('sso.account.confirmUnlink'),
    confirmLabel: old ? t('sso.account.removeOld') : t('sso.account.unlink'),
    danger: true,
  })
  if (!ok) return
  busy.value = true
  error.value = ''
  try {
    state.value = await apiFetch<MyOIDCLink>('DELETE', '/api/v1/me/oidc')
    pushToast({ kind: 'success', message: old ? t('sso.account.removedOld') : t('sso.account.unlinked') })
  } catch (err) {
    const key = err instanceof ApiError ? UNLINK_TEXT[err.code] : undefined
    error.value = key ? t(key) : errorText(err)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <GlassCard v-if="state?.enabled" :title="t('sso.account.title')">
    <template #actions>
      <StatusPill :tone="state.linked ? 'ok' : 'muted'">{{ state.linked ? t('sso.account.linked') : t('sso.account.notLinked') }}</StatusPill>
    </template>
    <p class="muted">{{ t('sso.account.help') }}</p>
    <p class="muted">{{ t('sso.account.mfaNote') }}</p>
    <p v-if="linked && state.linked" class="notice notice--info" role="status">{{ t('sso.account.linkedNow') }}</p>
    <p v-if="dormant" class="notice notice--warn">{{ t('sso.account.dormant') }}</p>
    <p v-if="error !== ''" class="notice notice--crit" role="alert">{{ error }}</p>
    <div class="row">
      <button v-if="!state.linked" type="button" class="btn btn--primary" data-action="link" :disabled="busy" @click="openLink">
        {{ t('sso.account.link') }}
      </button>
      <button v-if="dormant" type="button" class="btn btn--ghost" data-action="remove-old" :disabled="busy" @click="unlink">
        {{ t('sso.account.removeOld') }}
      </button>
      <button v-if="state.linked && state.can_unlink" type="button" class="btn btn--danger" data-action="unlink" :disabled="busy" @click="unlink">
        {{ t('sso.account.unlink') }}
      </button>
      <span v-if="state.linked && !state.can_unlink" class="muted">{{ t('sso.account.cannotUnlink') }}</span>
    </div>

    <Dialog v-model:open="dialog.open" :title="t('sso.account.linkTitle')">
      <form id="oidc-link-form" class="stack" novalidate @submit.prevent="link">
        <p class="muted">{{ t('sso.account.linkExplain') }}</p>
        <FormField v-slot="f" :label="t('account.currentPassword')" required>
          <input :id="f.id" v-model="dialog.password" class="input" type="password" autocomplete="current-password" :aria-describedby="f.describedby" />
        </FormField>
        <FormField v-if="needsCode" v-slot="f" :label="t('login.code')" :hint="t('login.totpHint')" required>
          <input
            :id="f.id"
            v-model="dialog.code"
            class="input mono"
            autocomplete="one-time-code"
            autocapitalize="off"
            spellcheck="false"
            :aria-describedby="f.describedby"
          />
        </FormField>
        <p v-if="dialog.error" class="notice notice--crit" role="alert">{{ dialog.error }}</p>
      </form>
      <template #footer>
        <button type="button" class="btn" @click="dialog.open = false">{{ t('common.cancel') }}</button>
        <button type="submit" form="oidc-link-form" class="btn btn--primary" :disabled="!canSubmit">{{ t('sso.account.link') }}</button>
      </template>
    </Dialog>
  </GlassCard>
</template>
