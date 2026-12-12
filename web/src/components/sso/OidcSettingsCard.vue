<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { apiFetch } from '@/api/client'
import CopyField from '@/components/CopyField.vue'
import FormField from '@/components/FormField.vue'
import GlassCard from '@/components/GlassCard.vue'
import HintBox from '@/components/p2/HintBox.vue'
import { pushToast } from '@/components/toast'
import { errorText } from '@/composables/useErrorText'
import {
  formToUpdate,
  MASK,
  OIDC_DEFAULT_ROLES,
  OIDC_ROLES,
  settingsToForm,
  validateOidcForm,
  type OidcForm,
  type OIDCSettings,
  type StoredSecret,
} from '@/models/sso'

const { t } = useI18n()
const form = ref<OidcForm | null>(null)
const redirectUrl = ref('')
// What the last GET or PUT said about the stored secret: the mask keeps it
// only for this issuer (the D10 mask rule).
const stored = ref<StoredSecret>({ issuer: '', secretStored: false })
const failed = ref(false)
const saving = ref(false)
const errors = ref<string[]>([])
const serverError = ref('')
// Why the field lost the mask: an issuer change, or focus before typing.
const clearedByIssuer = ref(false)
const clearedByFocus = ref(false)

const issuerChanged = computed(() => form.value !== null && form.value.issuer.trim() !== stored.value.issuer)
const showsMask = computed(() => form.value?.client_secret === MASK)
const secretEmptied = computed(() => stored.value.secretStored && form.value?.client_secret === '' && !clearedByFocus.value)

function apply(s: OIDCSettings): void {
  const f = settingsToForm(s)
  // The hub only ever sends the mask or ""; never show anything else.
  if (f.client_secret !== MASK) f.client_secret = ''
  form.value = f
  redirectUrl.value = s.redirect_url
  stored.value = { issuer: s.issuer, secretStored: s.client_secret === MASK }
  clearedByIssuer.value = false
  clearedByFocus.value = false
}

onMounted(async () => {
  try {
    apply(await apiFetch<OIDCSettings>('GET', '/api/v1/system/oidc'))
  } catch {
    failed.value = true
  }
})

// A stored secret is never sent to a new issuer: leaving the stored issuer
// empties the field, coming back to it restores the mask.
watch(
  () => form.value?.issuer,
  () => {
    const f = form.value
    if (!f || !stored.value.secretStored) return
    if (issuerChanged.value && f.client_secret === MASK) {
      f.client_secret = ''
      clearedByIssuer.value = true
    } else if (!issuerChanged.value && clearedByIssuer.value && f.client_secret === '') {
      f.client_secret = MASK
      clearedByIssuer.value = false
    }
  },
)

// The limit needs single sign-on. Turning single sign-on off (the way back
// when the provider is broken) also lifts the limit, so the save is never
// refused and a disabled checkbox never stays ticked.
watch(
  () => form.value?.enabled,
  (enabled) => {
    if (form.value && enabled === false) form.value.disable_password_login = false
  },
)

// Typing replaces the mask instead of adding to it.
function secretFocus(): void {
  if (form.value?.client_secret !== MASK) return
  form.value.client_secret = ''
  clearedByFocus.value = true
}

function secretBlur(): void {
  if (form.value && clearedByFocus.value && form.value.client_secret === '' && !issuerChanged.value) form.value.client_secret = MASK
  clearedByFocus.value = false
}

function clearSecret(): void {
  if (!form.value) return
  form.value.client_secret = ''
  clearedByIssuer.value = false
  clearedByFocus.value = false
}

// Rows are keyed by a stable id, so removing a row never moves another
// row's text, focus or select state onto a different element.
const rowIds = new WeakMap<object, number>()
let nextRowId = 0
function rowKey(row: object): number {
  let id = rowIds.get(row)
  if (id === undefined) {
    id = ++nextRowId
    rowIds.set(row, id)
  }
  return id
}

function addRole(): void {
  form.value?.roleRows.push({ k: '', v: 'viewer' })
}

