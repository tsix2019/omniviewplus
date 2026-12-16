<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { apiFetch } from '@/api/client'
import type { ApiToken, Page, Schemas, User } from '@/api/types'
import CopyField from '@/components/CopyField.vue'
import DataTable from '@/components/DataTable.vue'
import Dialog from '@/components/Dialog.vue'
import FormField from '@/components/FormField.vue'
import GlassCard from '@/components/GlassCard.vue'
import DraftLocaleNote from '@/components/layout/DraftLocaleNote.vue'
import MobileDevicesCard from '@/components/mobile/MobileDevicesCard.vue'
import OneTimeSecretDialog from '@/components/OneTimeSecretDialog.vue'
import QrCode from '@/components/QrCode.vue'
import OidcLinkCard from '@/components/sso/OidcLinkCard.vue'
import SegmentedControl from '@/components/SegmentedControl.vue'
import StatusPill from '@/components/StatusPill.vue'
import type { Column } from '@/components/table'
import { pushToast } from '@/components/toast'
import { confirmAction } from '@/composables/useConfirm'
import { errorText, notifyError } from '@/composables/useErrorText'
import { useFieldErrors } from '@/composables/useFieldErrors'
import { setTheme, themePref, type ThemePref } from '@/composables/useTheme'
import { localeOptionLabel, LOCALES } from '@/i18n'
import { readOidcQuery } from '@/models/sso'
import { hasErrors, intInRange, maxLength, required, type FormErrors } from '@/models/validation'
import { useAuthStore } from '@/stores/auth'
import { downloadText } from '@/utils/download'
import { formatDateTime } from '@/utils/format'

const { t, locale } = useI18n()
const fe = useFieldErrors()
const auth = useAuthStore()
const route = useRoute()
const router = useRouter()
const user = computed(() => auth.user)
const forced = computed(() => route.query.force === '1' || user.value?.must_change_password === true)

// Profile: language (server) and theme (this browser)
const localeChoice = computed({
  get: () => user.value?.locale ?? '',
  set: (v: string) => void saveLocale(v),
})
async function saveLocale(v: string): Promise<void> {
  try {
    const u = await apiFetch<User>('PATCH', '/api/v1/me', { locale: v as Schemas['PatchMeRequest']['locale'] })
    auth.replaceUser(u)
  } catch (e) {
    notifyError(e)
  }
}
const themeOptions = computed(() => (['system', 'light', 'dark'] as const).map((v) => ({ value: v, label: t(`theme.${v}`) })))
const theme = computed<ThemePref>({ get: () => themePref.value, set: (v) => setTheme(v) })

// Password
const pw = reactive({ current: '', next: '', confirm: '' })
const pwTried = ref(false)
const pwBusy = ref(false)
const pwError = ref('')
function pwValidate(): FormErrors<'current' | 'next' | 'confirm'> {
  const e: FormErrors<'current' | 'next' | 'confirm'> = {}
  const cur = required(pw.current)
  if (cur) e.current = cur
  if (pw.next.length < 10 || pw.next.length > 256) e.next = { key: 'validation.passwordLength' }
  if (pw.confirm !== pw.next) e.confirm = { key: 'validation.passwordMismatch' }
  return e
}
const pwErrors = computed(() => (pwTried.value ? pwValidate() : {}))
async function changePassword(): Promise<void> {
  pwTried.value = true
  pwError.value = ''
  if (hasErrors(pwValidate())) return
  pwBusy.value = true
  try {
    await apiFetch<void>('POST', '/api/v1/me/password', { current_password: pw.current, new_password: pw.next })
  } catch (e) {
    pwError.value = errorText(e)
    return
  } finally {
    pwBusy.value = false
  }
  // The change worked; a failed reload afterwards is not a password error.
  Object.assign(pw, { current: '', next: '', confirm: '' })
  pwTried.value = false
  pushToast({ kind: 'success', message: t('account.passwordChanged') })
  const wasForced = forced.value
  if (auth.user) auth.replaceUser({ ...auth.user, must_change_password: false })
  await auth.reload().catch(notifyError)
  if (wasForced) await router.replace({ name: 'overview' })
}

