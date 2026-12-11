<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Channel } from '@/api/types'
import DataTable from '@/components/DataTable.vue'
import GlassCard from '@/components/GlassCard.vue'
import ChannelDialog from '@/components/settings/ChannelDialog.vue'
import StatusPill from '@/components/StatusPill.vue'
import type { Column } from '@/components/table'
import { pushToast } from '@/components/toast'
import { severityTone } from '@/components/tone'
import { confirmAction } from '@/composables/useConfirm'
import { notifyError } from '@/composables/useErrorText'
import { useSettingsStore } from '@/stores/settings'

const { t } = useI18n()
const store = useSettingsStore()
const open = ref(false)
const editing = ref<Channel | null>(null)
const testing = ref<number | null>(null)

onMounted(() => store.loadChannels().catch(notifyError))

const columns = computed<Column<Channel>[]>(() => [
  { key: 'name', label: t('channels.name'), sortable: true },
  { key: 'type', label: t('channels.typeLabel'), sortable: true, text: (c) => t(`channels.type.${c.type}`) },
  { key: 'min_severity', label: t('channels.minSeverity') },
  { key: 'enabled', label: t('common.status') },
  { key: 'actions', label: t('common.actions') },
])

function add(): void {
  editing.value = null
  open.value = true
}

function edit(c: Channel): void {
  editing.value = c
  open.value = true
}

async function test(c: Channel): Promise<void> {
  testing.value = c.id
  try {
    const r = await store.testChannel(c.id)
    pushToast(r.ok ? { kind: 'success', message: t('channels.testOk', { name: c.name }) } : { kind: 'error', message: t('channels.testFailed', { name: c.name, error: r.error }) })
  } catch (e) {
    notifyError(e)
  } finally {
    testing.value = null
  }
}

async function remove(c: Channel): Promise<void> {
  const ok = await confirmAction({ title: t('channels.delete'), message: t('channels.deleteConfirm', { name: c.name }), confirmLabel: t('common.delete'), danger: true })
  if (!ok) return
  await store.deleteChannel(c.id).catch(notifyError)
}
</script>

<template>
  <GlassCard :title="t('channels.title')">
    <template #actions>
      <button type="button" class="btn btn--primary btn--sm" @click="add">{{ t('channels.add') }}</button>
    </template>
    <DataTable :columns="columns" :rows="store.channels" :row-key="(c: Channel) => c.id" :caption="t('channels.title')" :empty-text="t('channels.empty')">
      <template #cell-min_severity="{ row }">
        <StatusPill :tone="severityTone(row.min_severity)">{{ t(`severity.${row.min_severity}`) }}</StatusPill>
      </template>
      <template #cell-enabled="{ row }">
        <StatusPill :tone="row.enabled ? 'ok' : 'muted'">{{ row.enabled ? t('common.enabled') : t('common.disabled') }}</StatusPill>
      </template>
      <template #cell-actions="{ row }">
        <div class="row">
          <button type="button" class="btn btn--sm btn--ghost" :disabled="testing === row.id" @click="test(row)">{{ t('channels.test') }}</button>
          <button type="button" class="btn btn--sm btn--ghost" @click="edit(row)">{{ t('common.edit') }}</button>
          <button type="button" class="btn btn--sm btn--ghost" @click="remove(row)">{{ t('common.delete') }}</button>
        </div>
      </template>
    </DataTable>
    <ChannelDialog v-model:open="open" :channel="editing" />
  </GlassCard>
</template>
