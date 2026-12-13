<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  emptyForm,
  formFromProbe,
  kindMeta,
  kindsFor,
  validateForm,
  type KindReason,
  type Probe,
  type ProbeCreated,
  type ProbeForm,
  type TargetKind,
} from '@/models/probeWizard'
import { apiFetch } from '@/api/client'
import { byInstallType } from '@/models/capabilities'
import { pushToast } from '@/components/toast'
import AppDialog from '@/components/Dialog.vue'
import type { Schemas } from '@/api/types'
import { errorText } from '@/composables/useErrorText'
import { useOverviewStore } from '@/stores/overview'
import { useProbesStore } from '@/stores/probes'
import PushTokenPanel from './PushTokenPanel.vue'
import StepsEditor from './StepsEditor.vue'

const open = defineModel<boolean>('open', { required: true })
// probe: non-null to edit it. device: create on this device only (the device
// page), without asking where the probe runs.
const props = withDefaults(defineProps<{ probe: Probe | null; device?: number | null }>(), { device: null })
const emit = defineEmits<{ saved: [] }>()
const { t } = useI18n()
const store = useProbesStore()
const directory = useOverviewStore()

const form = reactive<ProbeForm>(emptyForm())
const step = ref<'kind' | 'settings' | 'token'>('kind')
const caps = ref<string[]>([])
// installType is the chosen device's install_type: the container hint names
// --enable-docker only for a script install (pre-flight B3).
const installType = ref('')
const capsLoading = ref(false)
const capsFailed = ref(false)
const errors = ref<string[]>([])
const serverError = ref('')
const saving = ref(false)
// created holds the one-time push token until the dialog closes.
const created = ref<ProbeCreated | null>(null)

const TARGET_LABEL: Record<Exclude<TargetKind, 'none'>, string> = {
  url: 'probeHub.field.targetUrl',
  hostport: 'probeHub.field.targetHostPort',
  host: 'probeHub.field.targetHost',
  domain: 'probeHub.field.targetDomain',
  process: 'probeHub.field.targetProcess',
  container: 'probeHub.field.targetContainer',
}
// unknown: the device's capabilities could not be read, so a kind that
// needs one is neither offered nor blamed on the agent until a retry works.
const REASON_LABEL: Record<KindReason | 'unknown', string> = {
  needsUpgrade: 'probeHub.wizard.kindNeedsUpgrade',
  notAvailable: 'probeHub.wizard.kindNotAvailable',
  unknown: 'probeHub.wizard.kindUnknown',
}
const REASON_ERROR: Record<KindReason, string> = {
  needsUpgrade: 'probeHub.errors.needsUpgrade',
  notAvailable: 'probeHub.errors.notAvailable',
}
// The notAvailable texts depend on how the device's agent was installed.
function reasonText(key: string): string {
  return t(key === REASON_LABEL.notAvailable || key === REASON_ERROR.notAvailable ? byInstallType(key, installType.value) : key)
}
const DNS_TYPES = ['A', 'AAAA', 'CNAME', 'MX', 'TXT', 'NS'] as const
const SEVERITIES = ['info', 'warning', 'critical'] as const

const editing = computed(() => props.probe !== null)
const presetDevice = computed(() => props.device !== null)
const kinds = computed(() =>
  kindsFor(form.runner, caps.value).map((k) => (capsFailed.value && k.reason ? { ...k, reason: 'unknown' as const } : k)),
)
const meta = computed(() => kindMeta(form.kind))
const title = computed(() => {
  if (step.value === 'token') return t('probeHub.wizard.stepToken')
  if (editing.value) return t('probeHub.edit')
  return step.value === 'kind' ? t('probeHub.wizard.stepKind') : t('probeHub.wizard.stepSettings')
})

// capsFor is the device whose capabilities caps holds or is loading
// (undefined: none yet); capsSeq drops answers for a device chosen earlier.
let capsFor: number | null | undefined
let capsSeq = 0

function syncRunner(): void {
  if (props.probe) return
  if (form.runner === 'hub') form.deviceId = null
  if (!kindMeta(form.kind).runners.includes(form.runner)) form.kind = 'http'
  const id = form.runner === 'agent' ? form.deviceId : null
  if (id === capsFor) return
  capsFor = id
  const mine = ++capsSeq
  caps.value = []
  installType.value = ''
  capsFailed.value = false
  capsLoading.value = id !== null
  if (id === null) return
  apiFetch<Schemas['DeviceDetail']>('GET', `/api/v1/devices/${id}`).then(
    (d) => {
      if (mine !== capsSeq) return
      caps.value = d.device.capabilities
      installType.value = d.device.install_type
    },
    () => {
      if (mine !== capsSeq) return
      capsFailed.value = true
      capsFor = undefined
    },
  ).finally(() => {
    if (mine === capsSeq) capsLoading.value = false
  })
}

watch(() => [form.runner, form.deviceId] as const, syncRunner)

