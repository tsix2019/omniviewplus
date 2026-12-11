<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Device, LatestValue } from '@/api/types'
import { latestLabels, latestValue } from '@/models/metrics'
import { formatBytes, formatDuration, formatNumber, formatPercent, formatRate } from '@/utils/format'
import StatTile from '../StatTile.vue'
import { usageTone, type Tone } from '../tone'

const props = defineProps<{ device: Device; latest: LatestValue[] }>()
const { t } = useI18n()

interface Tile {
  key: string
  label: string
  value: string
  hint?: string
  tone: Tone
}

const tiles = computed<Tile[]>(() => {
  const L = props.latest
  const no = (m: string) => props.device.unsupported.includes(m)
  const v = (m: string, label = '') => latestValue(L, m, label)
  const unsupported = t('metrics.unsupported')
  const sum = (m: string) => {
    const labels = latestLabels(L, m)
    return labels.length > 0 ? labels.reduce((acc, l) => acc + (v(m, l) ?? 0), 0) : null
  }

  const disks = latestLabels(L, 'disk.usage').map((l) => ({ label: l, value: v('disk.usage', l) ?? 0 }))
  const worst = disks.reduce<{ label: string; value: number } | null>((a, b) => (a === null || b.value > a.value ? b : a), null)
  const swapTotal = v('swap.total')
  const swapUsed = v('swap.used')

  return [
    { key: 'cpu', label: t('metrics.cpu'), value: no('cpu.usage') ? unsupported : formatPercent(v('cpu.usage')), tone: usageTone(v('cpu.usage')) },
    {
      key: 'mem',
      label: t('metrics.memory'),
      value: formatPercent(v('mem.usage')),
      hint: `${formatBytes(v('mem.used'))} / ${formatBytes(v('mem.total'))}`,
      tone: usageTone(v('mem.usage')),
    },
    {
      key: 'swap',
      label: t('metrics.swap'),
      value: no('swap.total') ? unsupported : swapTotal && swapTotal > 0 ? formatPercent(((swapUsed ?? 0) / swapTotal) * 100) : t('metrics.none'),
      hint: swapTotal ? `${formatBytes(swapUsed)} / ${formatBytes(swapTotal)}` : '',
      tone: 'info',
    },
    {
      key: 'load',
      label: t('metrics.load'),
      value: no('load.1') ? unsupported : [v('load.1'), v('load.5'), v('load.15')].map((x) => formatNumber(x, 2)).join(' / '),
      tone: 'info',
    },
    {
      key: 'disk',
      label: t('metrics.disk'),
      value: no('disk.usage') ? unsupported : formatPercent(worst?.value ?? null),
      hint: worst?.label ?? '',
      tone: usageTone(worst?.value ?? null),
    },
    {
      key: 'net',
      label: t('metrics.network'),
      value: no('net.rx_bps') ? unsupported : `↓ ${formatRate(v('net.rx_bps'))}`,
      hint: no('net.tx_bps') ? '' : `↑ ${formatRate(v('net.tx_bps'))}`,
      tone: 'accent',
    },
    {
      key: 'io',
      label: t('metrics.diskIo'),
      value: no('diskio.read_bps') ? unsupported : `${t('metrics.read')} ${formatRate(sum('diskio.read_bps'))}`,
      hint: no('diskio.write_bps') ? '' : `${t('metrics.write')} ${formatRate(sum('diskio.write_bps'))}`,
      tone: 'accent',
    },
    { key: 'uptime', label: t('metrics.uptime'), value: no('uptime') ? unsupported : formatDuration(v('uptime')), tone: 'muted' },
  ]
})
</script>

<template>
  <section class="grid grid--tiles" :aria-label="t('device.live')">
    <StatTile v-for="tile in tiles" :key="tile.key" :label="tile.label" :value="tile.value" :hint="tile.hint" :tone="tile.tone" />
  </section>
</template>
