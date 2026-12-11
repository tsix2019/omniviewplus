<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { User } from '@/api/types'
import DataTable from '@/components/DataTable.vue'
import GlassCard from '@/components/GlassCard.vue'
import UserDialog from '@/components/settings/UserDialog.vue'
import StatusPill from '@/components/StatusPill.vue'
import type { Column } from '@/components/table'
import { confirmAction } from '@/composables/useConfirm'
import { notifyError } from '@/composables/useErrorText'
import { useAuthStore } from '@/stores/auth'
import { useSettingsStore } from '@/stores/settings'
import { formatDateTime } from '@/utils/format'

const { t, locale } = useI18n()
const store = useSettingsStore()
const auth = useAuthStore()
const open = ref(false)
const editing = ref<User | null>(null)

onMounted(() => store.loadUsers().catch(notifyError))

const columns = computed<Column<User>[]>(() => [
  { key: 'username', label: t('users.username'), sortable: true },
  { key: 'role', label: t('users.role'), sortable: true, text: (u) => t(`roles.${u.role}`) },
  { key: 'totp_enabled', label: t('users.totp'), text: (u) => (u.totp_enabled ? t('common.on') : t('common.off')) },
  { key: 'state', label: t('common.status') },
  { key: 'created_at', label: t('common.created'), sortable: true, text: (u) => formatDateTime(u.created_at, locale.value) },
  { key: 'actions', label: t('common.actions') },
])

function add(): void {
  editing.value = null
  open.value = true
}

function edit(u: User): void {
  editing.value = u
  open.value = true
}

async function remove(u: User): Promise<void> {
  const ok = await confirmAction({ title: t('users.delete'), message: t('users.deleteConfirm', { name: u.username }), confirmLabel: t('common.delete'), danger: true })
  if (!ok) return
  await store.deleteUser(u.id).catch(notifyError)
}
</script>

<template>
  <GlassCard :title="t('users.title')">
    <template #actions>
      <button type="button" class="btn btn--primary btn--sm" @click="add">{{ t('users.add') }}</button>
    </template>
    <DataTable :columns="columns" :rows="store.users" :row-key="(u: User) => u.id" :caption="t('users.title')">
      <template #cell-state="{ row }">
        <StatusPill v-if="row.disabled" tone="muted">{{ t('users.stateDisabled') }}</StatusPill>
        <StatusPill v-else-if="row.must_change_password" tone="warn">{{ t('users.stateMustChange') }}</StatusPill>
        <StatusPill v-else tone="ok">{{ t('users.stateActive') }}</StatusPill>
      </template>
      <template #cell-actions="{ row }">
        <div class="row">
          <button type="button" class="btn btn--sm btn--ghost" @click="edit(row)">{{ t('common.edit') }}</button>
          <button v-if="row.id !== auth.user?.id" type="button" class="btn btn--sm btn--ghost" @click="remove(row)">{{ t('common.delete') }}</button>
        </div>
      </template>
    </DataTable>
    <UserDialog v-model:open="open" :user="editing" />
  </GlassCard>
</template>
