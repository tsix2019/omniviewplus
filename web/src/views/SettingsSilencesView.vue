<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Silence } from '@/api/types'
import DataTable from '@/components/DataTable.vue'
import GlassCard from '@/components/GlassCard.vue'
import SilenceDialog from '@/components/settings/SilenceDialog.vue'
import StatusPill from '@/components/StatusPill.vue'
import type { Column } from '@/components/table'
import { confirmAction } from '@/composables/useConfirm'
import { notifyError } from '@/composables/useErrorText'
import { useNow } from '@/composables/useNow'
import { silenceState } from '@/models/silences'
import { useOverviewStore } from '@/stores/overview'
import { useSettingsStore } from '@/stores/settings'
import { formatDateTime } from '@/utils/format'

const { t, locale } = useI18n()
const store = useSettingsStore()
const overview = useOverviewStore()
const now = useNow()
const open = ref(false)

onMounted(() => {
  store.loadSilences().catch(notifyError)
  overview.ensureLoaded().catch(notifyError)
})

function scopeText(s: Silence): string {
  if (s.scope_type === 'group') return t('rules.scope.groupName', { name: s.scope_value })
  if (s.scope_type === 'device') return t('rules.scope.deviceName', { name: overview.deviceName(Number(s.scope_value)) })
  return t('rules.scope.global')
}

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
  <GlassCard :title="t('silences.title')">
    <template #actions>
      <button type="button" class="btn btn--primary btn--sm" @click="open = true">{{ t('silences.add') }}</button>
    </template>
    <p class="muted">{{ t('silences.explain') }}</p>
    <DataTable :columns="columns" :rows="store.silences" :row-key="(s: Silence) => s.id" :caption="t('silences.title')" :empty-text="t('silences.empty')">
      <template #cell-state="{ row }">
        <StatusPill :tone="silenceState(row, now) === 'active' ? 'warn' : 'info'">{{ t(`silences.state.${silenceState(row, now)}`) }}</StatusPill>
      </template>
      <template #cell-actions="{ row }">
        <button type="button" class="btn btn--sm btn--ghost" @click="end(row)">{{ t('silences.end') }}</button>
      </template>
    </DataTable>
    <SilenceDialog v-model:open="open" />
  </GlassCard>
</template>
