<script setup lang="ts">
import { computed, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import HintBox from '@/components/p2/HintBox.vue'
import StatusPill from '@/components/StatusPill.vue'
import type { Device, LatestValue } from '@/models/capabilities'
import { healthTone, portText, stateTone } from '@/models/containers'
import { valueOf } from '@/models/metricHistory'
import { formatBytes, formatPercent, formatRate } from '@/utils/format'
import GlassCard from '@/components/GlassCard.vue'
import { useSnapshotStore } from '@/stores/snapshots'

const props = defineProps<{ device: Device; latest: LatestValue[] }>()
const { t } = useI18n()
const store = useSnapshotStore()

const entry = computed(() => store.get(props.device.id, 'containers'))
watch(() => props.device.id, (id) => void store.load(id, 'containers'), { immediate: true })

function m(metric: string, name: string): number | undefined {
  return valueOf(props.latest, metric, name)
}
</script>

<template>
  <GlassCard>
    <p v-if="!entry || entry.status === 'loading'" class="muted">{{ t('p2common.state.loading') }}</p>
    <HintBox v-else-if="entry.status === 'missing'" kind="no_data" />
    <HintBox v-else-if="!entry.data" kind="error" />
    <template v-else>
      <p v-if="entry.data.truncated" class="muted" role="note">
        {{ t('deep.containers.truncated', { shown: entry.data.containers.length, total: entry.data.total }) }}
      </p>
      <p v-if="entry.data.containers.length === 0" class="muted">{{ t('deep.containers.empty') }}</p>
      <div v-else class="p2-table-wrap">
        <table class="p2-table">
          <thead>
            <tr>
              <th scope="col">{{ t('deep.containers.name') }}</th>
              <th scope="col">{{ t('deep.containers.image') }}</th>
              <th scope="col">{{ t('deep.containers.state') }}</th>
              <th scope="col">{{ t('deep.containers.health') }}</th>
              <th scope="col" class="p2-num">{{ t('deep.containers.cpu') }}</th>
              <th scope="col" class="p2-num">{{ t('deep.containers.memory') }}</th>
              <th scope="col" class="p2-num">{{ t('deep.containers.network') }}</th>
              <th scope="col" class="p2-num">{{ t('deep.containers.restarts') }}</th>
              <th scope="col">{{ t('deep.containers.ports') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="c in entry.data.containers" :key="c.name">
              <th scope="row">
                <RouterLink :to="{ name: 'container-detail', params: { id: device.id, name: c.name } }">{{ c.name }}</RouterLink>
              </th>
              <td>{{ c.image }}</td>
              <td><StatusPill :tone="stateTone(c.state)">{{ c.state }}</StatusPill></td>
              <td>
                <StatusPill v-if="c.health !== ''" :tone="healthTone(c.health)">{{ c.health }}</StatusPill>
                <span v-else class="muted">—</span>
              </td>
              <td class="p2-num">{{ formatPercent(m('container.cpu', c.name)) }}</td>
              <td class="p2-num">{{ formatBytes(m('container.mem', c.name)) }} / {{ formatBytes(m('container.mem_limit', c.name)) }}</td>
              <td class="p2-num">{{ formatRate(m('container.rx_bps', c.name)) }} / {{ formatRate(m('container.tx_bps', c.name)) }}</td>
              <td class="p2-num">{{ c.restarts }}</td>
              <td>{{ c.ports.map(portText).join(', ') || '—' }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </template>
  </GlassCard>
</template>
