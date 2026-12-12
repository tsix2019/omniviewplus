<script setup lang="ts">
import { computed, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import HintBox from '@/components/p2/HintBox.vue'
import StatusPill from '@/components/StatusPill.vue'
import type { Device, LatestValue } from '@/models/capabilities'
import { valueOf } from '@/models/metricHistory'
import { formatBytes, formatPercent, formatRate } from '@/utils/format'
import GlassCard from '@/components/GlassCard.vue'
import type { Schemas } from '@/api/types'
import { useSnapshotStore } from '@/stores/snapshots'

const props = defineProps<{ device: Device; latest: LatestValue[] }>()
const { t } = useI18n()
const store = useSnapshotStore()

const entry = computed(() => store.get(props.device.id, 'containers'))
watch(() => props.device.id, (id) => void store.load(id, 'containers'), { immediate: true })

type Tone = 'ok' | 'warn' | 'crit' | 'muted'

function stateTone(state: string): Tone {
  if (state === 'running') return 'ok'
  if (state === 'restarting' || state === 'paused') return 'warn'
  if (state === 'dead') return 'crit'
  return 'muted'
}
function healthTone(health: string): Tone {
  if (health === 'healthy') return 'ok'
  if (health === 'unhealthy') return 'crit'
  return 'warn'
}
function portText(p: Schemas['ContainerPort']): string {
  return p.public > 0 ? `${p.ip}:${p.public}→${p.private}/${p.proto}` : `${p.private}/${p.proto}`
}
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
                <!-- Container names match ^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$, so they are path-safe. -->
                <RouterLink :to="`/devices/${device.id}/containers/${c.name}`">{{ c.name }}</RouterLink>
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
