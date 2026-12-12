<script setup lang="ts">
import { computed, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import HintBox from '@/components/p2/HintBox.vue'
import type { Device, LatestValue } from '@/models/capabilities'
import GlassCard from '@/components/GlassCard.vue'
import { useSnapshotStore } from '@/stores/snapshots'

const props = defineProps<{ device: Device; latest: LatestValue[] }>()
const { t } = useI18n()
const store = useSnapshotStore()

const entry = computed(() => store.get(props.device.id, 'services'))
watch(() => props.device.id, (id) => void store.load(id, 'services'), { immediate: true })

// A host without systemd sends failed_units [] and lists svc.failed as
// unsupported; "no failed units" would be wrong there. The same holds for
// pkg.updates on a host without a supported package manager.
const failedReported = computed(() => !props.device.unsupported.includes('svc.failed'))

const updatesText = computed(() => {
  const data = entry.value?.data
  if (props.device.unsupported.includes('pkg.updates') || data?.pkg_manager === '') return t('deep.services.updatesNotReported')
  if (!data || data.pkg_updates < 0) return t('deep.services.updatesUnknown')
  if (data.pkg_updates === 0) return t('deep.services.updatesNone', { manager: data.pkg_manager })
  return t('deep.services.updatesCount', { count: data.pkg_updates, manager: data.pkg_manager })
})
</script>

<template>
  <div class="stack">
    <p v-if="!entry || entry.status === 'loading'" class="muted">{{ t('p2common.state.loading') }}</p>
    <HintBox v-else-if="entry.status === 'missing'" kind="no_data" />
    <HintBox v-else-if="!entry.data" kind="error" />
    <template v-else>
      <GlassCard>
        <h3 class="p2-panel__title">{{ t('deep.services.failedUnits') }}</h3>
        <p v-if="!failedReported" class="muted">{{ t('deep.services.failedNotReported') }}</p>
        <p v-else-if="entry.data.failed_units.length === 0" class="muted">{{ t('deep.services.noFailed') }}</p>
        <div v-else class="p2-table-wrap">
          <table class="p2-table">
            <thead>
              <tr>
                <th scope="col">{{ t('deep.services.unit') }}</th>
                <th scope="col">{{ t('deep.services.description') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="u in entry.data.failed_units" :key="u.unit">
                <th scope="row">{{ u.unit }}</th>
                <td>{{ u.description }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </GlassCard>
      <GlassCard>
        <h3 class="p2-panel__title">{{ t('deep.services.updates') }}</h3>
        <p>{{ updatesText }}</p>
      </GlassCard>
    </template>
  </div>
</template>
