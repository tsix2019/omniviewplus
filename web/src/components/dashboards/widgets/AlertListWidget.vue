<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import HintBox from '@/components/p2/HintBox.vue'
import StatusPill from '@/components/StatusPill.vue'
import { severityTone } from '@/components/tone'
import type { AlertListOptions } from '@/models/dashboards'
import { formatDateTime } from '@/utils/format'
import { withQuery } from '@/api/query'
import { apiFetch } from '@/api/client'
import type { Schemas } from '@/api/types'

const REFRESH_MS = 60_000

const props = defineProps<{ options: AlertListOptions; title: string; height: number }>()
const { t, locale } = useI18n()
const items = ref<Schemas['Alert'][]>([])
const failed = ref(false)
const loaded = ref(false)
let seq = 0

async function load(): Promise<void> {
  const mine = ++seq
  try {
    const list = await apiFetch<Schemas['AlertList']>('GET', withQuery('/api/v1/alerts', { state: props.options.state, limit: props.options.limit }))
    if (mine !== seq) return
    items.value = list.items
    failed.value = false
  } catch {
    if (mine === seq) failed.value = true
  } finally {
    if (mine === seq) loaded.value = true
  }
}

watch(() => props.options, () => void load(), { deep: true, immediate: true })
let timer: ReturnType<typeof setInterval> | undefined
onMounted(() => {
  timer = setInterval(() => {
    if (!document.hidden) void load()
  }, REFRESH_MS)
})
onBeforeUnmount(() => clearInterval(timer))
</script>

<template>
  <HintBox v-if="failed" kind="error" />
  <p v-else-if="!loaded" class="muted">{{ t('p2common.state.loading') }}</p>
  <div v-else class="dash-alerts" :style="{ maxHeight: `${height}px` }">
    <p v-if="items.length === 0" class="muted">{{ t('dashboards.widget.noAlerts') }}</p>
    <ul v-else class="dash-list">
      <li v-for="a in items" :key="a.id" class="dash-alert">
        <StatusPill :tone="severityTone(a.severity)">{{ t(`p2common.severity.${a.severity}`) }}</StatusPill>
        <StatusPill v-if="a.escalated_at" tone="warn">{{ t('escalation.escalatedBadge') }}</StatusPill>
        <strong>{{ a.title }}</strong>
        <span class="muted">{{ a.device_name || '—' }}</span>
        <span class="muted">{{ formatDateTime(a.fired_at, locale) }}</span>
      </li>
    </ul>
    <RouterLink to="/alerts">{{ t('dashboards.widget.allAlerts') }}</RouterLink>
  </div>
</template>

<style scoped>
.dash-alerts { display: flex; flex-direction: column; gap: var(--ovp-space-2); overflow: auto; }
.dash-list { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: var(--ovp-space-1); }
.dash-alert { display: flex; flex-wrap: wrap; align-items: center; gap: var(--ovp-space-1) var(--ovp-space-2); }
</style>
