<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { CYCLE_KINDS, DIRECTIONS, emptyPlanForm, planToForm, validatePlanForm, type PlanForm, type TrafficPlan } from '@/models/traffic'
import { ApiError } from '@/api/client'
import { pushToast } from '@/components/toast'
import AppDialog from '@/components/Dialog.vue'
import { localTimeZone, timeZones } from '@/utils/timezones'
import { useTrafficStore } from '@/stores/traffic'

const open = defineModel<boolean>('open', { required: true })
const props = defineProps<{ deviceId: number; plan: TrafficPlan | null; ifaces: string[] }>()
const emit = defineEmits<{ saved: [] }>()

const { t } = useI18n()
const store = useTrafficStore()
const zones = timeZones()

const form = ref<PlanForm>(emptyPlanForm(localTimeZone()))
const errors = ref<string[]>([])
const serverError = ref('')
const saving = ref(false)

// The start date is sent only when the user changes it. Otherwise the hub
// keeps the stored anchor for the plan's own cycle kind, and starts the
// cycle now for a new plan or another kind, even while the field still
// shows the old date.
const anchorHelp = computed(() => {
  const origin = form.value.origin
  if (!origin) return t('traffic.form.anchorHelpNow')
  return origin.cycleKind === form.value.cycleKind ? t('traffic.form.anchorHelp') : t('traffic.form.anchorHelpKindChange')
})

watch(
  open,
  (isOpen) => {
    if (!isOpen) return
    form.value = props.plan ? planToForm(props.plan) : emptyPlanForm(localTimeZone())
    errors.value = []
    serverError.value = ''
  },
  { immediate: true },
)

async function save(): Promise<void> {
  errors.value = validatePlanForm(form.value, Date.now())
  if (errors.value.length > 0) return
  saving.value = true
  serverError.value = ''
  try {
    await store.savePlan(props.deviceId, form.value)
    pushToast({ kind: 'success', message: t('traffic.planSaved') })
    emit('saved')
    open.value = false
  } catch (err) {
    serverError.value = err instanceof ApiError ? err.message : String(err)
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <AppDialog v-model:open="open" :title="t('traffic.form.title')">
    <form class="p2-form" @submit.prevent="save">
      <label class="p2-field">
        <span>{{ t('traffic.form.iface') }}</span>
        <input v-model="form.iface" class="input" data-field="iface" :list="`traffic-ifaces-${deviceId}`" />
        <datalist :id="`traffic-ifaces-${deviceId}`">
          <option v-for="name in ifaces" :key="name" :value="name" />
        </datalist>
        <small>{{ t('traffic.form.ifaceHelp') }}</small>
      </label>
      <label class="p2-field">
        <span>{{ t('traffic.form.cycleKind') }}</span>
        <select v-model="form.cycleKind" class="select" data-field="cycleKind">
          <option v-for="k in CYCLE_KINDS" :key="k" :value="k">{{ t(`traffic.form.kinds.${k}`) }}</option>
        </select>
      </label>
      <label v-if="form.cycleKind === 'monthly'" class="p2-field">
        <span>{{ t('traffic.form.cycleDay') }}</span>
        <input v-model.number="form.cycleDay" class="input" type="number" min="1" max="31" data-field="cycleDay" />
      </label>
      <label v-if="form.cycleKind === 'days'" class="p2-field">
        <span>{{ t('traffic.form.cycleDays') }}</span>
        <input v-model.number="form.cycleDays" class="input" type="number" min="1" max="366" data-field="cycleDays" />
      </label>
      <label v-if="form.cycleKind !== 'monthly'" class="p2-field">
        <span>{{ form.cycleKind === 'manual' ? t('traffic.form.anchorManual') : t('traffic.form.anchor') }}</span>
        <input v-model="form.anchorDate" class="input" type="date" data-field="anchor" />
        <small>{{ anchorHelp }}</small>
      </label>
      <label class="p2-field">
        <span>{{ t('traffic.form.tz') }}</span>
        <input v-model="form.tz" class="input" :list="`traffic-zones-${deviceId}`" data-field="tz" />
        <datalist :id="`traffic-zones-${deviceId}`">
          <option v-for="z in zones" :key="z" :value="z" />
        </datalist>
      </label>
      <label class="p2-field">
        <span>{{ t('traffic.form.quota') }}</span>
        <input v-model.number="form.quotaGiB" class="input" type="number" min="0" step="any" data-field="quota" />
      </label>
      <label class="p2-field">
        <span>{{ t('traffic.form.direction') }}</span>
        <select v-model="form.direction" class="select" data-field="direction">
          <option v-for="d in DIRECTIONS" :key="d" :value="d">{{ t(`traffic.form.directions.${d}`) }}</option>
        </select>
      </label>
      <label class="p2-field">
        <span>{{ t('traffic.form.expires') }}</span>
        <input v-model="form.expiresDate" class="input" type="date" data-field="expires" />
      </label>
      <label class="p2-field">
        <span>{{ t('traffic.form.price') }}</span>
        <input v-model="form.price" class="input" data-field="price" />
      </label>
      <ul v-if="errors.length > 0 || serverError !== ''" class="p2-field--wide p2-error" role="alert">
        <li v-for="key in errors" :key="key">{{ t(key) }}</li>
        <li v-if="serverError !== ''">{{ t('p2common.failed', { message: serverError }) }}</li>
      </ul>
    </form>
    <template #footer>
      <button type="button" class="btn" @click="open = false">{{ t('p2common.actions.cancel') }}</button>
      <button type="button" class="btn btn--primary" data-action="save" :disabled="saving" @click="save">{{ t('p2common.actions.save') }}</button>
    </template>
  </AppDialog>
</template>
