<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import HintBox from '@/components/p2/HintBox.vue'
import StatusPill from '@/components/StatusPill.vue'
import { validName, type Dashboard } from '@/models/dashboards'
import { formatDateTime } from '@/utils/format'
import { ApiError } from '@/api/client'
import { pushToast } from '@/components/toast'
import GlassCard from '@/components/GlassCard.vue'
import AppDialog from '@/components/Dialog.vue'
import { useDashboardsStore } from '@/stores/dashboards'
import { confirmAction } from '@/composables/useConfirm'
import { errorText } from '@/composables/useErrorText'

const { t, locale } = useI18n()
const router = useRouter()
const store = useDashboardsStore()

const createOpen = ref(false)
const name = ref('')
const shared = ref(false)
const error = ref('')
const creating = ref(false)

function openCreate(): void {
  name.value = ''
  shared.value = false
  error.value = ''
  createOpen.value = true
}

async function create(): Promise<void> {
  if (!validName(name.value)) {
    error.value = t('dashboards.errors.name')
    return
  }
  creating.value = true
  try {
    const d = await store.create(name.value.trim(), shared.value)
    pushToast({ kind: 'success', message: t('dashboards.created') })
    createOpen.value = false
    await router.push({ path: `/dashboards/${d.id}`, query: { edit: '1' } })
  } catch (err) {
    // The hub allows 50 dashboards per owner.
    error.value = err instanceof ApiError && err.code === 'limit_reached' ? t('dashboards.errors.ownerLimit') : errorText(err)
  } finally {
    creating.value = false
  }
}

async function remove(d: Dashboard): Promise<void> {
  if (!(await confirmAction({ title: t('p2common.confirmTitle'), message: t('p2common.confirmDelete', { name: d.name }), danger: true }))) return
  try {
    await store.remove(d.id)
    pushToast({ kind: 'success', message: t('p2common.deleted') })
  } catch (err) {
    pushToast({ kind: 'error', message: errorText(err) })
  }
}

onMounted(() => void store.loadAll())
</script>

<template>
  <div class="page">
    <header class="page__head">
      <h1>{{ t('dashboards.title') }}</h1>
      <button type="button" class="btn btn--primary" data-action="new" @click="openCreate">{{ t('dashboards.new') }}</button>
    </header>

    <GlassCard>
      <HintBox v-if="store.failed" kind="error" />
      <p v-else-if="store.items.length === 0" class="muted">{{ store.loading ? t('p2common.state.loading') : t('dashboards.empty') }}</p>
      <div v-else class="p2-table-wrap">
        <table class="p2-table">
          <thead>
            <tr>
              <th scope="col">{{ t('dashboards.col.name') }}</th>
              <th scope="col">{{ t('dashboards.col.owner') }}</th>
              <th scope="col">{{ t('dashboards.col.visibility') }}</th>
              <th scope="col">{{ t('dashboards.col.updated') }}</th>
              <th scope="col">{{ t('dashboards.col.actions') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="d in store.items" :key="d.id">
              <th scope="row" data-col="name"><RouterLink :to="`/dashboards/${d.id}`">{{ d.name }}</RouterLink></th>
              <td>{{ d.owner_name }}</td>
              <td>
                <StatusPill :tone="d.shared ? 'info' : 'muted'">{{ d.shared ? t('dashboards.shared') : t('dashboards.private') }}</StatusPill>
              </td>
              <td>{{ formatDateTime(d.updated_at, locale) }}</td>
              <td>
                <button v-if="d.can_edit" type="button" class="btn btn--danger btn--sm" data-action="delete" @click="remove(d)">
                  {{ t('p2common.actions.delete') }}
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </GlassCard>

    <AppDialog v-model:open="createOpen" :title="t('dashboards.createTitle')">
      <form class="p2-form" @submit.prevent="create">
        <label class="p2-field p2-field--wide">
          <span>{{ t('dashboards.name') }}</span>
          <input v-model="name" class="input" maxlength="80" data-field="name" />
        </label>
        <label class="check p2-field--wide">
          <input v-model="shared" type="checkbox" data-field="shared" />
          {{ t('dashboards.shared') }}
        </label>
        <p class="p2-field--wide muted">{{ t('dashboards.sharedHelp') }}</p>
        <p v-if="error !== ''" class="p2-field--wide p2-error" role="alert">{{ error }}</p>
      </form>
      <template #footer>
        <button type="button" class="btn" @click="createOpen = false">{{ t('p2common.actions.cancel') }}</button>
        <button type="button" class="btn btn--primary" data-action="create" :disabled="creating" @click="create">{{ t('p2common.actions.create') }}</button>
      </template>
    </AppDialog>
  </div>
</template>