// Two-step verification
const totp = reactive({ secret: '', uri: '', code: '', busy: false, error: '' })
const recovery = reactive({ open: false, codes: [] as string[] })
async function beginTotp(): Promise<void> {
  totp.busy = true
  totp.error = ''
  try {
    const r = await apiFetch<Schemas['TotpBegin']>('POST', '/api/v1/me/totp/begin')
    Object.assign(totp, { secret: r.secret, uri: r.otpauth_uri, code: '' })
  } catch (e) {
    totp.error = errorText(e)
  } finally {
    totp.busy = false
  }
}
async function confirmTotp(): Promise<void> {
  if (totp.busy) return
  totp.busy = true
  totp.error = ''
  let r: Schemas['TotpConfirm']
  try {
    r = await apiFetch<Schemas['TotpConfirm']>('POST', '/api/v1/me/totp/confirm', { code: totp.code.trim() })
  } catch (e) {
    totp.error = errorText(e)
    return
  } finally {
    totp.busy = false
  }
  // Two-step verification is on now, whether or not the reload below works.
  Object.assign(recovery, { open: true, codes: r.recovery_codes })
  Object.assign(totp, { secret: '', uri: '', code: '' })
  if (auth.user) auth.replaceUser({ ...auth.user, totp_enabled: true })
  await auth.reload().catch(notifyError)
}
// Disabling asks for the current password and a code (or recovery code).
const disable = reactive({ open: false, password: '', code: '', busy: false, error: '' })
function openDisable(): void {
  Object.assign(disable, { open: true, password: '', code: '', error: '' })
}
async function disableTotp(): Promise<void> {
  if (disable.busy) return
  disable.error = ''
  disable.busy = true
  try {
    await apiFetch<void>('POST', '/api/v1/me/totp/disable', { current_password: disable.password, totp: disable.code.trim() })
  } catch (e) {
    disable.error = errorText(e)
    return
  } finally {
    disable.busy = false
  }
  // It is off now: say so first, then close; a failed reload is its own toast.
  pushToast({ kind: 'success', message: t('account.totpDisabled') })
  disable.open = false
  Object.assign(disable, { password: '', code: '' })
  if (auth.user) auth.replaceUser({ ...auth.user, totp_enabled: false })
  await auth.reload().catch(notifyError)
}
watch(
  () => disable.open,
  (open) => {
    if (!open) Object.assign(disable, { password: '', code: '', error: '' })
  },
)
// Secrets live in state only while their dialog is open.
watch(
  () => recovery.open,
  (open) => {
    if (!open) recovery.codes = []
  },
)

