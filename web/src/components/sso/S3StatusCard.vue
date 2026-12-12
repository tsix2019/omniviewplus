<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { apiFetch } from '@/api/client'
import type { Schemas } from '@/api/types'
import GlassCard from '@/components/GlassCard.vue'
import HintBox from '@/components/p2/HintBox.vue'
import StatusPill from '@/components/StatusPill.vue'
import { DASH, formatDateTime } from '@/utils/format'

type S3Status = Schemas['S3BackupStatus']

const { t, locale } = useI18n()
const status = ref<S3Status | null>(null)
const failed = ref(false)

// Unconfigured, the hub may still report the result of an earlier run.
const hasLastRun = computed(() => status.value !== null && (status.value.last_upload_at > 0 || status.value.last_error !== ''))
const plainHttp = computed(() => status.value?.endpoint.startsWith('http://') === true)

onMounted(async () => {
  try {
    status.value = await apiFetch<S3Status>('GET', '/api/v1/system/s3')
  } catch {
    failed.value = true
  }
})
</script>

<template>
  <GlassCard :title="t('s3.title')">
    <template v-if="status?.configured" #actions>
      <StatusPill v-if="plainHttp" tone="warn">{{ t('s3.insecure') }}</StatusPill>
      <StatusPill v-if="status.last_error !== ''" tone="crit">{{ t('s3.failing') }}</StatusPill>
      <StatusPill v-else-if="status.last_upload_at > 0" tone="ok">{{ t('s3.ok') }}</StatusPill>
      <StatusPill v-else tone="muted">{{ t('s3.notRun') }}</StatusPill>
    </template>
    <HintBox v-if="failed" kind="error" />
    <p v-else-if="!status" class="muted">{{ t('p2common.state.loading') }}</p>
    <template v-else-if="!status.configured">
      <HintBox kind="no_data" :message="t('s3.off')" />
      <template v-if="hasLastRun">
        <p class="muted">{{ t('s3.earlierRun') }}</p>
        <dl class="kv">
          <dt>{{ t('s3.lastUpload') }}</dt>
          <dd>{{ status.last_upload_at > 0 ? formatDateTime(status.last_upload_at, locale) : t('s3.never') }}</dd>
          <dt>{{ t('s3.lastObject') }}</dt>
          <dd class="mono">{{ status.last_object || DASH }}</dd>
          <dt>{{ t('s3.lastError') }}</dt>
          <dd>{{ status.last_error || DASH }}</dd>
        </dl>
      </template>
    </template>
    <template v-else>
      <p class="muted">{{ t('s3.readOnly') }}</p>
      <dl class="kv s3-list">
        <dt>{{ t('s3.endpoint') }}</dt>
        <dd class="mono">{{ status.endpoint }}</dd>
        <dt>{{ t('s3.region') }}</dt>
        <dd>{{ status.region || DASH }}</dd>
        <dt>{{ t('s3.bucket') }}</dt>
        <dd class="mono">{{ status.bucket }}</dd>
        <dt>{{ t('s3.prefix') }}</dt>
        <dd class="mono">{{ status.prefix || DASH }}</dd>
        <dt>{{ t('s3.keep') }}</dt>
        <dd>{{ status.keep }}</dd>
        <dt>{{ t('s3.lastUpload') }}</dt>
        <dd>{{ status.last_upload_at > 0 ? formatDateTime(status.last_upload_at, locale) : t('s3.never') }}</dd>
        <dt>{{ t('s3.lastObject') }}</dt>
        <dd class="mono">{{ status.last_object || DASH }}</dd>
        <dt>{{ t('s3.lastError') }}</dt>
        <dd :class="{ 's3-error': status.last_error !== '' }">{{ status.last_error || DASH }}</dd>
      </dl>
    </template>
  </GlassCard>
</template>

<style scoped>
.s3-list dd {
  overflow-wrap: anywhere;
}

.s3-error {
  color: var(--ovp-crit);
}
</style>
