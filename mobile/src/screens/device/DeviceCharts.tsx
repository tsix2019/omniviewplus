import { memo, useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import { View } from 'react-native';

import type { Device, MetricSeries } from '@/api/types';
import { MetricChart } from '@/charts/MetricChart';
import { RANGE_KEYS, type RangeKey } from '@/charts/ranges';
import { fromMetricSeries, SERIES_KEYS, seriesStats, type ChartSeries } from '@/charts/series';
import { Section } from '@/components/Section';
import { useDeviceMetrics } from '@/data/device';
import { chartSupported, DEVICE_CHARTS, type ChartDef } from '@/data/deviceModel';
import { useTheme } from '@/theme/ThemeProvider';
import { AppText, Card, SegmentedControl } from '@/ui';

const CHART_TITLES = {
  cpu: 'device.chartCpu',
  mem: 'device.chartMemory',
  disk: 'device.chartDisk',
  net: 'device.chartNetwork',
} as const;

const RANGE_SHORT = {
  '1h': 'chart.short1h',
  '24h': 'chart.short24h',
  '7d': 'chart.short7d',
  '30d': 'chart.short30d',
} as const;

const SERIES_NAMES = {
  'cpu.usage': 'device.seriesCpu',
  'mem.usage': 'device.seriesMemory',
  'net.rx_bps': 'device.seriesDownload',
  'net.tx_bps': 'device.seriesUpload',
} as const;

/**
 * A chart draws at most SERIES_KEYS.length series (one per disk can be more):
 * then the ones with the highest latest value are drawn, so the fullest disks
 * show. The drawn ones keep the hub's order, and so their colours, while their
 * rank changes (review M4); the rest follow, also in the hub's order. "Show
 * data" and the spoken summary still cover every series.
 */
export function drawOrder(series: readonly ChartSeries[]): ChartSeries[] {
  if (series.length <= SERIES_KEYS.length) return [...series];
  const last = (s: ChartSeries) => seriesStats(s)?.last ?? -Infinity;
  const drawn = new Set(
    series
      .map((s, index) => ({ index, last: last(s) }))
      .sort((a, b) => b.last - a.last || a.index - b.index)
      .slice(0, SERIES_KEYS.length)
      .map(({ index }) => index),
  );
  return [...series.filter((_, i) => drawn.has(i)), ...series.filter((_, i) => !drawn.has(i))];
}

function DeviceChart({ deviceId, chart, range }: { deviceId: number; chart: ChartDef; range: RangeKey }) {
  const { t } = useTranslation();
  const { spacing } = useTheme();
  const query = useDeviceMetrics(deviceId, chart, range);
  const series = useMemo(
    () =>
      drawOrder(
        fromMetricSeries(query.data?.series ?? [], (s: MetricSeries) =>
          s.metric in SERIES_NAMES ? t(SERIES_NAMES[s.metric as keyof typeof SERIES_NAMES]) : s.label || s.metric,
        ),
      ),
    [query.data, t],
  );
  return (
    <View style={{ gap: spacing.xs }}>
      <MetricChart
        title={t(CHART_TITLES[chart.id])}
        series={series}
        range={range}
        unit={chart.unit}
        loading={query.isPending}
        error={query.isError && !query.data ? query.error : undefined}
        onRetry={() => void query.refetch()}
      />
      {series.length > SERIES_KEYS.length ? (
        <AppText variant="caption" tone="secondary">
          {t('device.chartLimited', { shown: SERIES_KEYS.length, total: series.length })}
        </AppText>
      ) : null}
    </View>
  );
}

export interface DeviceChartsProps {
  deviceId: number;
  /** Device.unsupported: the same array while only the device's numbers change. */
  unsupported: Device['unsupported'];
  range: RangeKey;
  onRangeChange: (range: RangeKey) => void;
}

/**
 * CPU, memory, disk and network history over the chosen range; a chart the
 * agent cannot report says so. Memoised on narrow props: a live report (every
 * second while the page is open) changes the device's numbers, not its
 * history, so the charts do not render again (review I1).
 */
export const DeviceCharts = memo(function DeviceCharts({ deviceId, unsupported, range, onRangeChange }: DeviceChartsProps) {
  const { t } = useTranslation();
  const options = RANGE_KEYS.map((key) => ({ value: key, label: t(RANGE_SHORT[key]) }));
  return (
    <Section title={t('device.charts')}>
      <SegmentedControl options={options} value={range} onChange={onRangeChange} accessibilityLabel={t('chart.rangeLabel')} />
      {DEVICE_CHARTS.map((chart) =>
        chartSupported({ unsupported }, chart) ? (
          <DeviceChart key={chart.id} deviceId={deviceId} chart={chart} range={range} />
        ) : (
          <Card key={chart.id}>
            <AppText variant="headline" accessibilityRole="header">
              {t(CHART_TITLES[chart.id])}
            </AppText>
            <AppText variant="footnote" tone="secondary">
              {t('device.unsupported')}
            </AppText>
          </Card>
        ),
      )}
    </Section>
  );
});