// API tokens
const tokens = ref<ApiToken[]>([])
const tokenDialog = reactive({ open: false, name: '', scope: 'read' as ApiToken['scope'], days: '90', tried: false, busy: false, error: '' })
const created = reactive({ open: false, token: '', name: '' })
watch(
  () => created.open,
  (open) => {
    if (!open) created.token = ''
  },
)
async function loadTokens(): Promise<void> {
  tokens.value = (await apiFetch<Page<ApiToken>>('GET', '/api/v1/me/tokens')).items
}
function tokenValidate(): FormErrors<'name' | 'days'> {
  const e: FormErrors<'name' | 'days'> = {}
  const name = required(tokenDialog.name) ?? maxLength(tokenDialog.name.trim(), 64)
  if (name) e.name = name
  const days = intInRange(tokenDialog.days, 0, 3650)
  if (days) e.days = days
  return e
}
const tokenErrors = computed(() => (tokenDialog.tried ? tokenValidate() : {}))
function openTokenDialog(): void {
  Object.assign(tokenDialog, { open: true, name: '', scope: 'read', days: '90', tried: false, error: '' })
}
async function createToken(): Promise<void> {
  tokenDialog.tried = true
  tokenDialog.error = ''
  if (tokenDialog.busy || hasErrors(tokenValidate())) return
  tokenDialog.busy = true
  const days = Number(tokenDialog.days)
  try {
    const r = await apiFetch<Schemas['ApiTokenCreated']>('POST', '/api/v1/me/tokens', {
      name: tokenDialog.name.trim(),
      scope: tokenDialog.scope,
      expires_at: days > 0 ? Date.now() + days * 86_400_000 : null,
    })
    tokens.value = [...tokens.value, r.api_token]
    tokenDialog.open = false
    Object.assign(created, { open: true, token: r.token, name: r.api_token.name })
  } catch (e) {
    tokenDialog.error = errorText(e)
  } finally {
    tokenDialog.busy = false
  }
}
async function deleteToken(tok: ApiToken): Promise<void> {
  const ok = await confirmAction({ title: t('account.tokenDelete'), message: t('account.tokenDeleteConfirm', { name: tok.name }), confirmLabel: t('common.delete'), danger: true })
  if (!ok) return
  try {
    await apiFetch<void>('DELETE', `/api/v1/me/tokens/${tok.id}`)
    tokens.value = tokens.value.filter((x) => x.id !== tok.id)
  } catch (e) {
    notifyError(e)
  }
}
const tokenColumns = computed<Column<ApiToken>[]>(() => [
  { key: 'name', label: t('account.tokenName') },
  { key: 'scope', label: t('account.tokenScope'), text: (x) => t(`account.scope.${x.scope}`) },
  { key: 'expires_at', label: t('settings.enroll.expires'), text: (x) => (x.expires_at === null ? t('common.never') : formatDateTime(x.expires_at, locale.value)) },
  { key: 'last_used_at', label: t('account.lastUsed'), text: (x) => formatDateTime(x.last_used_at, locale.value) },
  { key: 'created_at', label: t('common.created'), text: (x) => formatDateTime(x.created_at, locale.value) },
  { key: 'actions', label: t('common.actions') },
])

onMounted(() => loadTokens().catch(notifyError))

// Captured once: the result of the OIDC callback is shown, then its two
// parameters are removed from the address bar (force=1 and others stay).
const oidcResult = readOidcQuery(route.query)
onMounted(() => {
  if (!('oidc_error' in route.query) && !('oidc_linked' in route.query)) return
  const { oidc_error: _error, oidc_linked: _linked, ...rest } = route.query
  void router.replace({ query: rest })
})
</script>

