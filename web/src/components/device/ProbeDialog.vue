<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Probe } from '@/api/types'
import { errorText } from '@/composables/useErrorText'
import { useFieldErrors } from '@/composables/useFieldErrors'
import { emptyProbeForm, formToProbeInput, PROBE_KINDS, probeToForm, SEVERITIES, validateProbeForm, type ProbeForm } from '@/models/probes'
import { hasErrors } from '@/models/validation'
import { useDeviceStore } from '@/stores/device'
import Dialog from '../Dialog.vue'
import FormField from '../FormField.vue'
import { pushToast } from '../toast'

const props = defineProps<{ open: boolean; probe: Probe | null }>()
const emit = defineEmits<{ 'update:open': [value: boolean] }>()
const { t } = useI18n()
const fe = useFieldErrors()
const store = useDeviceStore()
const form = reactive<ProbeForm>(emptyProbeForm())
const tried = ref(false)
const busy = ref(false)
const error = ref('')
const errors = computed(() => (tried.value ? validateProbeForm(form) : {}))

watch(
  () => props.open,
  (open) => {
    if (!open) return
    Object.assign(form, props.probe ? probeToForm(props.probe) : emptyProbeForm())
    tried.value = false
    error.value = ''
  },
  { immediate: true },
)

async function submit(): Promise<void> {
  tried.value = true
  error.value = ''
  if (hasErrors(validateProbeForm(form))) return
  busy.value = true
  try {
    await store.saveProbe(formToProbeInput(form), props.probe?.id)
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
  <Dialog :open="open" :title="probe ? t('probes.edit') : t('probes.add')" @update:open="(v) => emit('update:open', v)">
    <form id="probe-form" class="stack" novalidate @submit.prevent="submit">
      <FormField v-slot="f" :label="t('probes.name')" :error="fe(errors.name)" required>
        <input :id="f.id" v-model="form.name" name="name" class="input" :aria-describedby="f.describedby" :aria-invalid="f.invalid" />
      </FormField>
      <FormField v-slot="f" :label="t('probes.kindLabel')">
        <select :id="f.id" v-model="form.kind" name="kind" class="select">
          <option v-for="k in PROBE_KINDS" :key="k" :value="k">{{ t(`probes.kind.${k}`) }}</option>
        </select>
      </FormField>
      <FormField v-slot="f" :label="t('probes.target')" :hint="t(`probes.targetHint.${form.kind}`)" :error="fe(errors.target)" required>
        <input :id="f.id" v-model="form.target" name="target" class="input mono" :aria-describedby="f.describedby" :aria-invalid="f.invalid" />
      </FormField>
      <div class="grid probe-form__pair">
        <FormField v-slot="f" :label="t('probes.interval')" :error="fe(errors.interval_sec)">
          <input :id="f.id" v-model="form.interval_sec" name="interval" class="input" inputmode="numeric" :aria-describedby="f.describedby" :aria-invalid="f.invalid" />
        </FormField>
        <FormField v-slot="f" :label="t('probes.timeout')" :error="fe(errors.timeout_sec)">
          <input :id="f.id" v-model="form.timeout_sec" name="timeout" class="input" inputmode="numeric" :aria-describedby="f.describedby" :aria-invalid="f.invalid" />
        </FormField>
      </div>
      <template v-if="form.kind === 'http'">
        <FormField v-slot="f" :label="t('probes.expectStatus')" :hint="t('probes.expectStatusHint')" :error="fe(errors.expect_status)">
          <input :id="f.id" v-model="form.expect_status" class="input" inputmode="numeric" :aria-describedby="f.describedby" :aria-invalid="f.invalid" />
        </FormField>
        <FormField v-slot="f" :label="t('probes.expect')" :hint="t('probes.expectHint')" :error="fe(errors.expect)">
          <input :id="f.id" v-model="form.expect" class="input" :aria-describedby="f.describedby" :aria-invalid="f.invalid" />
        </FormField>
      </template>
      <FormField v-slot="f" :label="t('common.severity')">
        <select :id="f.id" v-model="form.severity" class="select">
          <option v-for="s in SEVERITIES" :key="s" :value="s">{{ t(`severity.${s}`) }}</option>
        </select>
      </FormField>
      <label class="check"><input v-model="form.enabled" type="checkbox" /> {{ t('common.enabled') }}</label>
      <p v-if="error" class="notice notice--crit" role="alert">{{ error }}</p>
    </form>
    <template #footer>
      <button type="button" class="btn" @click="emit('update:open', false)">{{ t('common.cancel') }}</button>
      <button type="submit" form="probe-form" class="btn btn--primary" :disabled="busy">{{ t('common.save') }}</button>
    </template>
  </Dialog>
</template>

<style scoped>
.probe-form__pair {
  grid-template-columns: 1fr 1fr;
}
</style>
