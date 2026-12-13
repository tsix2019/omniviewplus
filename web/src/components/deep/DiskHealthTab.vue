<script setup lang="ts">
import { computed, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import HintBox from '@/components/p2/HintBox.vue'
import StatusPill from '@/components/StatusPill.vue'
import type { Tone } from '@/components/tone'
import { CAP, grantHintKey, hasCap, type Device, type LatestValue } from '@/models/capabilities'
import { valueOf } from '@/models/metricHistory'
import { formatBytes, formatNumber, formatPercent } from '@/utils/format'
import GlassCard from '@/components/GlassCard.vue'
import type { Schemas } from '@/api/types'
import { useSnapshotStore } from '@/stores/snapshots'

const props = defineProps<{ device: Device; latest: LatestValue[] }>()
const { t } = useI18n()
const store = useSnapshotStore()

const smartOn = computed(() => hasCap(props.device, CAP.snapshotSmart))
const poolsOn = computed(() => hasCap(props.device, CAP.snapshotPools))
const smart = computed(() => store.get(props.device.id, 'smart'))
const pools = computed(() => store.get(props.device.id, 'pools'))

watch(
  () => [props.device.id, smartOn.value, poolsOn.value] as const,
  ([id, s, p]) => {
    if (s) void store.load(id, 'smart')
    if (p) void store.load(id, 'pools')
  },
  { immediate: true },
)

function live(metric: string, disk: string, kind: 'int' | 'celsius' | 'percent'): string {
  const v = valueOf(props.latest, metric, disk)
  if (v === undefined) return '—'
  if (kind === 'celsius') return `${formatNumber(v)} °C`
  if (kind === 'percent') return formatPercent(v, 0)
  return formatNumber(v)
}

function diskTone(d: Schemas['SmartDisk']): 'ok' | 'crit' | 'muted' {
  if (!d.supported) return 'muted'
  return d.passed ? 'ok' : 'crit'
}
function diskText(d: Schemas['SmartDisk']): string {
  if (!d.supported) return t('deep.smart.notSupported')
  return d.passed ? t('deep.smart.passed') : t('deep.smart.failed')
}
function iface(d: Schemas['SmartDisk']): string {
  if (d.interface === '') return '—'
  return d.rpm > 0 ? `${d.interface} · ${d.rpm} RPM` : d.interface
}

const POOL_TONE: Record<string, Tone> = { ok: 'ok', degraded: 'warn', failed: 'crit' }
const POOL_TEXT: Record<string, string> = { ok: 'deep.pools.healthOk', degraded: 'deep.pools.healthDegraded', failed: 'deep.pools.healthFailed' }

// A health value newer than this panel is shown as sent, in a neutral tone.
function poolTone(health: string): Tone {
  return Object.hasOwn(POOL_TONE, health) ? POOL_TONE[health]! : 'muted'
}
function poolText(health: string): string {
  return Object.hasOwn(POOL_TEXT, health) ? t(POOL_TEXT[health]!) : health
}

function poolPct(p: Schemas['PoolInfo']): number | null {
  return p.total > 0 && p.used > 0 ? Math.min((p.used / p.total) * 100, 100) : null
}
</script>

<template>
  <div class="stack">
    <GlassCard>
      <h3 class="p2-panel__title">{{ t('deep.smart.title') }}</h3>
      <!-- SMART is opt-in (--enable-smart), so the hint names the option, or the package or container that decides it. -->
      <HintBox v-if="!smartOn" kind="unsupported" :message="t(grantHintKey('smart', device.install_type))" />
      <p v-else-if="!smart || smart.status === 'loading'" class="muted">{{ t('p2common.state.loading') }}</p>
      <HintBox v-else-if="smart.status === 'missing'" kind="no_data" />
      <HintBox v-else-if="!smart.data" kind="error" />
      <p v-else-if="smart.data.disks.length === 0" class="muted">{{ t('deep.smart.empty') }}</p>
      <div v-else class="p2-table-wrap">
        <table class="p2-table">
          <thead>
            <tr>
              <th scope="col">{{ t('deep.smart.disk') }}</th>
              <th scope="col">{{ t('deep.smart.model') }}</th>
              <th scope="col" class="p2-num">{{ t('deep.smart.capacity') }}</th>
              <th scope="col">{{ t('deep.smart.interface') }}</th>
              <th scope="col">{{ t('deep.smart.health') }}</th>
              <th scope="col" class="p2-num">{{ t('deep.smart.temp') }}</th>
              <th scope="col" class="p2-num">{{ t('deep.smart.powerOnHours') }}</th>
              <th scope="col" class="p2-num">{{ t('deep.smart.reallocated') }}</th>
              <th scope="col" class="p2-num">{{ t('deep.smart.pending') }}</th>
              <th scope="col" class="p2-num">{{ t('deep.smart.wear') }}</th>
              <th scope="col" class="p2-num">{{ t('deep.smart.mediaErrors') }}</th>
            </tr>
          </thead>
          <tbody>
            <template v-for="d in smart.data.disks" :key="d.name">
              <tr :data-disk="d.name">
                <th scope="row">{{ d.name }}</th>
                <td>{{ d.model || '—' }}</td>
                <td class="p2-num">{{ d.capacity > 0 ? formatBytes(d.capacity) : '—' }}</td>
                <td>{{ iface(d) }}</td>
                <td><StatusPill :tone="diskTone(d)">{{ diskText(d) }}</StatusPill></td>
                <td class="p2-num">{{ live('smart.temp', d.name, 'celsius') }}</td>
                <td class="p2-num">{{ live('smart.power_on_hours', d.name, 'int') }}</td>
                <td class="p2-num" data-col="reallocated">{{ live('smart.reallocated', d.name, 'int') }}</td>
                <td class="p2-num">{{ live('smart.pending', d.name, 'int') }}</td>
                <td class="p2-num">{{ live('smart.wear_pct', d.name, 'percent') }}</td>
                <td class="p2-num">{{ live('smart.media_errors', d.name, 'int') }}</td>
              </tr>
              <tr v-if="d.attributes.length > 0">
                <td colspan="11">
                  <details>
                    <summary>{{ t('deep.smart.attributes', { name: d.name }) }}</summary>
                    <table class="p2-table">
                      <thead>
                        <tr>
                          <th scope="col" class="p2-num">{{ t('deep.smart.attrId') }}</th>
                          <th scope="col">{{ t('deep.smart.attrName') }}</th>
                          <th scope="col" class="p2-num">{{ t('deep.smart.attrValue') }}</th>
                          <th scope="col" class="p2-num">{{ t('deep.smart.attrWorst') }}</th>
                          <th scope="col" class="p2-num">{{ t('deep.smart.attrThresh') }}</th>
                          <th scope="col">{{ t('deep.smart.attrRaw') }}</th>
                        </tr>
                      </thead>
                      <tbody>
                        <tr v-for="a in d.attributes" :key="`${a.id}-${a.name}`">
                          <td class="p2-num">{{ a.id === 0 ? '—' : a.id }}</td>
                          <td>{{ a.name }}</td>
                          <td class="p2-num">{{ a.id === 0 ? '—' : a.value }}</td>
                          <td class="p2-num">{{ a.id === 0 ? '—' : a.worst }}</td>
                          <td class="p2-num">{{ a.id === 0 ? '—' : a.thresh }}</td>
                          <td>{{ a.raw }}</td>
                        </tr>
                      </tbody>
                    </table>
                  </details>
                </td>
              </tr>
            </template>
          </tbody>
        </table>
      </div>
    </GlassCard>

    <GlassCard>
      <h3 class="p2-panel__title">{{ t('deep.pools.title') }}</h3>
      <HintBox v-if="!poolsOn" kind="unsupported" />
      <p v-else-if="!pools || pools.status === 'loading'" class="muted">{{ t('p2common.state.loading') }}</p>
      <HintBox v-else-if="pools.status === 'missing'" kind="no_data" />
      <HintBox v-else-if="!pools.data" kind="error" />
      <p v-else-if="pools.data.pools.length === 0" class="muted">{{ t('deep.pools.empty') }}</p>
      <div v-else class="stack">
        <section v-for="p in pools.data.pools" :key="`${p.type}:${p.name}`" class="p2-tile">
          <div class="row">
            <strong>{{ p.type }}:{{ p.name }}</strong>
            <StatusPill :tone="poolTone(p.health)">{{ poolText(p.health) }}</StatusPill>
            <span class="muted">{{ p.state }}</span>
          </div>
          <template v-if="poolPct(p) !== null">
            <div class="p2-bar"><span :style="{ width: `${poolPct(p)}%` }" /></div>
            <span class="muted">{{ t('deep.pools.usage', { used: formatBytes(p.used), total: formatBytes(p.total) }) }}</span>
          </template>
          <span v-else-if="p.total > 0" class="muted">{{ formatBytes(p.total) }}</span>
          <div>
            <span class="muted">{{ t('deep.pools.members') }}</span>
            <ul>
              <li v-for="m in p.members" :key="m.name">{{ m.name }} — {{ m.state }}</li>
            </ul>
          </div>
        </section>
      </div>
    </GlassCard>
  </div>
</template>
