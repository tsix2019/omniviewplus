<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import type { DeviceSummary, EnrollToken, InstallCommands } from '@/api/types'
import DataTable from '@/components/DataTable.vue'
import GlassCard from '@/components/GlassCard.vue'
import OneTimeSecretDialog from '@/components/OneTimeSecretDialog.vue'
import DeviceEditDialog from '@/components/settings/DeviceEditDialog.vue'
import EnrollTokenDialog from '@/components/settings/EnrollTokenDialog.vue'
import StatusPill from '@/components/StatusPill.vue'
import type { Column } from '@/components/table'
import { pushToast } from '@/components/toast'
import { statusTone } from '@/components/tone'
import { confirmAction } from '@/composables/useConfirm'
import { notifyError } from '@/composables/useErrorText'
import { useNow } from '@/composables/useNow'
import { useOverviewStore } from '@/stores/overview'
import { useSettingsStore } from '@/stores/settings'
import { formatDateTime, formatRelative } from '@/utils/format'

const { t, locale } = useI18n()
const route = useRoute()
const overview = useOverviewStore()
const store = useSettingsStore()
const now = useNow()

const editOpen = ref(false)
const editing = ref<DeviceSummary | null>(null)
const enrollOpen = ref(false)
const secret = reactive({ open: false, title: '', label: '', value: '', install: null as InstallCommands | null, note: '' })

onMounted(() => {
  overview.load().catch(notifyError)
  store.loadEnrollTokens().catch(notifyError)
  if (route.query.add === '1') openAdd()
})

function openAdd(): void {
  editing.value = null
  editOpen.value = true
}

function openEdit(d: DeviceSummary): void {
  editing.value = d
  editOpen.value = true
}

// The token and install commands live in state only while their dialog is open.
watch(
  () => secret.open,
  (open) => {
    if (!open) Object.assign(secret, { title: '', label: '', value: '', install: null, note: '' })
  },
)

function showSecret(title: string, label: string, value: string, install: InstallCommands | null, note: string): void {
  Object.assign(secret, { open: true, title, label, value, install, note })
}

function onCreated(r: { device: { name: string }; token: string; install: InstallCommands }): void {
  showSecret(t('settings.devices.created', { name: r.device.name }), t('settings.devices.token'), r.token, r.install, `${t('settings.devices.installNote')} ${t('settings.devices.publicUrlHint')}`)
  overview.load().catch(notifyError)
}

async function rotate(d: DeviceSummary): Promise<void> {
  const ok = await confirmAction({ title: t('settings.devices.rotate'), message: t('settings.devices.rotateConfirm', { name: d.name }), confirmLabel: t('settings.devices.rotate'), danger: true })
  if (!ok) return
  try {
    const r = await store.rotateDeviceToken(d.id)
    showSecret(t('settings.devices.rotated', { name: d.name }), t('settings.devices.token'), r.token, r.install, `${t('settings.devices.installNote')} ${t('settings.devices.publicUrlHint')}`)
  } catch (e) {
    notifyError(e)
  }
}

async function remove(d: DeviceSummary): Promise<void> {
  const ok = await confirmAction({ title: t('settings.devices.delete'), message: t('settings.devices.deleteConfirm', { name: d.name }), confirmLabel: t('common.delete'), danger: true })
  if (!ok) return
  try {
    await store.deleteDevice(d.id)
    pushToast({ kind: 'success', message: t('common.deleted') })
    await overview.load()
  } catch (e) {
    notifyError(e)
  }
}

function onEnrollCreated(r: { enroll_token: EnrollToken; token: string; install: InstallCommands }): void {
  showSecret(t('settings.enroll.created', { name: r.enroll_token.name }), t('settings.enroll.token'), r.token, r.install, `${t('settings.enroll.installNote')} ${t('settings.devices.publicUrlHint')}`)
}

