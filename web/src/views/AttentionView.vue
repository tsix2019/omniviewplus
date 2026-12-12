<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import HintBox from '@/components/p2/HintBox.vue'
import StatusPill from '@/components/StatusPill.vue'
import { detailKey, groupBySeverity, itemRoute, KINDS, severityTone, showsHubDetail, type AttentionItem, type AttentionKind } from '@/models/attention'
import { formatDateTime } from '@/utils/format'
import GlassCard from '@/components/GlassCard.vue'
import { useAttentionStore } from '@/stores/attention'

const { t, locale } = useI18n()
const store = useAttentionStore()
const kindFilter = ref<AttentionKind | null>(null)

const presentKinds = computed(() => KINDS.filter((k) => store.items.some((i) => i.kind === k)))
// A kind that a refresh removed no longer filters (its button is gone too).
const activeKind = computed(() => (kindFilter.value !== null && presentKinds.value.includes(kindFilter.value) ? kindFilter.value : null))
const groups = computed(() =>
  groupBySeverity(store.items.filter((i) => activeKind.value === null || i.kind === activeKind.value)).map((g) => ({
    severity: g.severity,
    rows: g.items.map((item) => ({ item, route: itemRoute(item) })),
  })),
)
// generatedAt stays 0 until the first list arrives: "not loaded yet" is not
// "nothing needs attention".
const loaded = computed(() => store.generatedAt > 0)

function detail(item: AttentionItem): string {
  const d = detailKey(item)
  return t(d.key, d.params)
}

function toggleKind(kind: AttentionKind): void {
  kindFilter.value = activeKind.value === kind ? null : kind
}

// The list has no live events; the store polls it while the page is open.
onMounted(() => {
  void store.load()
  store.startPolling()
})
onBeforeUnmount(() => store.stopPolling())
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

    <!-- A failed refresh keeps the list it already has and says it may be stale. -->
    <HintBox v-if="!loaded && store.failed" kind="error" />
    <p v-else-if="!loaded" class="muted" role="status">{{ t('p2common.state.loading') }}</p>
    <template v-else>
      <p v-if="store.failed" class="notice notice--warn" role="status" data-notice="stale">{{ t('attention.stale') }}</p>
      <GlassCard v-if="groups.length === 0">
        <p class="muted">{{ t('attention.empty') }}</p>
      </GlassCard>
      <template v-else>
        <GlassCard v-for="g in groups" :key="g.severity">
          <section :data-severity="g.severity" :aria-label="t(`attention.group.${g.severity}`, { n: g.rows.length })">
            <h2 class="p2-panel__title">{{ t(`attention.group.${g.severity}`, { n: g.rows.length }) }}</h2>
            <ul class="attention-list">
              <li v-for="({ item, route }, i) in g.rows" :key="`${item.kind}-${item.device_id}-${item.title}-${i}`" data-item class="row">
                <StatusPill :tone="severityTone(item.severity)">{{ t(`p2common.severity.${item.severity}`) }}</StatusPill>
                <span class="muted">{{ t(`attention.kinds.${item.kind}`) }}</span>
                <RouterLink v-if="route" class="link" :to="route">{{ item.title }}</RouterLink>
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
