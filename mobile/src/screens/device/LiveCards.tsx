import { useTranslation } from 'react-i18next';
import { View } from 'react-native';

import type { Device } from '@/api/types';
import { isUnsupported, latestValue, type LatestIndex } from '@/data/deviceModel';
import { formatBytes, formatNumber, formatPercent, formatRate, usageTone } from '@/format/units';
import { useTheme } from '@/theme/ThemeProvider';
import { StatTile } from '@/ui';

export interface LiveCardsProps {
  device: Device;
  index: LatestIndex;
}

/** The latest CPU, memory, load and network numbers; metrics the agent cannot report say so. */
export function LiveCards({ device, index }: LiveCardsProps) {
  const { t } = useTranslation();
  const { spacing } = useTheme();
  const unsupported = t('device.unsupported');
  const show = (metric: string, text: string) => (isUnsupported(device, metric) ? unsupported : text);
  const value = (metric: string) => latestValue(index, metric);

  const cpu = value('cpu.usage');
  const mem = value('mem.usage');
  const memTotal = value('mem.total');
  const cell = { flexBasis: '45%' as const, flexGrow: 1 };

  return (
    <View style={{ flexDirection: 'row', flexWrap: 'wrap', gap: spacing.sm }}>
      <View style={cell}>
        <StatTile label={t('device.tileCpu')} value={show('cpu.usage', formatPercent(cpu))} tone={usageTone(cpu)} />
      </View>
      <View style={cell}>
        <StatTile
          label={t('device.tileMemory')}
          value={show('mem.usage', formatPercent(mem))}
          tone={usageTone(mem)}
          caption={
            memTotal === null
              ? undefined
              : t('device.usedOfTotal', { used: formatBytes(value('mem.used')), total: formatBytes(memTotal) })
          }
        />
      </View>
      <View style={cell}>
        <StatTile
          label={t('device.tileLoad')}
          value={show('load.1', formatNumber(value('load.1'), 2))}
          caption={
            isUnsupported(device, 'load.1')
              ? undefined
              : t('device.load515', { l5: formatNumber(value('load.5'), 2), l15: formatNumber(value('load.15'), 2) })
          }
        />
      </View>
      <View style={cell}>
        <StatTile
          label={t('device.tileNetwork')}
          value={show('net.rx_bps', t('device.rx', { v: formatRate(value('net.rx_bps')) }))}
          caption={isUnsupported(device, 'net.tx_bps') ? undefined : t('device.tx', { v: formatRate(value('net.tx_bps')) })}
        />
      </View>
    </View>
  );
}
