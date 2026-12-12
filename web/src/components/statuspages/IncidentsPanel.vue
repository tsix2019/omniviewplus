<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import HintBox from '@/components/p2/HintBox.vue'
import StatusPill from '@/components/StatusPill.vue'
import {
  INCIDENT_STATUSES,
  incidentTone,
  validateIncident,
  type StatusIncident,
  type StatusIncidentInput,
  type StatusPage,
} from '@/models/statusPages'
import { formatDateTime } from '@/utils/format'
import { pushToast } from '@/components/toast'
import GlassCard from '@/components/GlassCard.vue'
import { notifyError } from '@/composables/useErrorText'
import { useStatusPagesStore } from '@/stores/statusPages'
import { confirmAction } from '@/composables/useConfirm'

// IncidentsPanel posts, edits and deletes the incident notes of one page.
// Titles and bodies are plain text: they are interpolated, never parsed as
// HTML or markdown, and the body keeps its line breaks through CSS.

const props = defineProps<{ page: StatusPage }>()
const { t, locale } = useI18n()
const store = useStatusPagesStore()

const list = computed(() => store.incidents[props.page.id] ?? [])
const hasOlder = computed(() => typeof store.incidentCursor[props.page.id] === 'string')
const loadingOlder = ref(false)
const loaded = ref(false)
const failed = ref(false)
const editing = ref<StatusIncident | null>(null)
const form = ref<Required<StatusIncidentInput>>({ title: '', status: 'investigating', body: '' })
const errors = ref<string[]>([])
const busy = ref(false)

function resetForm(): void {
  editing.value = null
  form.value = { title: '', status: 'investigating', body: '' }
  errors.value = []
}

watch(
  () => props.page.id,
  async (id) => {
    resetForm()
    loaded.value = false
    try {
      await store.loadIncidents(id)
      if (id !== props.page.id) return
      failed.value = false
    } catch {
      if (id === props.page.id) failed.value = true
    } finally {
      if (id === props.page.id) loaded.value = true
    }
  },
  { immediate: true },
)

function edit(i: StatusIncident): void {
  editing.value = i
  form.value = { title: i.title, status: i.status, body: i.body }
  errors.value = []
}

async function submit(): Promise<void> {
  // Enter in a field submits the form even while the button is disabled.
  if (busy.value) return
  const input = { title: form.value.title.trim(), status: form.value.status, body: form.value.body.trim() }
  errors.value = validateIncident(input)
  if (errors.value.length > 0) return
  busy.value = true
  try {
    if (editing.value) {
      await store.updateIncident(editing.value, input)
    } else {
      await store.createIncident(props.page.id, input)
    }
    pushToast({ kind: 'success', message: t('p2common.saved') })
    resetForm()
  } catch (err) {
    notifyError(err)
  } finally {
    busy.value = false
  }
}

async function loadOlder(): Promise<void> {
  if (loadingOlder.value) return
  loadingOlder.value = true
  try {
    await store.loadOlderIncidents(props.page.id)
  } catch (err) {
    notifyError(err)
  } finally {
    loadingOlder.value = false
  }
}

async function remove(i: StatusIncident): Promise<void> {
  if (!(await confirmAction({ title: t('p2common.confirmTitle'), message: t('p2common.confirmDelete', { name: i.title }), danger: true }))) return
  try {
    await store.removeIncident(i)
    if (editing.value?.id === i.id) resetForm()
    pushToast({ kind: 'success', message: t('p2common.deleted') })
  } catch (err) {
    notifyError(err)
  }
}
</script>

<template>
  <GlassCard :title="t('statusPages.incidentPanel', { title: page.title })">
    <form class="p2-form" @submit.prevent="submit">
      <h3 class="p2-field--wide p2-panel__title">{{ editing ? t('statusPages.incidentEdit') : t('statusPages.incidentNew') }}</h3>
      <label class="p2-field">
        <span>{{ t('statusPages.incidentFields.title') }}</span>
        <input v-model="form.title" class="input" data-field="incidentTitle" />
      </label>
      <label class="p2-field">
        <span>{{ t('statusPages.incidentFields.status') }}</span>
        <select v-model="form.status" class="select" data-field="incidentStatus">
          <option v-for="s in INCIDENT_STATUSES" :key="s" :value="s">{{ t(`statusPages.incidentStatus.${s}`) }}</option>
        </select>
      </label>
      <label class="p2-field p2-field--wide">
        <span>{{ t('statusPages.incidentFields.body') }}</span>
        <textarea v-model="form.body" class="textarea" rows="4" data-field="incidentBody" />
      </label>
      <ul v-if="errors.length > 0" class="p2-field--wide p2-error" role="alert">
        <li v-for="key in errors" :key="key">{{ t(key) }}</li>
      </ul>
      <div class="row p2-field--wide">
        <button type="button" class="btn btn--primary" data-action="post" :disabled="busy" @click="submit">
          {{ editing ? t('p2common.actions.save') : t('statusPages.post') }}
        </button>
        <button v-if="editing" type="button" class="btn" @click="resetForm">{{ t('p2common.actions.cancel') }}</button>
      </div>
    </form>

    <HintBox v-if="failed" kind="error" />
    <p v-else-if="!loaded" class="muted">{{ t('p2common.state.loading') }}</p>
    <p v-else-if="list.length === 0" class="muted">{{ t('statusPages.noIncidents') }}</p>
    <ul v-else class="sp-incidents">
      <li v-for="i in list" :key="i.id" :data-incident="i.id">
        <div class="row sp-incident__head">
          <StatusPill :tone="incidentTone(i.status)">{{ t(`statusPages.incidentStatus.${i.status}`) }}</StatusPill>
          <strong class="sp-title">{{ i.title }}</strong>
          <span class="muted">{{ formatDateTime(i.updated_at, locale) }}</span>
          <button type="button" class="btn btn--ghost btn--sm" data-action="edit" @click="edit(i)">{{ t('p2common.actions.edit') }}</button>
          <button type="button" class="btn btn--danger btn--sm" data-action="delete" @click="remove(i)">{{ t('p2common.actions.delete') }}</button>
        </div>
        <p v-if="i.body !== ''" class="sp-body">{{ i.body }}</p>
      </li>
    </ul>
    <div v-if="loaded && !failed && hasOlder" class="row">
      <button type="button" class="btn btn--sm" data-action="older" :disabled="loadingOlder" @click="loadOlder">{{ t('statusPages.loadOlder') }}</button>
    </div>
  </GlassCard>
</template>

<style scoped>
.sp-incidents { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: var(--ovp-space-3); }
.sp-incident__head { flex-wrap: wrap; }
.sp-title { overflow-wrap: anywhere; }
.sp-body { margin: var(--ovp-space-1) 0 0; white-space: pre-wrap; overflow-wrap: anywhere; }
</style>
