<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Backup } from '@/api/types'
import DataTable from '@/components/DataTable.vue'
import GlassCard from '@/components/GlassCard.vue'
import McpSettingsCard from '@/components/mcp/McpSettingsCard.vue'
import OidcSettingsCard from '@/components/sso/OidcSettingsCard.vue'
import S3StatusCard from '@/components/sso/S3StatusCard.vue'
import type { Column } from '@/components/table'
import { pushToast } from '@/components/toast'
import { notifyError } from '@/composables/useErrorText'
import { useAboutStore } from '@/stores/about'
import { useSettingsStore } from '@/stores/settings'
import { formatBytes, formatDateTime } from '@/utils/format'

const { t, locale } = useI18n()
const store = useSettingsStore()
const about = useAboutStore()
const backingUp = ref(false)

onMounted(() => {
  store.loadBackups().catch(notifyError)
  about.load().catch(notifyError)
})

const columns = computed<Column<Backup>[]>(() => [
  { key: 'name', label: t('system.file') },
  { key: 'size', label: t('system.size'), align: 'end', text: (b) => formatBytes(b.size) },
  { key: 'created_at', label: t('common.created'), sortable: true, text: (b) => formatDateTime(b.created_at, locale.value) },
  { key: 'download', label: t('common.actions') },
])

function checkUpdate(): void {
  about.checkNow().catch(notifyError)
}

async function backup(): Promise<void> {
  backingUp.value = true
  try {
    const b = await store.createBackup()
    pushToast({ kind: 'success', message: t('system.backupDone', { name: b.name }) })
  } catch (e) {
    notifyError(e)
  } finally {
    backingUp.value = false
  }
}
</script>

<template>
  <GlassCard :title="t('system.backups')">
    <template #actions>
      <button type="button" class="btn btn--primary btn--sm" :disabled="backingUp" @click="backup">{{ t('system.backupNow') }}</button>
    </template>
    <p class="muted">{{ t('system.backupExplain') }}</p>
    <DataTable :columns="columns" :rows="store.backups" :row-key="(b: Backup) => b.name" :caption="t('system.backups')" :empty-text="t('system.noBackups')">
      <template #cell-name="{ row }"><code>{{ row.name }}</code></template>
      <template #cell-download="{ row }">
        <a class="btn btn--sm btn--ghost" :href="`/api/v1/system/backups/${encodeURIComponent(row.name)}`" :download="row.name">{{ t('system.download') }}</a>
      </template>
    </DataTable>
  </GlassCard>

  <S3StatusCard />

  <GlassCard :title="t('about.update')">
    <template #actions>
      <button type="button" class="btn btn--sm" :disabled="about.checking || !about.about?.update.enabled" @click="checkUpdate">
        {{ about.checking ? t('about.checking') : t('about.checkNow') }}
      </button>
    </template>
    <dl v-if="about.about" class="kv">
      <dt>{{ t('about.version') }}</dt>
      <dd class="mono">{{ about.about.version }}</dd>
      <dt>{{ t('about.latest') }}</dt>
      <dd class="mono">{{ about.about.update.latest ?? '—' }}</dd>
      <dt>{{ t('about.checkedAt') }}</dt>
      <dd>{{ formatDateTime(about.about.update.checked_at, locale) }}</dd>
      <dt>{{ t('system.updateCheck') }}</dt>
      <dd>{{ about.about.update.enabled ? t('common.on') : t('common.off') }}</dd>
    </dl>
    <p v-if="about.about?.update.available" class="notice notice--info">{{ t('about.available', { version: about.about.update.latest ?? '' }) }}</p>
    <RouterLink class="link" :to="{ name: 'about' }">{{ t('system.aboutLink') }}</RouterLink>
  </GlassCard>

  <OidcSettingsCard />

  <McpSettingsCard />
</template>
