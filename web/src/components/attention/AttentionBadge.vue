<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import StatusPill from '@/components/StatusPill.vue'
import { useAttentionStore } from '@/stores/attention'

const { t } = useI18n()
const store = useAttentionStore()
const total = computed(() => store.items.length)

// The store caches the list for a minute, so going back and forth between
// the overview and the attention page does not ask the hub each time, and
// it shares one poll between the badge and the page.
onMounted(() => {
  void store.load()
  store.startPolling()
})
onBeforeUnmount(() => store.stopPolling())
</script>

<template>
  <RouterLink v-if="total > 0" :to="{ name: 'attention' }" class="attention-badge p2-tile" data-testid="attention-badge">
    <span class="row">
      <StatusPill :tone="store.counts.critical > 0 ? 'crit' : store.counts.warning > 0 ? 'warn' : 'info'">
        {{ total === 1 ? t('attention.badgeOne') : t('attention.badge', { n: total }) }}
      </StatusPill>
      <span v-if="store.counts.critical > 0" class="muted">{{ t('attention.badgeCritical', { n: store.counts.critical }) }}</span>
    </span>
  </RouterLink>
  <p v-else-if="!store.loading && !store.failed" class="muted attention-badge--quiet">{{ t('attention.empty') }}</p>
</template>

<style scoped>
.attention-badge { text-decoration: none; color: inherit; }
.attention-badge--quiet { margin: 0; }
</style>
