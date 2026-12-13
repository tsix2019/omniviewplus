import { useTranslation } from 'react-i18next';
import { View } from 'react-native';

import { Section } from '@/components/Section';
import { UsageBar } from '@/components/UsageBar';
import { diskIo, gpus, mounts, nics, readings, type LatestIndex } from '@/data/deviceModel';
import { formatBytes, formatNumber, formatPercent, formatRate } from '@/format/units';
import { useTheme } from '@/theme/ThemeProvider';
import { AppText, Card, ListRow } from '@/ui';

/** Per-mount usage, disk throughput, network interfaces, sensors and GPUs; each only when reported. */
export function ResourceSections({ index }: { index: LatestIndex }) {
  const { t } = useTranslation();
  const { spacing } = useTheme();
  const mountList = mounts(index);
  const ioList = diskIo(index);
  const nicList = nics(index);
  const temps = readings(index, 'temp.celsius');
  const fans = readings(index, 'fan.rpm');
  const gpuList = gpus(index);

  return (
    <>
      {mountList.length > 0 || ioList.length > 0 ? (
        <Section title={t('device.storage')}>
          {mountList.length > 0 ? (
            <Card>
              <View style={{ gap: spacing.md }}>
                {mountList.map((m) => (
                  <View key={m.mount} style={{ gap: spacing.xxs }}>
                    <UsageBar label={m.mount} value={m.usage} />
                    {m.total !== null ? (
                      <AppText variant="caption" tone="secondary">
                        {t('device.usedOfTotal', { used: formatBytes(m.used), total: formatBytes(m.total) })}
                      </AppText>
                    ) : null}
                  </View>
                ))}
              </View>
            </Card>
          ) : null}
          {ioList.length > 0 ? (
            <Card padded={false}>
              {ioList.map((io) => (
                <ListRow
                  key={io.name}
                  title={io.name}
                  subtitle={io.busy === null ? undefined : t('device.busy', { pct: formatPercent(io.busy) })}
                  value={t('device.ioRates', { read: formatRate(io.read), write: formatRate(io.write) })}
                />
              ))}
            </Card>
          ) : null}
        </Section>
      ) : null}

      {nicList.length > 0 ? (
        <Section title={t('device.interfaces')}>
          <Card padded={false}>
            {nicList.map((nic) => (
              <ListRow key={nic.name} title={nic.name} value={t('device.rates', { rx: formatRate(nic.rx), tx: formatRate(nic.tx) })} />
            ))}
          </Card>
        </Section>
      ) : null}

      {temps.length > 0 || fans.length > 0 ? (
        <Section title={t('device.sensors')}>
          <Card padded={false}>
            {temps.map((r) => (
              <ListRow key={`t-${r.label}`} title={r.label} value={t('device.celsius', { v: formatNumber(r.value, 0) })} />
            ))}
            {fans.map((r) => (
              <ListRow key={`f-${r.label}`} title={r.label} value={t('device.rpm', { v: formatNumber(r.value, 0) })} />
            ))}
          </Card>
        </Section>
      ) : null}

      {gpuList.length > 0 ? (
        <Section title={t('device.gpus')}>
          {gpuList.map((gpu) => (
            <Card key={gpu.label}>
              <View style={{ gap: spacing.sm }}>
                <AppText variant="subhead" weight="600">
                  {gpu.label}
                </AppText>
                <UsageBar label={t('device.gpuUsageNamed', { name: gpu.label })} value={gpu.usage} />
                {gpu.memTotal !== null ? (
                  <AppText variant="caption" tone="secondary">
                    {t('device.gpuMemory', { used: formatBytes(gpu.memUsed), total: formatBytes(gpu.memTotal) })}
                  </AppText>
                ) : null}
                {gpu.temp !== null ? (
                  <AppText variant="caption" tone="secondary">
                    {t('device.celsius', { v: formatNumber(gpu.temp, 0) })}
                  </AppText>
                ) : null}
                {gpu.power !== null ? (
                  <AppText variant="caption" tone="secondary">
                    {t('device.watts', { v: formatNumber(gpu.power, 0) })}
                  </AppText>
                ) : null}
              </View>
            </Card>
          ))}
        </Section>
      ) : null}
    </>
  );
}
