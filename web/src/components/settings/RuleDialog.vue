<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Rule } from '@/api/types'
import { errorText } from '@/composables/useErrorText'
import { useFieldErrors } from '@/composables/useFieldErrors'
import {
  emptyRuleForm, formToRuleInput, metricLabelKey, metricUnit, RULE_KINDS, RULE_METRICS, ruleToForm, SCOPE_TYPES, SEVERITY_LIST, validateRuleForm, type RuleForm,
} from '@/models/rules'
import { hasErrors } from '@/models/validation'
import EscalationFields from '@/components/alerting/EscalationFields.vue'
import { validateEscalation } from '@/models/escalation'
import AnomalyRuleFields from '@/components/alerting/AnomalyRuleFields.vue'
import { ANOMALY_DEFAULTS, anomalyMetrics, fieldsFromRule, usesMetric, validateAnomaly, type AnomalyFields } from '@/models/anomalyRule'
import { useOverviewStore } from '@/stores/overview'
import { useSettingsStore } from '@/stores/settings'
import Dialog from '../Dialog.vue'
import FormField from '../FormField.vue'
import { pushToast } from '../toast'

const props = defineProps<{ open: boolean; rule: Rule | null }>()
const emit = defineEmits<{ 'update:open': [value: boolean] }>()
const { t } = useI18n()
const fe = useFieldErrors()
const store = useSettingsStore()
const overview = useOverviewStore()
const form = reactive<RuleForm>(emptyRuleForm())
const tried = ref(false)
const busy = ref(false)
const error = ref('')
const errors = computed(() => (tried.value ? validateRuleForm(form) : {}))
const escalationInvalid = ref(false)
const escalationErrors = computed(() => (tried.value ? validateEscalation(form.escalate_after_sec, form.escalate_channel_ids) : []))
const unitKey = computed(() => `rules.unit.${metricUnit(form.metric)}`)
// Every container series is labelled with the container name, so a rule on a
// container.* metric with an empty label would never fire: offer `*` (each
// container) when the user picks such a metric and has not typed a label.
function onMetricChange() {
  if (form.metric.startsWith('container.') && form.label === '') form.label = '*'
}
const anomaly = ref<AnomalyFields>({ ...ANOMALY_DEFAULTS })
// Anomaly rules are offered only the metrics the hub accepts for them (P5-m).
// A metric the list lacks (a rule made through the API) is kept as an extra
// option under its own name, so the select never shows it blank.
const metricOptions = computed(() => {
  const list = form.kind === 'anomaly' ? anomalyMetrics(RULE_METRICS) : [...RULE_METRICS]
  const known = list.map((m) => ({ metric: m.metric, text: t(metricLabelKey(m.metric)) }))
  return list.some((m) => m.metric === form.metric) || form.metric === '' ? known : [...known, { metric: form.metric, text: form.metric }]
})

watch(
  () => props.open,
  (open) => {
    if (!open) return
    Object.assign(form, props.rule ? ruleToForm(props.rule) : emptyRuleForm())
    escalationInvalid.value = false
    tried.value = false
    error.value = ''
    anomaly.value = props.rule?.kind === 'anomaly' ? fieldsFromRule(props.rule) : { ...ANOMALY_DEFAULTS }
  },
  { immediate: true },
)

watch(
  () => form.scope_type,
  (s, old) => {
    if (old !== undefined && s !== old) form.scope_value = ''
  },
)

// Any change marks the escalation as edited, so the input sends it.
function editEscalation(patch: Partial<Pick<RuleForm, 'escalate_after_sec' | 'escalate_channel_ids'>>): void {
  Object.assign(form, patch, { escalation_edited: true })
}

function toggleChannel(id: number, on: boolean): void {
  form.channel_ids = on ? [...form.channel_ids, id] : form.channel_ids.filter((c) => c !== id)
}