function removeRole(index: number): void {
  form.value?.roleRows.splice(index, 1)
}

async function save(): Promise<void> {
  if (!form.value || saving.value) return
  errors.value = validateOidcForm(form.value, stored.value)
  serverError.value = ''
  if (errors.value.length > 0) return
  saving.value = true
  try {
    apply(await apiFetch<OIDCSettings>('PUT', '/api/v1/system/oidc', formToUpdate(form.value)))
    pushToast({ kind: 'success', message: t('sso.settings.saved') })
  } catch (err) {
    serverError.value = errorText(err)
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <GlassCard :title="t('sso.settings.title')">
    <HintBox v-if="failed" kind="error" />
    <form v-else-if="form" class="p2-form" novalidate @submit.prevent="save">
      <label class="check p2-field--wide">
        <input v-model="form.enabled" type="checkbox" data-field="enabled" />
        {{ t('sso.settings.enabled') }}
      </label>
      <div class="p2-field--wide">
        <CopyField v-if="redirectUrl !== ''" :value="redirectUrl" :label="t('sso.settings.redirectUrl')" />
        <p v-else class="notice notice--warn">{{ t('sso.settings.noPublicUrl') }}</p>
      </div>
      <div class="p2-field--wide">
        <FormField v-slot="f" :label="t('sso.settings.issuer')" :hint="t('sso.settings.issuerHint')">
          <input
            :id="f.id"
            v-model="form.issuer"
            class="input"
            type="url"
            autocomplete="off"
            spellcheck="false"
            placeholder="https://id.example.com/realms/main"
            :aria-describedby="f.describedby"
            data-field="issuer"
          />
        </FormField>
      </div>
      <FormField v-slot="f" :label="t('sso.settings.clientId')">
        <input :id="f.id" v-model="form.client_id" class="input" autocomplete="off" spellcheck="false" :aria-describedby="f.describedby" data-field="clientId" />
      </FormField>
      <div class="stack">
        <FormField v-slot="f" :label="t('sso.settings.clientSecret')" :hint="t('sso.settings.clientSecretHint')">
          <input
            :id="f.id"
            v-model="form.client_secret"
            class="input"
            type="password"
            autocomplete="new-password"
            :aria-describedby="f.describedby"
            data-field="clientSecret"
            @focus="secretFocus"
            @blur="secretBlur"
          />
        </FormField>
        <p v-if="showsMask" class="muted sso-secret">
          {{ t('sso.settings.secretStored') }}
          <button type="button" class="btn btn--ghost btn--sm" data-action="clear-secret" @click="clearSecret">{{ t('sso.settings.clearSecret') }}</button>
        </p>
        <p v-else-if="secretEmptied && issuerChanged" class="notice notice--warn">{{ t('sso.settings.secretReenterHint') }}</p>
        <p v-else-if="secretEmptied" class="notice notice--warn">{{ t('sso.settings.secretCleared') }}</p>
      </div>
      <FormField v-slot="f" :label="t('sso.settings.scopes')">
        <input :id="f.id" v-model="form.scopes" class="input" spellcheck="false" placeholder="openid profile email" :aria-describedby="f.describedby" data-field="scopes" />
      </FormField>
      <FormField v-slot="f" :label="t('sso.settings.buttonLabel')">
        <input :id="f.id" v-model="form.button_label" class="input" :aria-describedby="f.describedby" data-field="buttonLabel" />
      </FormField>
      <div class="p2-field--wide stack">
        <label class="check">
          <input v-model="form.auto_create" type="checkbox" data-field="autoCreate" />
          {{ t('sso.settings.autoCreate') }}
        </label>
        <p class="muted sso-note">{{ t('sso.settings.autoCreateHint') }}</p>
      </div>
      <FormField v-slot="f" :label="t('sso.settings.defaultRole')" :hint="t('sso.settings.defaultRoleHint')">
        <select :id="f.id" v-model="form.default_role" class="select" :aria-describedby="f.describedby" data-field="defaultRole">
          <option v-for="r in OIDC_DEFAULT_ROLES" :key="r" :value="r">{{ r === 'none' ? t('sso.settings.roleNone') : t(`roles.${r}`) }}</option>
        </select>
      </FormField>
      <FormField v-slot="f" :label="t('sso.settings.roleClaim')">
        <input :id="f.id" v-model="form.role_claim" class="input" spellcheck="false" :aria-describedby="f.describedby" data-field="roleClaim" />
      </FormField>
      <fieldset class="p2-field--wide stack sso-roles">
        <legend>{{ t('sso.settings.roleMap') }}</legend>
        <p class="muted sso-note">{{ t('sso.settings.roleMapHint') }}</p>
        <div v-for="(row, i) in form.roleRows" :key="rowKey(row)" class="row" data-role-row>
          <input v-model="row.k" class="input sso-roles__key" spellcheck="false" :aria-label="t('sso.settings.roleMapKey')" :placeholder="t('sso.settings.roleMapKey')" />
          <select v-model="row.v" class="select" :aria-label="t('sso.settings.roleMapValue')">
            <option v-for="r in OIDC_ROLES" :key="r" :value="r">{{ t(`roles.${r}`) }}</option>
          </select>
          <button
            type="button"
            class="btn btn--ghost btn--sm"
            :aria-label="row.k ? t('p2common.actions.removeNamed', { name: row.k }) : t('p2common.actions.remove')"
            @click="removeRole(i)"
          >
            {{ t('p2common.actions.remove') }}
          </button>
        </div>
        <div><button type="button" class="btn btn--sm" data-action="add-role" @click="addRole">{{ t('sso.settings.addRole') }}</button></div>
      </fieldset>
      <div class="p2-field--wide stack">
        <label class="check">
          <input v-model="form.disable_password_login" type="checkbox" :disabled="!form.enabled" data-field="disablePassword" />
          {{ t('sso.settings.disablePassword') }}
        </label>
        <div class="notice notice--warn" data-testid="password-limit-warning">
          <p class="sso-warn__title">{{ t('sso.settings.disablePasswordWarn.title') }}</p>
          <ul class="sso-warn__list">
            <li>{{ t('sso.settings.disablePasswordWarn.publicUrl') }}</li>
            <li>{{ t('sso.settings.disablePasswordWarn.noCheck') }}</li>
            <li>{{ t('sso.settings.disablePasswordWarn.secondFactor') }}</li>
            <li>{{ t('sso.settings.disablePasswordWarn.dormant') }}</li>
          </ul>
        </div>
      </div>
      <ul v-if="errors.length > 0 || serverError !== ''" class="p2-field--wide notice notice--crit sso-errors" role="alert">
        <li v-for="key in errors" :key="key">{{ t(key) }}</li>
        <li v-if="serverError !== ''">{{ serverError }}</li>
      </ul>
      <div class="p2-field--wide">
        <button type="button" class="btn btn--primary" data-action="save" :disabled="saving" @click="save">{{ t('p2common.actions.save') }}</button>
      </div>
    </form>
    <p v-else class="muted">{{ t('p2common.state.loading') }}</p>
  </GlassCard>
</template>

<style scoped>
.sso-secret {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--ovp-space-2);
  margin: 0;
  font-size: var(--ovp-text-sm);
}

.sso-note {
  margin: 0;
  font-size: var(--ovp-text-sm);
}

.sso-roles {
  border: 0;
  margin: 0;
  padding: 0;
  min-width: 0;
}

.sso-roles legend {
  padding: 0;
  font-size: var(--ovp-text-sm);
  font-weight: var(--ovp-weight-medium);
}

.sso-roles__key {
  flex: 1;
  min-width: 0;
}

.sso-warn__title {
  margin: 0;
  font-weight: var(--ovp-weight-medium);
}

.sso-warn__list,
.sso-errors {
  margin: 0;
  padding-inline-start: var(--ovp-space-5);
}
</style>