<template>
  <div class="page">
    <header class="page__head">
      <h1>{{ t('account.title') }}</h1>
    </header>
    <p v-if="forced" class="notice notice--warn" role="alert">{{ t('account.mustChange') }}</p>

    <GlassCard v-if="user" :title="t('account.profile')">
      <dl class="kv">
        <dt>{{ t('users.username') }}</dt>
        <dd>{{ user.username }}</dd>
        <dt>{{ t('users.role') }}</dt>
        <dd>{{ t(`roles.${user.role}`) }}</dd>
      </dl>
      <div class="grid account__two">
        <FormField v-slot="f" :label="t('account.language')" :hint="t('account.languageHint')">
          <select :id="f.id" v-model="localeChoice" class="select" :aria-describedby="f.describedby">
            <option value="">{{ t('account.languageAuto') }}</option>
            <option v-for="l in LOCALES" :key="l" :value="l">{{ localeOptionLabel(t, l) }}</option>
          </select>
        </FormField>
        <div class="stack">
          <span class="account__label">{{ t('theme.label') }}</span>
          <SegmentedControl v-model="theme" :options="themeOptions" :label="t('theme.label')" />
        </div>
      </div>
      <DraftLocaleNote />
      <RouterLink class="link" :to="{ name: 'about' }">{{ t('nav.about') }}</RouterLink>
    </GlassCard>

    <GlassCard :title="t('account.password')">
      <form class="stack account__form" novalidate @submit.prevent="changePassword">
        <FormField v-slot="f" :label="t('account.currentPassword')" :error="fe(pwErrors.current)" required>
          <input :id="f.id" v-model="pw.current" class="input" type="password" autocomplete="current-password" :aria-describedby="f.describedby" :aria-invalid="f.invalid" />
        </FormField>
        <FormField v-slot="f" :label="t('account.newPassword')" :hint="t('validation.passwordLength')" :error="fe(pwErrors.next)" required>
          <input :id="f.id" v-model="pw.next" class="input" type="password" autocomplete="new-password" :aria-describedby="f.describedby" :aria-invalid="f.invalid" />
        </FormField>
        <FormField v-slot="f" :label="t('setup.confirm')" :error="fe(pwErrors.confirm)" required>
          <input :id="f.id" v-model="pw.confirm" class="input" type="password" autocomplete="new-password" :aria-describedby="f.describedby" :aria-invalid="f.invalid" />
        </FormField>
        <p v-if="pwError" class="notice notice--crit" role="alert">{{ pwError }}</p>
        <div><button type="submit" class="btn btn--primary" :disabled="pwBusy">{{ t('account.changePassword') }}</button></div>
      </form>
    </GlassCard>

    <GlassCard :title="t('account.totp')">
      <template #actions>
        <StatusPill :tone="user?.totp_enabled ? 'ok' : 'muted'">{{ user?.totp_enabled ? t('common.on') : t('common.off') }}</StatusPill>
      </template>
      <p class="muted">{{ t('account.totpExplain') }}</p>
      <template v-if="user?.totp_enabled">
        <div><button type="button" class="btn btn--danger" @click="openDisable">{{ t('account.totpDisable') }}</button></div>
      </template>
      <template v-else-if="totp.secret">
        <p>{{ t('account.totpScan') }}</p>
        <QrCode :text="totp.uri" :label="t('account.totpQr')" :size="180" />
        <CopyField :value="totp.secret" :label="t('account.totpSecret')" />
        <p><a class="link" :href="totp.uri">{{ t('account.totpOpenApp') }}</a></p>
        <form class="row" novalidate @submit.prevent="confirmTotp">
          <FormField v-slot="f" :label="t('login.code')">
            <input :id="f.id" v-model="totp.code" class="input mono" autocomplete="one-time-code" inputmode="numeric" />
          </FormField>
          <button type="submit" class="btn btn--primary account__confirm" :disabled="totp.busy">{{ t('common.confirm') }}</button>
        </form>
      </template>
      <div v-else><button type="button" class="btn btn--primary" :disabled="totp.busy" @click="beginTotp">{{ t('account.totpEnable') }}</button></div>
      <p v-if="totp.error" class="notice notice--crit" role="alert">{{ totp.error }}</p>
    </GlassCard>

    <OidcLinkCard :oidc-error="oidcResult.error" :linked="oidcResult.linked" />

    <GlassCard :title="t('account.tokens')">
      <template #actions>
        <button type="button" class="btn btn--sm" @click="openTokenDialog">{{ t('account.tokenAdd') }}</button>
      </template>
      <p class="muted">{{ t('account.tokensExplain') }}</p>
      <DataTable :columns="tokenColumns" :rows="tokens" :row-key="(x: ApiToken) => x.id" :caption="t('account.tokens')" :empty-text="t('account.tokensEmpty')">
        <template #cell-actions="{ row }">
          <button type="button" class="btn btn--sm btn--ghost" @click="deleteToken(row)">{{ t('common.delete') }}</button>
        </template>
      </DataTable>
    </GlassCard>

    <MobileDevicesCard />

    <Dialog v-model:open="disable.open" :title="t('account.totpDisable')">
      <form id="totp-disable-form" class="stack" novalidate @submit.prevent="disableTotp">
        <p class="notice notice--warn">{{ t('account.totpDisableConfirm') }}</p>
        <FormField v-slot="f" :label="t('account.currentPassword')" required>
          <input :id="f.id" v-model="disable.password" class="input" type="password" autocomplete="current-password" :aria-describedby="f.describedby" />
        </FormField>
        <FormField v-slot="f" :label="t('login.code')" :hint="t('login.totpHint')" required>
          <input :id="f.id" v-model="disable.code" class="input mono" autocomplete="one-time-code" autocapitalize="off" spellcheck="false" :aria-describedby="f.describedby" />
        </FormField>
        <p v-if="disable.error" class="notice notice--crit" role="alert">{{ disable.error }}</p>
      </form>
      <template #footer>
        <button type="button" class="btn" @click="disable.open = false">{{ t('common.cancel') }}</button>
        <button type="submit" form="totp-disable-form" class="btn btn--danger" :disabled="disable.busy || disable.password === '' || disable.code.trim() === ''">{{ t('account.totpDisable') }}</button>
      </template>
    </Dialog>

    <Dialog v-model:open="tokenDialog.open" :title="t('account.tokenAdd')">
      <form id="token-form" class="stack" novalidate @submit.prevent="createToken">
        <FormField v-slot="f" :label="t('account.tokenName')" :error="fe(tokenErrors.name)" required>
          <input :id="f.id" v-model="tokenDialog.name" class="input" :aria-describedby="f.describedby" :aria-invalid="f.invalid" />
        </FormField>
        <FormField v-slot="f" :label="t('account.tokenScope')" :hint="t('account.scopeHint')">
          <select :id="f.id" v-model="tokenDialog.scope" class="select" :aria-describedby="f.describedby">
            <option value="read">{{ t('account.scope.read') }}</option>
            <option value="write">{{ t('account.scope.write') }}</option>
          </select>
        </FormField>
        <FormField v-slot="f" :label="t('settings.enroll.days')" :hint="t('settings.enroll.daysHint')" :error="fe(tokenErrors.days)">
          <input :id="f.id" v-model="tokenDialog.days" class="input" inputmode="numeric" :aria-describedby="f.describedby" :aria-invalid="f.invalid" />
        </FormField>
        <p v-if="tokenDialog.error" class="notice notice--crit" role="alert">{{ tokenDialog.error }}</p>
      </form>
      <template #footer>
        <button type="button" class="btn" @click="tokenDialog.open = false">{{ t('common.cancel') }}</button>
        <button type="submit" form="token-form" class="btn btn--primary" :disabled="tokenDialog.busy">{{ t('account.tokenCreate') }}</button>
      </template>
    </Dialog>

    <OneTimeSecretDialog v-model:open="created.open" :title="t('account.tokenCreated', { name: created.name })" :secret="created.token" :secret-label="t('account.tokenValue')" />

    <Dialog v-model:open="recovery.open" :title="t('account.recoveryTitle')" :dismissible="false">
      <p class="notice notice--warn">{{ t('account.recoveryWarning') }}</p>
      <ol class="mono account__codes">
        <li v-for="c in recovery.codes" :key="c">{{ c }}</li>
      </ol>
      <CopyField :value="recovery.codes.join('\n')" :label="t('account.recoveryCodes')" multiline />
      <template #footer>
        <button type="button" class="btn" @click="downloadText('ovp-recovery-codes.txt', recovery.codes.join('\n') + '\n')">{{ t('account.recoveryDownload') }}</button>
        <button type="button" class="btn btn--primary" @click="recovery.open = false">{{ t('account.recoverySaved') }}</button>
      </template>
    </Dialog>
  </div>
</template>

<style scoped>
.account__two {
  grid-template-columns: repeat(auto-fit, minmax(240px, 1fr));
  align-items: start;
}

.account__label {
  font-size: var(--ovp-text-sm);
  font-weight: var(--ovp-weight-medium);
}

.account__form {
  max-width: 420px;
}

.account__confirm {
  align-self: flex-end;
}

.account__codes {
  columns: 2;
  margin: 0;
  padding-inline-start: var(--ovp-space-5);
}
</style>
