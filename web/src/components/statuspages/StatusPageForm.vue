<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  emptyPageInput,
  MAX_ITEMS,
  moveItem,
  normalizeDomain,
  pageToInput,
  slugify,
  validatePageInput,
  type StatusPage,
  type StatusPageInput,
  type StatusPageItem,
} from '@/models/statusPages'
import type { Probe } from '@/models/probeWizard'
import { ApiError } from '@/api/client'
import { pushToast } from '@/components/toast'
import AppDialog from '@/components/Dialog.vue'
import HintBox from '@/components/p2/HintBox.vue'
import { errorText } from '@/composables/useErrorText'
import { useOverviewStore } from '@/stores/overview'
import { useProbesStore } from '@/stores/probes'
import { useStatusPagesStore } from '@/stores/statusPages'

// StatusPageForm creates or edits a status page. The page that opens it
// loads the device and probe lists; the form only reads them.

const open = defineModel<boolean>('open', { required: true })
const props = defineProps<{ page: StatusPage | null }>()
const emit = defineEmits<{ saved: [page: StatusPage] }>()
const { t } = useI18n()
const store = useStatusPagesStore()
const directory = useOverviewStore()
const probes = useProbesStore()

const form = ref<Required<StatusPageInput>>(emptyPageInput())
const slugTouched = ref(false)
const errors = ref<string[]>([])
const serverError = ref('')
const saving = ref(false)

watch(
  open,
  (isOpen) => {
    if (!isOpen) return
    form.value = props.page ? pageToInput(props.page) : emptyPageInput()
    slugTouched.value = props.page !== null
    errors.value = []
    serverError.value = ''
  },
  { immediate: true },
)

// onTitle reads the typed value from the event, so it does not depend on the
// order in which v-model and this listener run.
function onTitle(value: string): void {
  if (!slugTouched.value) form.value.slug = slugify(value)
}

// Agent probe names repeat across devices, so they carry the device name.
function probeLabel(p: Probe): string {
  const where = p.runner === 'hub' || p.device_id === null ? t('probeHub.hub') : directory.deviceName(p.device_id)
  return `${where} / ${p.name}`
}

// isListed tells whether the item's target is in the loaded lists; an item
// whose device or probe is not (deleted meanwhile, or a list failed to load)
// keeps its id as an extra option instead of losing it.
function isListed(item: StatusPageItem): boolean {
  if (item.id < 1) return true
  return item.type === 'device' ? directory.devices.some((d) => d.id === item.id) : probes.items.some((p) => p.id === item.id)
}

function addItem(type: StatusPageItem['type']): void {
  if (form.value.items.length >= MAX_ITEMS) return
  form.value.items = [...form.value.items, { type, id: 0, name: '' }]
}

function patchItem(index: number, part: Partial<StatusPageItem>): void {
  form.value.items = form.value.items.map((item, i) => (i === index ? { ...item, ...part } : item))
}

function move(index: number, step: -1 | 1): void {
  form.value.items = moveItem(form.value.items, index, step)
}

function removeItem(index: number): void {
  form.value.items = form.value.items.filter((_, i) => i !== index)
}

function saveError(err: unknown): string {
  if (err instanceof ApiError && err.status === 409 && err.code === 'limit_reached') return t('statusPages.errors.limit')
  if (err instanceof ApiError && err.status === 409 && err.code === 'conflict') return t('statusPages.errors.conflict')
  return errorText(err)
}

