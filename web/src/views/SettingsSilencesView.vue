<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Silence } from '@/api/types'
import DataTable from '@/components/DataTable.vue'
import GlassCard from '@/components/GlassCard.vue'
import SilenceDialog from '@/components/settings/SilenceDialog.vue'
import MaintenanceWindows from '@/components/silences/MaintenanceWindows.vue'
import StatusPill from '@/components/StatusPill.vue'
import type { Column } from '@/components/table'
import { silenceStateTone } from '@/components/tone'
import { confirmAction } from '@/composables/useConfirm'
import { notifyError } from '@/composables/useErrorText'
import { useNow } from '@/composables/useNow'
import { useSilenceScope } from '@/composables/useSilenceScope'
import { isRecurring } from '@/models/maintenance'
import { silenceState } from '@/models/silences'
import { useOverviewStore } from '@/stores/overview'
import { useProbesStore } from '@/stores/probes'
import { useSettingsStore } from '@/stores/settings'
import { formatDateTime } from '@/utils/format'

// The hub's `active` flag is a snapshot taken by the list request, so the
// list is reloaded every minute and when the tab becomes visible again,
// but not while the tab is hidden or a load is still running.
const RELOAD_MS = 60_000

const { t, locale } = useI18n()
const store = useSettingsStore()
const overview = useOverviewStore()
const probes = useProbesStore()
const scopeText = useSilenceScope()
const now = useNow()
const open = ref(false)

function reload(): void {
  if (document.hidden || store.silencesLoading) return
  store.loadSilences().catch(() => {})
}

let timer: ReturnType<typeof setInterval> | undefined
onMounted(() => {
  store.loadSilences().catch(notifyError)
  overview.ensureLoaded().catch(notifyError)
  void probes.loadAll()
  timer = setInterval(reload, RELOAD_MS)
  document.addEventListener('visibilitychange', reload)
})
onBeforeUnmount(() => {
  clearInterval(timer)
  document.removeEventListener('visibilitychange', reload)
})

// Recurring windows are listed by MaintenanceWindows: their starts_at and
// ends_at bound the rule (ends_at 0 = no end), not one silence.
const oneShot = computed(() => store.silences.filter((s) => !isRecurring(s)))

const columns = computed<Column<Silence>[]>(() => [
  { key: 'scope', label: t('rules.scope.label'), text: scopeText },
  { key: 'starts_at', label: t('silences.startsAt'), sortable: true, text: (s) => formatDateTime(s.starts_at, locale.value) },
  { key: 'ends_at', label: t('silences.endsAt'), sortable: true, text: (s) => formatDateTime(s.ends_at, locale.value) },
  { key: 'reason', label: t('silences.reason') },
  { key: 'created_by', label: t('silences.createdBy') },
  { key: 'state', label: t('common.status') },
  { key: 'actions', label: t('common.actions') },
])

async function end(s: Silence): Promise<void> {
  const ok = await confirmAction({ title: t('silences.end'), message: t('silences.endConfirm'), confirmLabel: t('silences.end'), danger: true })
  if (!ok) return
  await store.deleteSilence(s.id).catch(notifyError)
}
</script>

<template>
  <div class="stack">
    <GlassCard :title="t('silences.title')">
      <template #actions>
        <button type="button" class="btn btn--primary btn--sm" @click="open = true">{{ t('silences.add') }}</button>
      </template>
      <p class="muted">{{ t('silences.explain') }}</p>
      <p v-if="store.silencesFailed && store.silencesLoadedAt > 0" class="notice notice--warn" role="status" data-notice="stale">{{ t('silences.stale') }} {{ t('silences.lastUpdated', { time: formatDateTime(store.silencesLoadedAt, locale) }) }}</p>
      <DataTable :columns="columns" :rows="oneShot" :row-key="(s: Silence) => s.id" :caption="t('silences.title')" :empty-text="t('silences.empty')">
        <template #cell-state="{ row }">
          <StatusPill :tone="silenceStateTone(silenceState(row, now))">{{ t(`silences.state.${silenceState(row, now)}`) }}</StatusPill>
        </template>
        <template #cell-actions="{ row }">
          <button type="button" class="btn btn--sm btn--ghost" @click="end(row)">{{ t('silences.end') }}</button>
        </template>
      </DataTable>
      <SilenceDialog v-model:open="open" />
    </GlassCard>
    <MaintenanceWindows />
  </div>
</template>