async function submit(): Promise<void> {
  tried.value = true
  error.value = ''
  if (hasErrors(validateRuleForm(form)) || escalationInvalid.value || validateEscalation(form.escalate_after_sec, form.escalate_channel_ids).length > 0) return
  // AnomalyRuleFields already shows what is wrong.
  if (form.kind === 'anomaly' && validateAnomaly(anomaly.value).length > 0) return
  busy.value = true
  try {
    const input = formToRuleInput(form)
    if (form.kind === 'anomaly') Object.assign(input, anomaly.value, { recover_threshold: null })
    await store.saveRule(input, props.rule?.id)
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
  <Dialog :open="open" size="lg" :title="rule ? t('rules.edit') : t('rules.add')" @update:open="(v) => emit('update:open', v)">
    <form id="rule-form" class="stack" novalidate @submit.prevent="submit">
      <FormField v-slot="f" :label="t('rules.name')" :error="fe(errors.name)" required>
        <input :id="f.id" v-model="form.name" class="input" :aria-describedby="f.describedby" :aria-invalid="f.invalid" />
      </FormField>
      <div class="grid rule__two">
        <FormField v-slot="f" :label="t('rules.scope.label')">
          <select :id="f.id" v-model="form.scope_type" class="select">
            <option v-for="s in SCOPE_TYPES" :key="s" :value="s">{{ t(`rules.scope.${s}`) }}</option>
          </select>
        </FormField>
        <FormField v-if="form.scope_type === 'group'" v-slot="f" :label="t('rules.scope.group')" :error="fe(errors.scope_value)" required>
          <select :id="f.id" v-model="form.scope_value" class="select" :aria-describedby="f.describedby" :aria-invalid="f.invalid">
            <option v-for="g in overview.groups" :key="g" :value="g">{{ g }}</option>
          </select>
        </FormField>
        <FormField v-else-if="form.scope_type === 'device'" v-slot="f" :label="t('rules.scope.device')" :error="fe(errors.scope_value)" required>
          <select :id="f.id" v-model="form.scope_value" class="select" :aria-describedby="f.describedby" :aria-invalid="f.invalid">
            <option v-for="d in overview.devices" :key="d.id" :value="String(d.id)">{{ d.name }}</option>
          </select>
        </FormField>
      </div>
      <FormField v-slot="f" :label="t('rules.kind.label')">
        <select :id="f.id" v-model="form.kind" class="select">
          <option v-for="k in RULE_KINDS" :key="k" :value="k">{{ t(`rules.kind.${k}`) }}</option>
        </select>
      </FormField>

      <template v-if="usesMetric(form.kind)">
        <div class="grid rule__two">
          <FormField v-slot="f" :label="t('rules.metric')" :error="fe(errors.metric)" required>
            <select :id="f.id" v-model="form.metric" class="select" data-field="metric" @change="onMetricChange" :aria-describedby="f.describedby" :aria-invalid="f.invalid">
              <option v-for="m in metricOptions" :key="m.metric" :value="m.metric">{{ m.text }}</option>
            </select>
          </FormField>
          <FormField v-slot="f" :label="t('rules.label')" :hint="t('rules.labelHint')" :error="fe(errors.label)">
            <input :id="f.id" v-model="form.label" class="input mono" :aria-describedby="f.describedby" :aria-invalid="f.invalid" />
          </FormField>
        </div>
        <AnomalyRuleFields v-if="form.kind === 'anomaly'" v-model="anomaly" />
        <div v-else class="grid rule__three">
          <FormField v-slot="f" :label="t('rules.op')">
            <select :id="f.id" v-model="form.op" class="select">
              <option value=">">&gt;</option>
              <option value="<">&lt;</option>
            </select>
          </FormField>
          <FormField v-slot="f" :label="t('rules.threshold')" :hint="t(unitKey)" :error="fe(errors.threshold)" required>
            <input :id="f.id" v-model="form.threshold" class="input" inputmode="decimal" :aria-describedby="f.describedby" :aria-invalid="f.invalid" />
          </FormField>
          <FormField v-slot="f" :label="t('rules.recover')" :hint="t('rules.recoverHint')" :error="fe(errors.recover)">
            <input :id="f.id" v-model="form.recover" class="input" inputmode="decimal" :aria-describedby="f.describedby" :aria-invalid="f.invalid" />
          </FormField>
        </div>
      </template>
      <FormField v-else-if="form.kind === 'offline'" v-slot="f" :label="t('rules.offlineThreshold')" :error="fe(errors.threshold)" required>
        <input :id="f.id" v-model="form.threshold" class="input" inputmode="numeric" :aria-describedby="f.describedby" :aria-invalid="f.invalid" />
      </FormField>
      <FormField v-else v-slot="f" :label="t('rules.probeThreshold')" :hint="t('rules.probeSeverityHint')" :error="fe(errors.threshold)" required>
        <input :id="f.id" v-model="form.threshold" class="input" inputmode="numeric" :aria-describedby="f.describedby" :aria-invalid="f.invalid" />
      </FormField>

      <div class="grid rule__three">
        <FormField v-if="form.kind !== 'anomaly'" v-slot="f" :label="t('rules.duration')" :hint="t('rules.durationHint')" :error="fe(errors.duration_sec)">
          <input :id="f.id" v-model="form.duration_sec" class="input" inputmode="numeric" :aria-describedby="f.describedby" :aria-invalid="f.invalid" />
        </FormField>
        <FormField v-slot="f" :label="t('common.severity')">
          <select :id="f.id" v-model="form.severity" class="select" :disabled="form.kind === 'probe'">
            <option v-for="s in SEVERITY_LIST" :key="s" :value="s">{{ t(`severity.${s}`) }}</option>
          </select>
        </FormField>
        <FormField v-slot="f" :label="t('rules.repeat')" :hint="t('rules.repeatHint')" :error="fe(errors.repeat_sec)">
          <input :id="f.id" v-model="form.repeat_sec" class="input" inputmode="numeric" :aria-describedby="f.describedby" :aria-invalid="f.invalid" />
        </FormField>
      </div>

      <fieldset class="rule__channels">
        <legend>{{ t('rules.channels') }}</legend>
        <p class="muted">{{ t('rules.channelsHint') }}</p>
        <label v-for="c in store.channels" :key="c.id" class="check">
          <input type="checkbox" :checked="form.channel_ids.includes(c.id)" @change="toggleChannel(c.id, ($event.target as HTMLInputElement).checked)" />
          {{ c.name }} <span class="tag">{{ t(`channels.type.${c.type}`) }}</span>
        </label>
      </fieldset>
      <EscalationFields
        v-model:invalid="escalationInvalid"
        :after-sec="form.escalate_after_sec"
        :channel-ids="form.escalate_channel_ids"
        :channels="store.channels"
        @update:after-sec="(v: number) => editEscalation({ escalate_after_sec: v })"
        @update:channel-ids="(v: number[]) => editEscalation({ escalate_channel_ids: v })"
      />
      <ul v-if="escalationErrors.length > 0" class="p2-error" role="alert">
        <li v-for="key in escalationErrors" :key="key">{{ t(key) }}</li>
      </ul>
      <label class="check"><input v-model="form.enabled" type="checkbox" /> {{ t('common.enabled') }}</label>
      <p v-if="error" class="notice notice--crit" role="alert">{{ error }}</p>
    </form>
    <template #footer>
      <button type="button" class="btn" @click="emit('update:open', false)">{{ t('common.cancel') }}</button>
      <button type="submit" form="rule-form" class="btn btn--primary" :disabled="busy">{{ t('common.save') }}</button>
    </template>
  </Dialog>
</template>

<style scoped>
.rule__two {
  grid-template-columns: repeat(auto-fit, minmax(200px, 1fr));
}

.rule__three {
  grid-template-columns: repeat(auto-fit, minmax(160px, 1fr));
}

.rule__channels {
  display: flex;
  flex-direction: column;
  gap: var(--ovp-space-2);
  margin: 0;
  padding: var(--ovp-space-3);
  border: 1px solid var(--ovp-border);
  border-radius: var(--ovp-radius-md);
}

.rule__channels legend {
  padding: 0 var(--ovp-space-1);
  font-size: var(--ovp-text-sm);
  font-weight: var(--ovp-weight-medium);
}
</style>
