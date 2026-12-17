<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Channel, ChannelType, Severity } from '@/api/types'
import { errorText } from '@/composables/useErrorText'
import { useFieldErrors } from '@/composables/useFieldErrors'
import {
  CHANNEL_FIELDS, CHANNEL_TYPES, configToForm, DIGEST_PERIODS, digestLabelKey, emptyChannelForm, formToConfig, isMasked, validateChannelForm,
  type ChannelForm, type DigestSec, type FieldSpec,
} from '@/models/channels'
import { hasErrors } from '@/models/validation'
import { useAuthStore } from '@/stores/auth'
import { useSettingsStore } from '@/stores/settings'
import Dialog from '../Dialog.vue'
import FormField from '../FormField.vue'
import AppRecipientsField from '../mobile/AppRecipientsField.vue'
import { pushToast } from '../toast'

const props = defineProps<{ open: boolean; channel: Channel | null }>()
const emit = defineEmits<{ 'update:open': [value: boolean] }>()
const { t } = useI18n()
const fe = useFieldErrors()
const store = useSettingsStore()
const auth = useAuthStore()
const SEVERITIES: Severity[] = ['info', 'warning', 'critical']

const state = reactive({ name: '', type: 'feishu' as ChannelType, enabled: true, minSeverity: 'info' as Severity, digestSec: 0 as DigestSec })
const config = ref<ChannelForm>(emptyChannelForm('feishu'))
const tried = ref(false)
const busy = ref(false)
const error = ref('')
const specs = computed(() => CHANNEL_FIELDS[state.type] as ReadonlyArray<FieldSpec<Record<string, unknown>>>)
// A field only an administrator may change (the app channel's relay, P4-d)
// is read-only for everyone else; its saved value is sent back unchanged.
const readOnly = (spec: FieldSpec<Record<string, unknown>>) => spec.adminOnly === true && !auth.atLeast('admin')
const errors = computed(() => (tried.value ? validateChannelForm(state.type, state.name, config.value) : {}))

watch(
  () => props.open,
  (open) => {
    if (!open) {
      // Drop typed secrets (bot tokens, SMTP passwords, webhook secrets).
      config.value = emptyChannelForm('feishu')
      Object.assign(state, { name: '', type: 'feishu', enabled: true, minSeverity: 'info', digestSec: 0 })
      tried.value = false
      busy.value = false
      error.value = ''
      return
    }
    const c = props.channel
    Object.assign(state, {
      name: c?.name ?? '', type: c?.type ?? 'feishu', enabled: c?.enabled ?? true, minSeverity: c?.min_severity ?? 'info', digestSec: c?.digest_sec ?? 0,
    })
    config.value = c ? configToForm(c.type, c.config) : emptyChannelForm(state.type)
    tried.value = false
    error.value = ''
  },
  { immediate: true },
)

function changeType(type: ChannelType): void {
  state.type = type
  config.value = emptyChannelForm(type)
}

async function submit(): Promise<void> {
  tried.value = true
  error.value = ''
  if (hasErrors(validateChannelForm(state.type, state.name, config.value))) return
  busy.value = true
  try {
    await store.saveChannel(
      {
        name: state.name.trim(), type: state.type, config: formToConfig(state.type, config.value), enabled: state.enabled,
        min_severity: state.minSeverity, digest_sec: state.digestSec,
      },
      props.channel?.id,
    )
    pushToast({ kind: 'success', message: t('common.saved') })
    emit('update:open', false)
  } catch (e) {
    error.value = errorText(e)
  } finally {
    busy.value = false
  }
}

function hint(key: string, kind: string, hintKey?: string): string {
  const v = config.value[key] ?? ''
  if (props.channel && isMasked(v)) return kind === 'secret' ? t('channels.secretKept') : t('channels.urlMasked')
  if (kind === 'list') return t('channels.listHint')
  return hintKey ? t(hintKey) : ''
}
</script>

