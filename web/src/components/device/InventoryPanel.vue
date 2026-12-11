<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Inventory } from '@/api/types'
import { parseHardware, parseNetInfo } from '@/models/inventory'
import { DASH, formatBytes, formatDateTime, formatNumber } from '@/utils/format'
import GlassCard from '../GlassCard.vue'

const props = defineProps<{ inventory: Inventory | null; canRefresh: boolean; refreshing: boolean }>()
defineEmits<{ refresh: [] }>()
const { t, locale } = useI18n()
const hw = computed(() => parseHardware(props.inventory?.hardware ?? null))
const net = computed(() => parseNetInfo(props.inventory?.netinfo ?? null))
const text = (v: string | number | null | undefined) => (v === null || v === undefined || v === '' ? DASH : String(v))
</script>

<template>
  <GlassCard :title="t('inventory.title')">
    <template #actions>
      <span class="muted inv__time">{{ t('inventory.updated', { time: formatDateTime(inventory?.hardware_updated_at ?? null, locale) }) }}</span>
      <button v-if="canRefresh" type="button" class="btn btn--sm" :disabled="refreshing" @click="$emit('refresh')">{{ t('inventory.refresh') }}</button>
    </template>
    <p v-if="!hw && !net" class="muted">{{ t('inventory.none') }}</p>
    <div v-else class="inv">
      <dl v-if="hw" class="kv">
        <dt>{{ t('inventory.os') }}</dt>
        <dd>{{ text([hw.host.platform || hw.host.os, hw.host.platform_version].filter((s) => s).join(' ')) }}</dd>
        <dt>{{ t('inventory.kernel') }}</dt>
        <dd>{{ text(hw.host.kernel) }}</dd>
        <dt>{{ t('inventory.virtualization') }}</dt>
        <dd>{{ text(hw.host.virtualization) }}</dd>
        <dt>{{ t('inventory.cpu') }}</dt>
        <dd>{{ text(hw.cpu.model) }} · {{ t('inventory.coresThreads', { cores: text(hw.cpu.cores), threads: text(hw.cpu.threads) }) }} · {{ hw.cpu.mhz ? `${formatNumber(hw.cpu.mhz)} MHz` : DASH }}</dd>
        <dt>{{ t('inventory.memory') }}</dt>
        <dd>{{ formatBytes(hw.memory.total) }} ({{ t('inventory.swap') }} {{ formatBytes(hw.memory.swap_total) }})</dd>
        <dt>{{ t('inventory.board') }}</dt>
        <dd>{{ text([hw.board.vendor, hw.board.product].filter((s) => s).join(' ')) }} · {{ t('inventory.bios') }} {{ text(hw.board.bios_version) }}</dd>
      </dl>
      <dl v-if="net" class="kv">
        <dt>{{ t('inventory.privateIps') }}</dt>
        <dd class="mono">{{ net.private_ips.join(', ') || DASH }}</dd>
        <dt>{{ t('inventory.publicIp') }}</dt>
        <dd class="mono">{{ text(net.public_ip) }}</dd>
      </dl>
      <div v-if="hw && hw.disks.length > 0" class="inv__table">
        <h3>{{ t('inventory.disks') }}</h3>
        <table>
          <thead>
            <tr>
              <th scope="col">{{ t('inventory.name') }}</th>
              <th scope="col">{{ t('inventory.model') }}</th>
              <th scope="col">{{ t('inventory.size') }}</th>
              <th scope="col">{{ t('inventory.type') }}</th>
              <th scope="col">{{ t('inventory.partitions') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="d in hw.disks" :key="d.name">
              <td class="mono">{{ d.name }}</td>
              <td>{{ text(d.model) }}</td>
              <td>{{ formatBytes(d.size) }}</td>
              <td>{{ d.rotational === null ? DASH : d.rotational ? t('inventory.hdd') : t('inventory.ssd') }}</td>
              <td>
                <span v-for="p in d.partitions" :key="p.name" class="tag inv__part">{{ p.mount || p.name }} · {{ p.fstype }} · {{ formatBytes(p.size) }}</span>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <div v-if="hw && hw.nics.length > 0" class="inv__table">
        <h3>{{ t('inventory.nics') }}</h3>
        <table>
          <thead>
            <tr>
              <th scope="col">{{ t('inventory.name') }}</th>
              <th scope="col">{{ t('inventory.mac') }}</th>
              <th scope="col">{{ t('inventory.mtu') }}</th>
              <th scope="col">{{ t('inventory.speed') }}</th>
              <th scope="col">{{ t('inventory.addresses') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="n in hw.nics" :key="n.name">
              <td class="mono">{{ n.name }}</td>
              <td class="mono">{{ text(n.mac) }}</td>
              <td>{{ text(n.mtu) }}</td>
              <td>{{ n.speed_mbps ? `${n.speed_mbps} Mbps` : DASH }}</td>
              <td class="mono">{{ n.addrs.join(', ') || DASH }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>
  </GlassCard>
</template>

<style scoped>
.inv {
  display: flex;
  flex-direction: column;
  gap: var(--ovp-space-5);
}

.inv__time {
  font-size: var(--ovp-text-xs);
}

.inv__table {
  overflow-x: auto;
}

.inv__table h3 {
  margin-bottom: var(--ovp-space-2);
}

.inv__table table {
  width: 100%;
  border-collapse: collapse;
  font-size: var(--ovp-text-sm);
}

.inv__table th,
.inv__table td {
  padding: var(--ovp-space-2);
  border-bottom: 1px solid var(--ovp-border);
  text-align: start;
  vertical-align: top;
}

.inv__table th {
  color: var(--ovp-text-2);
  font-size: var(--ovp-text-xs);
  font-weight: var(--ovp-weight-medium);
}

.inv__part {
  margin: 0 var(--ovp-space-1) var(--ovp-space-1) 0;
}
</style>
