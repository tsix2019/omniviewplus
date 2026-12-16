<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Channel } from '@/api/types'
import GlassCard from '@/components/GlassCard.vue'
import ReportDialog from '@/components/settings/ReportDialog.vue'
import StatusPill from '@/components/StatusPill.vue'
import { pushToast } from '@/components/toast'
import { confirmAction } from '@/composables/useConfirm'
import { errorText, notifyError } from '@/composables/useErrorText'
import { deleteReport, listReports, minuteToTime, periodLabel, sendNowErrorKey, sendReportNow, weekdayNames, type Report } from '@/models/reports'
import { useOverviewStore } from '@/stores/overview'
import { useSettingsStore } from '@/stores/settings'
import { formatDateTime } from '@/utils/format'

// The report list: reports, the channels they name and the device directory
// load together. The route and its navigation entry need the operator role,
// as every report route of the hub does.
const { t, locale } = useI18n()
const settings = useSettingsStore()
const directory = useOverviewStore()

const reports = ref<Report[]>([])
const loading = ref(true)
const loadError = ref('')
const dialogOpen = ref(false)
const editing = ref<Report | null>(null)
const sendingId = ref<number | null>(null)

async function load(): Promise<void> {
  loading.value = true
  loadError.value = ''
  try {
    const [list] = await Promise.all([listReports(), settings.loadChannels(), directory.ensureLoaded()])
    reports.value = list
  } catch (err) {
    loadError.value = errorText(err)
  } finally {
    loading.value = false
  }
}

onMounted(load)

function scheduleText(r: Report): string {
  const when = r.period === 'weekly' ? (weekdayNames(locale.value)[r.send_weekday - 1] ?? '') : t('reports.monthDay', { day: r.send_day })
  return `${when} ${minuteToTime(r.send_minute)} (${r.tz})`
}

function scopeText(r: Report): string {
  if (r.scope_type === 'group') return t('reports.scopeGroup', { name: r.scope_value })
  if (r.scope_type === 'device') return t('reports.scopeDevice', { name: directory.deviceName(Number(r.scope_value)) })
  return t('reports.scopeType.global')
}

function channelText(r: Report): string {
  if (r.channel_ids.length === 0) return r.enabled ? t('reports.allChannels') : t('reports.chooseChannels')
  return r.channel_ids.map((id) => settings.channels.find((c: Channel) => c.id === id)?.name ?? `#${id}`).join(', ')
}

function openCreate(): void {
  editing.value = null
  dialogOpen.value = true
}

function openEdit(r: Report): void {
  editing.value = r
  dialogOpen.value = true
}

function onSaved(saved: Report): void {
  const i = reports.value.findIndex((r) => r.id === saved.id)
  if (i >= 0) reports.value.splice(i, 1, saved)
  else reports.value = [...reports.value, saved].sort((a, b) => a.id - b.id)
}

async function sendNow(r: Report): Promise<void> {
  sendingId.value = r.id
  try {
    const doc = await sendReportNow(r.id)
    pushToast({ kind: 'success', message: t('reports.sentNow', { name: r.name, period: periodLabel(doc) }) })
  } catch (err) {
    const key = sendNowErrorKey(err)
    pushToast({ kind: 'error', message: key ? t(key) : errorText(err) })
  } finally {
    sendingId.value = null
  }
}

async function remove(r: Report): Promise<void> {
  const ok = await confirmAction({
    title: t('reports.deleteTitle'),
    message: t('reports.confirmDelete', { name: r.name }),
    confirmLabel: t('reports.delete'),
    danger: true,
  })
  if (!ok) return
  try {
    await deleteReport(r.id)
    reports.value = reports.value.filter((x) => x.id !== r.id)
    pushToast({ kind: 'success', message: t('reports.deleted') })
  } catch (err) {
    notifyError(err)
  }
}
</script>

<template>
  <GlassCard :title="t('reports.title')">
    <template #actions>
      <button type="button" class="btn btn--primary btn--sm" data-action="new" @click="openCreate">{{ t('reports.new') }}</button>
    </template>
    <p class="muted">{{ t('reports.intro') }}</p>

    <p v-if="loading" class="muted" role="status">{{ t('common.loading') }}</p>
    <p v-else-if="loadError" class="notice notice--crit" role="alert">{{ loadError }}</p>
    <p v-else-if="reports.length === 0" class="muted" data-test="reports-empty">{{ t('reports.empty') }}</p>
    <div v-else class="p2-table-wrap">
      <table class="p2-table">
        <caption class="sr-only">{{ t('reports.title') }}</caption>
        <thead>
          <tr>
            <th scope="col">{{ t('reports.col.name') }}</th>
            <th scope="col">{{ t('reports.col.schedule') }}</th>
            <th scope="col">{{ t('reports.col.scope') }}</th>
            <th scope="col">{{ t('reports.col.channels') }}</th>
            <th scope="col">{{ t('reports.col.lastSent') }}</th>
            <th scope="col">{{ t('reports.col.actions') }}</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="r in reports" :key="r.id" :data-report="r.id">
            <th :id="`report-name-${r.id}`" scope="row" class="report__name">
              {{ r.name }}
              <small class="muted">{{ t(`reports.period.${r.period}`) }}</small>
              <StatusPill v-if="!r.enabled" tone="muted">{{ t('reports.notScheduled') }}</StatusPill>
            </th>
            <td>{{ scheduleText(r) }}</td>
            <td>{{ scopeText(r) }}</td>
            <td>{{ channelText(r) }}</td>
            <td>{{ r.last_sent_at ? formatDateTime(r.last_sent_at, locale) : t('reports.never') }}</td>
            <td>
              <div class="row report__actions">
                <button type="button" class="btn btn--sm btn--ghost" data-action="edit" :aria-describedby="`report-name-${r.id}`" @click="openEdit(r)">
                  {{ t('reports.edit') }}
                </button>
                <button
                  type="button"
                  class="btn btn--sm btn--ghost"
                  data-action="send"
                  :disabled="sendingId === r.id"
                  :aria-busy="sendingId === r.id"
                  :aria-describedby="`report-name-${r.id}`"
                  @click="sendNow(r)"
                >
                  {{ sendingId === r.id ? t('reports.sending') : t('reports.sendNow') }}
                </button>
                <RouterLink
                  class="btn btn--sm btn--ghost"
                  data-action="history"
                  :to="{ name: 'settings-report-history', params: { id: r.id } }"
                  :aria-describedby="`report-name-${r.id}`"
                >
                  {{ t('reports.history') }}
                </RouterLink>
                <button type="button" class="btn btn--sm btn--ghost" data-action="delete" :aria-describedby="`report-name-${r.id}`" @click="remove(r)">
                  {{ t('reports.delete') }}
                </button>
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
    <ReportDialog v-model:open="dialogOpen" :report="editing" :channels="settings.channels" @saved="onSaved" />
  </GlassCard>
</template>

<style scoped>
.report__name {
  font-weight: var(--ovp-weight-medium);
  color: var(--ovp-text);
}

.report__name small {
  display: block;
  font-weight: normal;
}

.report__actions .btn {
  white-space: nowrap;
}
</style>