<template>
  <Dialog :open="open" size="lg" :title="channel ? t('channels.edit') : t('channels.add')" @update:open="(v) => emit('update:open', v)">
    <form id="channel-form" class="stack" novalidate @submit.prevent="submit">
      <div class="grid channel__two">
        <FormField v-slot="f" :label="t('channels.name')" :error="fe(errors.name)" required>
          <input :id="f.id" v-model="state.name" class="input" :aria-describedby="f.describedby" :aria-invalid="f.invalid" />
        </FormField>
        <FormField v-slot="f" :label="t('channels.typeLabel')">
          <select :id="f.id" :value="state.type" class="select" :disabled="channel !== null" @change="changeType(($event.target as HTMLSelectElement).value as ChannelType)">
            <option v-for="ct in CHANNEL_TYPES" :key="ct" :value="ct">{{ t(`channels.type.${ct}`) }}</option>
          </select>
        </FormField>
        <FormField v-slot="f" :label="t('channels.minSeverity')" :hint="t('channels.minSeverityHint')">
          <select :id="f.id" v-model="state.minSeverity" class="select" :aria-describedby="f.describedby">
            <option v-for="s in SEVERITIES" :key="s" :value="s">{{ t(`severity.${s}`) }}</option>
          </select>
        </FormField>
        <FormField v-slot="f" :label="t('channels.digest')" :hint="t('channels.digestHint')">
          <select :id="f.id" v-model="state.digestSec" class="select" data-test="channel-digest" :aria-describedby="f.describedby">
            <option v-for="s in DIGEST_PERIODS" :key="s" :value="s">{{ t(digestLabelKey(s)) }}</option>
          </select>
        </FormField>
      </div>
      <label class="check"><input v-model="state.enabled" type="checkbox" /> {{ t('common.enabled') }}</label>
      <p class="notice notice--info">{{ t(`channels.help.${state.type}`) }}</p>
      <template v-for="spec in specs" :key="`${state.type}-${spec.key}`">
        <AppRecipientsField
          v-if="spec.kind === 'userIds'"
          v-model="config[spec.key]"
          :label="t(`channels.field.${spec.key}`)"
          :error="fe(errors[spec.key])"
        />
        <FormField
          v-else
          v-slot="f"
          :label="t(`channels.field.${spec.key}`)"
          :hint="hint(spec.key, spec.kind, spec.hintKey)"
          :error="fe(errors[spec.key])"
          :required="spec.required"
        >
          <select v-if="spec.kind === 'select'" :id="f.id" v-model="config[spec.key]" class="select" :disabled="readOnly(spec)" :aria-describedby="f.describedby">
            <option v-for="o in spec.options" :key="o" :value="o">{{ o }}</option>
          </select>
          <textarea
            v-else-if="spec.kind === 'list'"
            :id="f.id"
            v-model="config[spec.key]"
            class="textarea"
            :disabled="readOnly(spec)"
            rows="3"
            :aria-describedby="f.describedby"
            :aria-invalid="f.invalid"
          />
          <input
            v-else
            :id="f.id"
            v-model="config[spec.key]"
            class="input"
            :class="{ mono: spec.kind !== 'text' }"
            :type="spec.kind === 'secret' ? 'password' : 'text'"
            :inputmode="spec.kind === 'number' ? 'numeric' : undefined"
            :autocomplete="spec.kind === 'secret' ? 'new-password' : 'off'"
            :placeholder="spec.placeholder"
            :disabled="readOnly(spec)"
            :aria-describedby="f.describedby"
            :aria-invalid="f.invalid"
          />
        </FormField>
      </template>
      <p v-if="error" class="notice notice--crit" role="alert">{{ error }}</p>
    </form>
    <template #footer>
      <button type="button" class="btn" @click="emit('update:open', false)">{{ t('common.cancel') }}</button>
      <button type="submit" form="channel-form" class="btn btn--primary" :disabled="busy">{{ t('common.save') }}</button>
    </template>
  </Dialog>
</template>

<style scoped>
.channel__two {
  grid-template-columns: repeat(auto-fit, minmax(200px, 1fr));
}
</style>
