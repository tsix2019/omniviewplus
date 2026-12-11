<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Rule } from '@/api/types'
import DataTable from '@/components/DataTable.vue'
import GlassCard from '@/components/GlassCard.vue'
import RuleDialog from '@/components/settings/RuleDialog.vue'
import StatusPill from '@/components/StatusPill.vue'
import type { Column } from '@/components/table'
import { severityTone } from '@/components/tone'
import { confirmAction } from '@/composables/useConfirm'
import { notifyError } from '@/composables/useErrorText'
import { ruleCondition } from '@/models/rules'
import { useOverviewStore } from '@/stores/overview'
import { useSettingsStore } from '@/stores/settings'

const { t } = useI18n()
const store = useSettingsStore()
const overview = useOverviewStore()
const open = ref(false)
const editing = ref<Rule | null>(null)

onMounted(() => {
  store.loadRules().catch(notifyError)
  store.loadChannels().catch(notifyError)
  overview.ensureLoaded().catch(notifyError)
})

function scopeText(r: Rule): string {
  if (r.scope_type === 'group') return t('rules.scope.groupName', { name: r.scope_value })
  if (r.scope_type === 'device') return t('rules.scope.deviceName', { name: overview.deviceName(Number(r.scope_value)) })
  return t('rules.scope.global')
}

function conditionText(r: Rule): string {
  const c = ruleCondition(r)
  const params = c.params.metric ? { ...c.params, metric: t(c.params.metric) } : c.params
  return t(c.key, params)
}

function channelText(r: Rule): string {
  if (r.channel_ids.length === 0) return t('rules.allChannels')
  return r.channel_ids.map((id) => store.channels.find((c) => c.id === id)?.name ?? `#${id}`).join(', ')
}

const columns = computed<Column<Rule>[]>(() => [
  { key: 'name', label: t('rules.name'), sortable: true },
  { key: 'scope', label: t('rules.scope.label'), text: scopeText },
  { key: 'condition', label: t('rules.condition'), text: conditionText },
  { key: 'severity', label: t('common.severity') },
  { key: 'channels', label: t('rules.channels'), text: channelText },
  { key: 'enabled', label: t('common.status') },
  { key: 'actions', label: t('common.actions') },
])

function add(): void {
  editing.value = null
  open.value = true
}

function edit(r: Rule): void {
  editing.value = r
  open.value = true
}

async function remove(r: Rule): Promise<void> {
  const ok = await confirmAction({ title: t('rules.delete'), message: t('rules.deleteConfirm', { name: r.name }), confirmLabel: t('common.delete'), danger: true })
  if (!ok) return
  await store.deleteRule(r.id).catch(notifyError)
}
</script>

<template>
  <GlassCard :title="t('rules.title')">
    <template #actions>
      <button type="button" class="btn btn--primary btn--sm" @click="add">{{ t('rules.add') }}</button>
    </template>
    <p class="muted">{{ t('rules.explain') }}</p>
    <DataTable :columns="columns" :rows="store.rules" :row-key="(r: Rule) => r.id" :caption="t('rules.title')" :empty-text="t('rules.empty')">
      <template #cell-severity="{ row }">
        <StatusPill :tone="row.kind === 'probe' ? 'muted' : severityTone(row.severity)">
          {{ row.kind === 'probe' ? t('rules.probeSeverity') : t(`severity.${row.severity}`) }}
        </StatusPill>
      </template>
      <template #cell-enabled="{ row }">
        <StatusPill :tone="row.enabled ? 'ok' : 'muted'">{{ row.enabled ? t('common.enabled') : t('common.disabled') }}</StatusPill>
      </template>
      <template #cell-actions="{ row }">
        <div class="row">
          <button type="button" class="btn btn--sm btn--ghost" @click="edit(row)">{{ t('common.edit') }}</button>
          <button type="button" class="btn btn--sm btn--ghost" @click="remove(row)">{{ t('common.delete') }}</button>
        </div>
      </template>
    </DataTable>
    <RuleDialog v-model:open="open" :rule="editing" />
  </GlassCard>
</template>