async function removeToken(tok: EnrollToken): Promise<void> {
  const ok = await confirmAction({ title: t('settings.enroll.delete'), message: t('settings.enroll.deleteConfirm', { name: tok.name }), confirmLabel: t('common.delete'), danger: true })
  if (!ok) return
  try {
    await store.deleteEnrollToken(tok.id)
  } catch (e) {
    notifyError(e)
  }
}

const deviceColumns = computed<Column<DeviceSummary>[]>(() => [
  { key: 'name', label: t('settings.devices.name'), sortable: true },
  { key: 'group', label: t('settings.devices.group'), sortable: true },
  { key: 'status', label: t('common.status'), sortable: true },
  { key: 'agent_version', label: t('settings.devices.agent'), sortable: true },
  { key: 'last_seen', label: t('overview.col.lastSeen'), sortable: true, text: (d) => formatRelative(d.last_seen, now.value, locale.value) },
  { key: 'actions', label: t('common.actions') },
])

const tokenColumns = computed<Column<EnrollToken>[]>(() => [
  { key: 'name', label: t('settings.enroll.name'), sortable: true },
  { key: 'group', label: t('settings.devices.group') },
  { key: 'uses', label: t('settings.enroll.uses'), align: 'end', text: (e) => `${e.uses} / ${e.max_uses === 0 ? '∞' : e.max_uses}` },
  { key: 'expires_at', label: t('settings.enroll.expires'), text: (e) => (e.expires_at === null ? t('common.never') : formatDateTime(e.expires_at, locale.value)) },
  { key: 'created_at', label: t('common.created'), text: (e) => formatDateTime(e.created_at, locale.value) },
  { key: 'actions', label: t('common.actions') },
])
</script>

<template>
  <GlassCard :title="t('settings.devices.title')">
    <template #actions>
      <button type="button" class="btn btn--primary btn--sm" @click="openAdd">{{ t('settings.devices.add') }}</button>
    </template>
    <DataTable :columns="deviceColumns" :rows="overview.devices" :row-key="(d: DeviceSummary) => d.id" :caption="t('settings.devices.title')" :empty-text="t('settings.devices.empty')">
      <template #cell-name="{ row }">
        <RouterLink class="link" :to="{ name: 'device', params: { id: row.id } }">{{ row.name }}</RouterLink>
      </template>
      <template #cell-status="{ row }">
        <StatusPill :tone="statusTone(row.status)">{{ t(`status.${row.status}`) }}</StatusPill>
      </template>
      <template #cell-actions="{ row }">
        <div class="row">
          <button type="button" class="btn btn--sm btn--ghost" @click="openEdit(row)">{{ t('common.edit') }}</button>
          <button type="button" class="btn btn--sm btn--ghost" @click="rotate(row)">{{ t('settings.devices.rotate') }}</button>
          <button type="button" class="btn btn--sm btn--ghost" @click="remove(row)">{{ t('common.delete') }}</button>
        </div>
      </template>
    </DataTable>
  </GlassCard>

  <GlassCard :title="t('settings.enroll.title')">
    <template #actions>
      <button type="button" class="btn btn--sm" @click="enrollOpen = true">{{ t('settings.enroll.add') }}</button>
    </template>
    <p class="muted">{{ t('settings.enroll.explain') }}</p>
    <DataTable :columns="tokenColumns" :rows="store.enrollTokens" :row-key="(e: EnrollToken) => e.id" :caption="t('settings.enroll.title')" :empty-text="t('settings.enroll.empty')">
      <template #cell-actions="{ row }">
        <button type="button" class="btn btn--sm btn--ghost" @click="removeToken(row)">{{ t('common.delete') }}</button>
      </template>
    </DataTable>
  </GlassCard>

  <DeviceEditDialog v-model:open="editOpen" :device="editing" :groups="overview.groups" @created="onCreated" @saved="overview.load().catch(notifyError)" />
  <EnrollTokenDialog v-model:open="enrollOpen" :groups="overview.groups" @created="onEnrollCreated" />
  <OneTimeSecretDialog v-model:open="secret.open" :title="secret.title" :secret="secret.value" :secret-label="secret.label" :install="secret.install" :note="secret.note" />
</template>