async function save(): Promise<void> {
  const input: Required<StatusPageInput> = {
    ...form.value,
    title: form.value.title.trim(),
    description: form.value.description.trim(),
    domain: normalizeDomain(form.value.domain),
    items: form.value.items.map((i) => ({ type: i.type, id: i.type === 'heading' ? 0 : i.id, name: i.name.trim() })),
  }
  errors.value = validatePageInput(input, window.location.hostname)
  serverError.value = ''
  if (errors.value.length > 0) return
  saving.value = true
  try {
    const saved = props.page ? await store.update(props.page.id, input) : await store.create(input)
    pushToast({ kind: 'success', message: t('statusPages.saved') })
    emit('saved', saved)
    open.value = false
  } catch (err) {
    serverError.value = saveError(err)
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <AppDialog v-model:open="open" size="lg" :title="page ? t('statusPages.formTitleEdit') : t('statusPages.formTitleNew')">
    <form class="p2-form" @submit.prevent="save">
      <p class="p2-field--wide muted">{{ t('statusPages.privacy') }}</p>
      <label class="p2-field">
        <span>{{ t('statusPages.fields.title') }}</span>
        <input v-model="form.title" class="input" data-field="title" @input="onTitle(($event.target as HTMLInputElement).value)" />
      </label>
      <label class="p2-field">
        <span>{{ t('statusPages.fields.slug') }}</span>
        <input v-model="form.slug" class="input" autocapitalize="off" spellcheck="false" data-field="slug" @input="slugTouched = true" />
      </label>
      <label class="p2-field p2-field--wide">
        <span>{{ t('statusPages.fields.description') }}</span>
        <textarea v-model="form.description" class="textarea" rows="3" data-field="description" />
      </label>
      <label class="p2-field">
        <span>{{ t('statusPages.fields.domain') }}</span>
        <input v-model="form.domain" class="input" autocapitalize="off" spellcheck="false" placeholder="status.example.com" data-field="domain" />
        <small>{{ t('statusPages.fields.domainHelp') }}</small>
      </label>
      <label class="p2-field">
        <span>{{ t('statusPages.fields.theme') }}</span>
        <select v-model="form.theme" class="select" data-field="theme">
          <option value="auto">{{ t('statusPages.themes.auto') }}</option>
          <option value="light">{{ t('statusPages.themes.light') }}</option>
          <option value="dark">{{ t('statusPages.themes.dark') }}</option>
        </select>
      </label>
      <label class="check p2-field--wide">
        <input v-model="form.published" type="checkbox" data-field="published" />
        {{ t('statusPages.fields.published') }}
      </label>

      <fieldset class="p2-field p2-field--wide sp-fieldset">
        <legend>{{ t('statusPages.items.title') }}</legend>
        <HintBox v-if="probes.failed || directory.loadError !== null" kind="error" :message="t('statusPages.items.listFailed')" />
        <ol class="sp-items">
          <li v-for="(item, i) in form.items" :key="i" :data-item="i" class="row sp-item">
            <span class="muted sp-type">{{ t(`statusPages.items.type.${item.type}`) }}</span>
            <select
              v-if="item.type !== 'heading'"
              class="select"
              data-field="target"
              :value="item.id"
              :aria-label="t('statusPages.items.target')"
              @change="patchItem(i, { id: Number(($event.target as HTMLSelectElement).value) })"
            >
              <option :value="0" disabled>{{ t('statusPages.items.choose') }}</option>
              <option v-if="!isListed(item)" :value="item.id">#{{ item.id }}</option>
              <template v-if="item.type === 'device'">
                <option v-for="d in directory.devices" :key="d.id" :value="d.id">{{ d.name }}</option>
              </template>
              <template v-else>
                <option v-for="p in probes.items" :key="p.id" :value="p.id">{{ probeLabel(p) }}</option>
              </template>
            </select>
            <input
              class="input"
              data-field="itemName"
              :value="item.name"
              :aria-label="t('statusPages.items.name')"
              :placeholder="item.type === 'heading' ? t('statusPages.items.headingPlaceholder') : t('statusPages.items.namePlaceholder')"
              @input="patchItem(i, { name: ($event.target as HTMLInputElement).value })"
            />
            <button type="button" class="btn btn--ghost btn--sm" data-action="up" :disabled="i === 0" @click="move(i, -1)">{{ t('p2common.actions.moveUp') }}</button>
            <button type="button" class="btn btn--ghost btn--sm" data-action="down" :disabled="i === form.items.length - 1" @click="move(i, 1)">
              {{ t('p2common.actions.moveDown') }}
            </button>
            <button type="button" class="btn btn--ghost btn--sm" data-action="remove-item" @click="removeItem(i)">{{ t('p2common.actions.remove') }}</button>
          </li>
        </ol>
        <div class="row">
          <button type="button" class="btn btn--sm" data-action="add-device" :disabled="form.items.length >= MAX_ITEMS" @click="addItem('device')">{{ t('statusPages.items.addDevice') }}</button>
          <button type="button" class="btn btn--sm" data-action="add-probe" :disabled="form.items.length >= MAX_ITEMS" @click="addItem('probe')">{{ t('statusPages.items.addProbe') }}</button>
          <button type="button" class="btn btn--sm" data-action="add-heading" :disabled="form.items.length >= MAX_ITEMS" @click="addItem('heading')">{{ t('statusPages.items.addHeading') }}</button>
        </div>
      </fieldset>

      <ul v-if="errors.length > 0 || serverError !== ''" class="p2-field--wide p2-error" role="alert">
        <li v-for="key in errors" :key="key">{{ t(key) }}</li>
        <li v-if="serverError !== ''">{{ serverError }}</li>
      </ul>
    </form>
    <template #footer>
      <button type="button" class="btn" @click="open = false">{{ t('p2common.actions.cancel') }}</button>
      <button type="button" class="btn btn--primary" data-action="save" :disabled="saving" @click="save">{{ t('p2common.actions.save') }}</button>
    </template>
  </AppDialog>
</template>

<style scoped>
.sp-fieldset { border: 1px solid var(--ovp-border); border-radius: var(--ovp-radius-md); padding: var(--ovp-space-3); }
.sp-items { margin: 0; padding-left: 1.4em; display: flex; flex-direction: column; gap: var(--ovp-space-2); }
.sp-item { flex-wrap: wrap; }
.sp-item > .input { flex: 1 1 12em; min-width: 0; }
.sp-type { min-width: 4em; }
</style>
