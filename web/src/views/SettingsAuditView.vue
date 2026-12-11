<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { AuditEntry } from '@/api/types'
import DataTable from '@/components/DataTable.vue'
import GlassCard from '@/components/GlassCard.vue'
import type { Column } from '@/components/table'
import { notifyError } from '@/composables/useErrorText'
import { useSettingsStore } from '@/stores/settings'
import { DASH, formatDateTime } from '@/utils/format'

const { t, locale } = useI18n()
const store = useSettingsStore()
const busy = ref(false)

onMounted(() => store.loadAudit().catch(notifyError))

function detail(e: AuditEntry): string {
  const s = JSON.stringify(e.detail)
  return s === '{}' ? DASH : s
}

const columns = computed<Column<AuditEntry>[]>(() => [
  { key: 'at', label: t('audit.time'), text: (e) => formatDateTime(e.at, locale.value) },
  { key: 'username', label: t('audit.user'), text: (e) => e.username || t('audit.system') },
  { key: 'ip', label: t('audit.ip') },
  { key: 'action', label: t('audit.action') },
  { key: 'target', label: t('audit.target') },
  { key: 'detail', label: t('audit.detail') },
])

async function more(): Promise<void> {
  busy.value = true
  try {
    await store.loadAudit(true)
  } catch (e) {
    notifyError(e)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <GlassCard :title="t('audit.title')">
    <DataTable :columns="columns" :rows="store.audit" :row-key="(e: AuditEntry) => e.id" :caption="t('audit.title')" :empty-text="t('common.noData')">
      <template #cell-action="{ row }"><code>{{ row.action }}</code></template>
      <template #cell-detail="{ row }">
        <code class="audit__detail" :title="detail(row)">{{ detail(row) }}</code>
      </template>
    </DataTable>
    <div v-if="store.auditCursor" class="audit__more">
      <button type="button" class="btn" :disabled="busy" @click="more">{{ t('common.loadMore') }}</button>
    </div>
  </GlassCard>
</template>

<style scoped>
.audit__detail {
  display: inline-block;
  max-width: 360px;
  overflow: hidden;
  text-overflow: ellipsis;
  vertical-align: bottom;
}

.audit__more {
  display: flex;
  justify-content: center;
}
</style>
