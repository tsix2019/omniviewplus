<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import HintBox from '@/components/p2/HintBox.vue'
import StatusPill from '@/components/StatusPill.vue'
import IncidentsPanel from '@/components/statuspages/IncidentsPanel.vue'
import StatusPageForm from '@/components/statuspages/StatusPageForm.vue'
import { MAX_PAGES, publicPath, type StatusPage } from '@/models/statusPages'
import { pushToast } from '@/components/toast'
import GlassCard from '@/components/GlassCard.vue'
import { notifyError } from '@/composables/useErrorText'
import { useOverviewStore } from '@/stores/overview'
import { useProbesStore } from '@/stores/probes'
import { useStatusPagesStore } from '@/stores/statusPages'
import { confirmAction } from '@/composables/useConfirm'
import { DASH } from '@/utils/format'

// StatusPagesView manages the public status pages and their incidents. It
// loads the device and probe lists once for the form's item pickers; the
// list is reloaded on every visit, so items the hub pruned when their device
// or probe was deleted are gone from the counts.

const { t } = useI18n()
const store = useStatusPagesStore()
const directory = useOverviewStore()
const probes = useProbesStore()

const formOpen = ref(false)
const editing = ref<StatusPage | null>(null)
const incidentsFor = ref<number | null>(null)
const incidentsPage = computed(() => store.pages.find((p) => p.id === incidentsFor.value) ?? null)
const atLimit = computed(() => store.pages.length >= MAX_PAGES)

function openNew(): void {
  editing.value = null
  formOpen.value = true
}
function openEdit(p: StatusPage): void {
  editing.value = p
  formOpen.value = true
}

async function remove(p: StatusPage): Promise<void> {
  if (!(await confirmAction({ title: t('p2common.confirmTitle'), message: t('statusPages.confirmDelete', { name: p.title }), danger: true }))) return
  try {
    await store.remove(p.id)
    if (incidentsFor.value === p.id) incidentsFor.value = null
    pushToast({ kind: 'success', message: t('p2common.deleted') })
  } catch (err) {
    notifyError(err)
  }
}

onMounted(() => {
  void store.loadAll()
  void directory.ensureLoaded().catch(() => undefined)
  void probes.loadAll()
})
</script>

<template>
  <div class="stack">
    <GlassCard :title="t('statusPages.title')">
      <template #actions>
        <button type="button" class="btn btn--primary btn--sm" data-action="new" :disabled="atLimit" @click="openNew">{{ t('statusPages.new') }}</button>
      </template>
      <p v-if="atLimit" class="muted">{{ t('statusPages.errors.limit') }}</p>
      <HintBox v-if="store.failed" kind="error" />
      <p v-else-if="store.pages.length === 0" class="muted">{{ store.loading ? t('p2common.state.loading') : t('statusPages.empty') }}</p>
      <div v-else class="p2-table-wrap">
        <table class="p2-table">
          <caption class="sr-only">{{ t('statusPages.title') }}</caption>
          <thead>
            <tr>
              <th scope="col">{{ t('statusPages.col.title') }}</th>
              <th scope="col">{{ t('statusPages.col.address') }}</th>
              <th scope="col">{{ t('statusPages.col.state') }}</th>
              <th scope="col">{{ t('statusPages.col.domain') }}</th>
              <th scope="col" class="p2-num">{{ t('statusPages.col.items') }}</th>
              <th scope="col">{{ t('statusPages.col.actions') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="p in store.pages" :key="p.id">
              <th scope="row" class="sp-title">{{ p.title }}</th>
              <td>
                <!-- A full page load: the public page is a separate entry, not a panel route. -->
                <a v-if="p.published" data-public class="link" :href="publicPath(p.slug)" target="_blank" rel="noopener noreferrer">{{ publicPath(p.slug) }}</a>
                <!-- A draft answers 404 to everyone, so it is not linked. -->
                <span v-else class="muted">{{ publicPath(p.slug) }}</span>
              </td>
              <td>
                <StatusPill :tone="p.published ? 'ok' : 'muted'">{{ p.published ? t('statusPages.published') : t('statusPages.draft') }}</StatusPill>
              </td>
              <td>{{ p.domain || DASH }}</td>
              <td class="p2-num">{{ p.items.length }}</td>
              <td>
                <span class="row">
                  <button type="button" class="btn btn--ghost btn--sm" data-action="edit" @click="openEdit(p)">{{ t('p2common.actions.edit') }}</button>
                  <button type="button" class="btn btn--ghost btn--sm" data-action="incidents" :aria-pressed="incidentsFor === p.id" @click="incidentsFor = p.id">
                    {{ t('statusPages.incidents') }}
                  </button>
                  <button type="button" class="btn btn--danger btn--sm" data-action="delete" @click="remove(p)">{{ t('p2common.actions.delete') }}</button>
                </span>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </GlassCard>

    <IncidentsPanel v-if="incidentsPage" :page="incidentsPage" />
    <StatusPageForm v-model:open="formOpen" :page="editing" />
  </div>
</template>

<style scoped>
.sp-title { overflow-wrap: anywhere; }
</style>