watch(
  open,
  (isOpen) => {
    if (!isOpen) {
      // Forget the one-time token as soon as the dialog closes.
      created.value = null
      return
    }
    if (props.probe) {
      Object.assign(form, formFromProbe(props.probe))
    } else {
      Object.assign(form, emptyForm(presetDevice.value ? 'agent' : 'hub'))
      if (presetDevice.value) form.deviceId = props.device
    }
    step.value = props.probe ? 'settings' : 'kind'
    errors.value = []
    serverError.value = ''
    created.value = null
    capsFor = undefined
    syncRunner()
    void directory.ensureLoaded().catch(() => {})
  },
  { immediate: true },
)

function next(): void {
  if (capsLoading.value) return
  const chosen = kinds.value.find((k) => k.kind === form.kind)
  if (form.runner === 'agent' && form.deviceId === null) {
    errors.value = ['probeHub.errors.deviceRequired']
  } else if (chosen?.reason === 'unknown') {
    errors.value = ['probeHub.wizard.capsFailed']
  } else if (chosen?.reason) {
    errors.value = [REASON_ERROR[chosen.reason]]
  } else {
    errors.value = []
    step.value = 'settings'
  }
}

async function save(): Promise<void> {
  serverError.value = ''
  errors.value = validateForm(form, editing.value ? null : caps.value, props.probe)
  // Unread capabilities look like an old agent to validateForm (the JSON
  // condition needs probe.http_json): say they are unknown instead.
  if (capsFailed.value) errors.value = errors.value.map((e) => (e === REASON_ERROR.needsUpgrade ? 'probeHub.wizard.capsFailed' : e))
  if (errors.value.length > 0) return
  saving.value = true
  try {
    if (props.probe) {
      await store.update(props.probe.id, form)
      pushToast({ kind: 'success', message: t('probeHub.updated') })
      emit('saved')
      open.value = false
      return
    }
    const res = await store.create(form)
    emit('saved')
    if (res.push_url) {
      created.value = res
      step.value = 'token'
    } else {
      pushToast({ kind: 'success', message: t('probeHub.created') })
      open.value = false
    }
  } catch (err) {
    serverError.value = errorText(err)
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <AppDialog v-model:open="open" :title="title" size="lg" :dismissible="step !== 'token'">
    <form v-if="step === 'kind'" class="stack" @submit.prevent="next">
      <template v-if="presetDevice">
        <p>{{ t('probeHub.wizard.device') }}: <strong>{{ directory.deviceName(device ?? 0) }}</strong></p>
      </template>
      <template v-else>
        <fieldset class="p2-field">
          <legend>{{ t('probeHub.wizard.runner') }}</legend>
          <label class="row"><input v-model="form.runner" type="radio" name="probe-runner" value="hub" /> {{ t('probeHub.wizard.runnerHub') }}</label>
          <label class="row"><input v-model="form.runner" type="radio" name="probe-runner" value="agent" /> {{ t('probeHub.wizard.runnerAgent') }}</label>
        </fieldset>
        <label v-if="form.runner === 'agent'" class="p2-field">
          <span>{{ t('probeHub.wizard.device') }}</span>
          <select v-model.number="form.deviceId" class="select" data-field="device">
            <option :value="null" disabled>{{ t('probeHub.wizard.pickDevice') }}</option>
            <option v-for="d in directory.devices" :key="d.id" :value="d.id">{{ d.name }}</option>
          </select>
        </label>
      </template>
      <p v-if="capsLoading" class="muted" role="status">{{ t('p2common.state.loading') }}</p>
      <div v-if="capsFailed" class="notice notice--crit row" role="alert">
        <span>{{ t('probeHub.wizard.capsFailed') }}</span>
        <button type="button" class="btn btn--sm" data-action="retry-caps" @click="syncRunner">{{ t('p2common.actions.retry') }}</button>
      </div>
      <fieldset class="p2-field">
        <legend>{{ t('probeHub.wizard.kind') }}</legend>
        <label v-for="k in kinds" :key="k.kind" class="row">
          <input v-model="form.kind" type="radio" name="probe-kind" :value="k.kind" :disabled="!k.supported" />
          <span>
            <strong>{{ t(`probeHub.kinds.${k.kind}`) }}</strong>
            <em v-if="k.reason" class="muted"> ({{ reasonText(REASON_LABEL[k.reason]) }})</em>
            <br />
            <small class="muted">{{ t(`probeHub.kindHelp.${k.kind}`) }}</small>
          </span>
        </label>
      </fieldset>
    </form>

    <form v-else-if="step === 'settings'" class="p2-form" @submit.prevent="save">
      <label class="p2-field p2-field--wide">
        <span>{{ t('probeHub.field.name') }}</span>
        <input v-model="form.name" class="input" data-field="name" required />
      </label>
      <label v-if="meta.target !== 'none'" class="p2-field p2-field--wide">
        <span>{{ t(TARGET_LABEL[meta.target]) }}</span>
        <input v-model="form.target" class="input mono" data-field="target" />
      </label>
      <p v-if="form.kind === 'domain'" class="p2-field p2-field--wide muted">{{ t('probeHub.field.domainInterval') }}</p>
      <label v-else class="p2-field">
        <span>{{ form.kind === 'push' ? t('probeHub.field.pushInterval') : t('probeHub.field.interval') }}</span>
        <input v-model.number="form.intervalSec" class="input" data-field="interval" type="number" min="10" />
      </label>
      <label v-if="form.kind !== 'push'" class="p2-field">
        <span>{{ t('probeHub.field.timeout') }}</span>
        <input v-model.number="form.timeoutSec" class="input" data-field="timeout" type="number" min="1" max="30" />
      </label>
      <label class="p2-field">
        <span>{{ t('probeHub.field.severity') }}</span>
        <select v-model="form.severity" class="select" data-field="severity">
          <option v-for="s in SEVERITIES" :key="s" :value="s">{{ t(`p2common.severity.${s}`) }}</option>
        </select>
      </label>
      <label class="row"><input v-model="form.enabled" type="checkbox" data-field="enabled" /> {{ t('probeHub.field.enabled') }}</label>

      <template v-if="form.kind === 'http'">
        <label class="p2-field">
          <span>{{ t('probeHub.field.expectStatus') }}</span>
          <input v-model.number="form.expectStatus" class="input" data-field="expectStatus" type="number" min="0" max="599" />
        </label>
        <label class="p2-field">
          <span>{{ t('probeHub.field.expect') }}</span>
          <input v-model="form.expect" class="input" data-field="expect" />
        </label>
        <label class="p2-field">
          <span>{{ t('probeHub.field.jsonPath') }}</span>
          <input v-model="form.jsonPath" class="input" data-field="jsonPath" />
        </label>
        <label class="p2-field">
          <span>{{ t('probeHub.field.jsonExpect') }}</span>
          <input v-model="form.jsonExpect" class="input" data-field="jsonExpect" />
        </label>
        <small class="p2-field p2-field--wide muted">{{ t('probeHub.field.jsonHelp') }}</small>
      </template>

      <template v-if="form.kind === 'dns'">
        <label class="p2-field">
          <span>{{ t('probeHub.field.dnsType') }}</span>
          <select v-model="form.dnsType" class="select" data-field="dnsType">
            <option v-for="d in DNS_TYPES" :key="d" :value="d">{{ d }}</option>
          </select>
        </label>
        <label class="p2-field">
          <span>{{ t('probeHub.field.dnsServer') }}</span>
          <input v-model="form.dnsServer" class="input" data-field="dnsServer" />
        </label>
        <label class="p2-field p2-field--wide">
          <span>{{ t('probeHub.field.expectDns') }}</span>
          <input v-model="form.expect" class="input" data-field="expect" />
        </label>
      </template>

      <label v-if="form.kind === 'tls' || form.kind === 'domain'" class="p2-field">
        <span>{{ t('probeHub.field.minDays') }}</span>
        <input v-model.number="form.minDays" class="input" data-field="minDays" type="number" min="0" max="3650" />
      </label>
      <label v-if="form.kind === 'icmp'" class="p2-field">
        <span>{{ t('probeHub.field.count') }}</span>
        <input v-model.number="form.count" class="input" data-field="count" type="number" min="0" max="10" />
      </label>
      <label v-if="form.kind === 'push'" class="p2-field">
        <span>{{ t('probeHub.field.graceSec') }}</span>
        <input v-model.number="form.graceSec" class="input" data-field="graceSec" type="number" min="0" max="604800" />
      </label>

      <div v-if="form.kind === 'multistep'" class="p2-field p2-field--wide">
        <span>{{ t('probeHub.steps.title') }}</span>
        <StepsEditor v-model="form.steps" />
      </div>
    </form>

    <PushTokenPanel v-else-if="created" :url="created.push_url ?? ''" :token="created.push_token ?? ''" />

    <ul v-if="errors.length > 0 || serverError !== ''" class="p2-error" role="alert">
      <li v-for="key in errors" :key="key">{{ reasonText(key) }}</li>
      <li v-if="serverError !== ''">{{ serverError }}</li>
    </ul>

    <template #footer>
      <template v-if="step === 'kind'">
        <button type="button" class="btn" @click="open = false">{{ t('p2common.actions.cancel') }}</button>
        <button type="button" class="btn btn--primary" data-action="next" :disabled="capsLoading" @click="next">{{ t('p2common.actions.next') }}</button>
      </template>
      <template v-else-if="step === 'settings'">
        <button v-if="!editing" type="button" class="btn" @click="step = 'kind'">{{ t('p2common.actions.back') }}</button>
        <button type="button" class="btn" @click="open = false">{{ t('p2common.actions.cancel') }}</button>
        <button type="button" class="btn btn--primary" data-action="save" :disabled="saving" @click="save">
          {{ editing ? t('p2common.actions.save') : t('p2common.actions.create') }}
        </button>
      </template>
      <button v-else type="button" class="btn btn--primary" data-action="done" @click="open = false">{{ t('common.done') }}</button>
    </template>
  </AppDialog>
</template>
