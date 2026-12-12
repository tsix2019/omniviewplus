<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import HintBox from '@/components/p2/HintBox.vue'
import StatusPill from '@/components/StatusPill.vue'
import { detailKey, groupBySeverity, itemRoute, KINDS, severityTone, showsHubDetail, type AttentionItem, type AttentionKind } from '@/models/attention'
import { formatDateTime } from '@/utils/format'
import GlassCard from '@/components/GlassCard.vue'
import { CACHE_MS, useAttentionStore } from '@/stores/attention'

// The list has no live events, so the page polls it; the hub computes it
// at most once per cache period anyway.
const REFRESH_MS = CACHE_MS

const { t, locale } = useI18n()
const store = useAttentionStore()
const kindFilter = ref<AttentionKind | null>(null)

const presentKinds = computed(() => KINDS.filter((k) => store.items.some((i) => i.kind === k)))
// A kind that a refresh removed no longer filters (its button is gone too).
const activeKind = computed(() => (kindFilter.value !== null && presentKinds.value.includes(kindFilter.value) ? kindFilter.value : null))
const groups = computed(() => groupBySeverity(store.items.filter((i) => activeKind.value === null || i.kind === activeKind.value)))

function detail(item: AttentionItem): string {
  const d = detailKey(item)
  return t(d.key, d.params)
}

function toggleKind(kind: AttentionKind): void {
  kindFilter.value = activeKind.value === kind ? null : kind
}

// poll skips a tick while the tab is hidden or a load is still running.
function poll(): void {
  if (document.hidden || store.loading) return
  void store.load(true)
}

let timer: ReturnType<typeof setInterval> | undefined
onMounted(() => {
  void store.load()
  timer = setInterval(poll, REFRESH_MS)
})
onBeforeUnmount(() => clearInterval(timer))
</script>

<template>
  <div class="page">
    <header class="page__head">
      <h1>{{ t('attention.title') }}</h1>
      <div class="row">
        <span v-if="store.generatedAt > 0" class="muted">{{ t('attention.generated', { time: formatDateTime(store.generatedAt, locale) }) }}</span>
        <button type="button" class="btn" data-action="refresh" :disabled="store.loading" @click="store.load(true)">{{ t('p2common.actions.refresh') }}</button>
      </div>
    </header>

    <div v-if="presentKinds.length > 1" class="row" role="group" :aria-label="t('attention.filterLabel')">
      <button
        v-for="k in presentKinds"
        :key="k"
        type="button"
        class="btn btn--sm"
        :class="{ 'btn--primary': activeKind === k }"
        :data-kind-filter="k"
        :aria-pressed="activeKind === k"
        @click="toggleKind(k)"
      >
        {{ t(`attention.kinds.${k}`) }}
      </button>
    </div>

    <!-- A failed refresh keeps the items it already has and says they may be stale. -->
    <HintBox v-if="store.failed && store.items.length === 0" kind="error" />
    <template v-else>
      <p v-if="store.failed" class="notice notice--warn" role="status" data-notice="stale">{{ t('attention.stale') }}</p>
      <GlassCard v-if="groups.length === 0">
        <p class="muted">{{ store.loading ? t('p2common.state.loading') : t('attention.empty') }}</p>
      </GlassCard>
      <template v-else>
        <GlassCard v-for="g in groups" :key="g.severity">
          <section :data-severity="g.severity" :aria-label="t(`attention.group.${g.severity}`, { n: g.items.length })">
            <h2 class="p2-panel__title">{{ t(`attention.group.${g.severity}`, { n: g.items.length }) }}</h2>
            <ul class="attention-list">
              <li v-for="(item, i) in g.items" :key="`${item.kind}-${item.device_id}-${item.title}-${i}`" data-item class="row">
                <StatusPill :tone="severityTone(item.severity)">{{ t(`p2common.severity.${item.severity}`) }}</StatusPill>
                <span class="muted">{{ t(`attention.kinds.${item.kind}`) }}</span>
                <RouterLink v-if="itemRoute(item)" class="link" :to="itemRoute(item)!">{{ item.title }}</RouterLink>
                <strong v-else>{{ item.title }}</strong>
                <span>{{ detail(item) }}</span>
                <span v-if="showsHubDetail(item)" class="muted" data-hub-detail>{{ item.detail }}</span>
              </li>
            </ul>
          </section>
        </GlassCard>
      </template>
    </template>
  </div>
</template>

<style scoped>
.attention-list { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: var(--ovp-space-2); }
</style>
