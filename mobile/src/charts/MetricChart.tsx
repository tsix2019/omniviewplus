import { Fragment, useMemo, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Platform, useWindowDimensions, View } from 'react-native';
import { matchFont } from 'react-native-skia';
import { CartesianChart, Line, Scatter } from 'victory-native';

import { useTheme } from '@/theme/ThemeProvider';
import type { Palette } from '@/theme/tokens';
import { AppText, Button, Card, ErrorState, Skeleton } from '@/ui';

import { formatTick, type RangeKey } from './ranges';
import {
  formatValue,
  isolatedPoints,
  seriesStats,
  toRows,
  uniqueSeriesIds,
  type ChartSeries,
  type ChartUnit,
  type Trend,
} from './series';

const CHART_HEIGHT = 180;

const AXIS_FONT_SIZE = 11;
/** The axis text grows with the system font size up to this factor; more would crowd the ticks. */
const AXIS_FONT_MAX_SCALE = 1.3;

/** The axis text size for a system font scale: 11 at the default size, never smaller, at most 1.3 times. */
export function axisFontSize(fontScale: number): number {
  const scale = Number.isFinite(fontScale) ? Math.min(Math.max(fontScale, 1), AXIS_FONT_MAX_SCALE) : 1;
  return Math.round(AXIS_FONT_SIZE * scale);
}

const RANGE_LABELS = {
  '1h': 'chart.range1h',
  '24h': 'chart.range24h',
  '7d': 'chart.range7d',
  '30d': 'chart.range30d',
} as const;

const TREND_LABELS: Record<Trend, string> = {
  up: 'chart.trendUp',
  down: 'chart.trendDown',
  steady: 'chart.trendSteady',
};

/** Line colours, in series order, from the theme tokens (so they follow light and dark mode). */
function seriesColors(colors: Palette): string[] {
  return [colors.tint, colors.warning, colors.success, colors.danger, colors.textSecondary, colors.unknown, colors.textTertiary, colors.text];
}

export interface MetricChartProps {
  title: string;
  series: readonly ChartSeries[];
  range: RangeKey;
  unit: ChartUnit;
  loading?: boolean;
  error?: unknown;
  onRetry?: () => void;
  testID?: string;
}

/**
 * A line chart with a text alternative: screen readers read one summary (lowest,
 * average, highest, latest and trend of every series), the legend names each series
 * with its latest value, and "Show data" prints the same numbers as text. The chart
 * itself has no gestures.
 */
export function MetricChart({ title, series: given, range, unit, loading, error, onRetry, testID }: MetricChartProps) {
  const { t } = useTranslation();
  const { colors, spacing } = useTheme();
  const [showData, setShowData] = useState(false);
  // Skia text does not follow the system font size by itself; the window's font scale does.
  const fontSize = axisFontSize(useWindowDimensions().fontScale);
  const font = useMemo(
    () => matchFont({ fontFamily: Platform.select({ ios: 'Helvetica', default: 'sans-serif' }), fontSize }),
    [fontSize],
  );
  // Legend and text lines are keyed by id; two sources may name a series alike.
  const series = useMemo(() => uniqueSeriesIds(given), [given]);
  const { rows, keys } = useMemo(() => toRows(series), [series]);
  const stats = useMemo(() => series.map(seriesStats), [series]);
  const palette = seriesColors(colors);

  const lines = stats.flatMap((s, index) =>
    s
      ? [
          {
            id: series[index].id,
            text: t('chart.seriesStats', {
              name: s.name,
              min: formatValue(s.min, unit),
              avg: formatValue(s.avg, unit),
              max: formatValue(s.max, unit),
              last: formatValue(s.last, unit),
              trend: t(TREND_LABELS[s.trend]),
            }),
          },
        ]
      : [],
  );
  // Each line is a full sentence in the language pack (it ends with its own full stop).
  const summary = t('chart.a11y', { title, range: t(RANGE_LABELS[range]), details: lines.map((line) => line.text).join(' ') });

  // Percentages always span 0-100; other units start at 0 and grow with the data.
  const domain: { y: [number] | [number, number] } = unit === 'percent' ? { y: [0, 100] } : { y: [0] };

  let body: ReactNode;
  if (loading) {
    // The skeleton block is hidden from screen readers, so the wrapper says the chart is loading.
    body = (
      <View
        testID="metric-chart-loading"
        accessible
        accessibilityLabel={t('common.loading')}
        accessibilityState={{ busy: true }}
      >
        <Skeleton height={CHART_HEIGHT} />
      </View>
    );
  } else if (error) {
    body = <ErrorState error={error} onRetry={onRetry} />;
  } else if (rows.length === 0) {
    body = (
      <AppText variant="footnote" tone="secondary">
        {t('chart.noData')}
      </AppText>
    );
  } else {
    body = (
      <>
        <View accessible accessibilityRole="image" accessibilityLabel={summary} style={{ height: CHART_HEIGHT }}>
          <CartesianChart
            data={rows}
            xKey="ts"
            yKeys={keys}
            domain={domain}
            padding={{ left: 4, right: 8, top: 8, bottom: 4 }}
            xAxis={{
              font,
              tickCount: 4,
              labelColor: colors.textSecondary,
              lineColor: colors.border,
              formatXLabel: (ts) => formatTick(ts, range),
            }}
            yAxis={[
              {
                font,
                tickCount: 4,
                labelColor: colors.textSecondary,
                lineColor: colors.border,
                formatYLabel: (value) => formatValue(value ?? null, unit),
              },
            ]}
            frame={{ lineWidth: 0 }}
          >
            {({ points }) =>
              keys.map((key, index) => {
                // A point with no neighbour draws no line segment, so it gets a dot.
                const lone = isolatedPoints(points[key]);
                return (
                  <Fragment key={key}>
                    <Line
                      points={points[key]}
                      color={palette[index]}
                      strokeWidth={2}
                      curveType="linear"
                      connectMissingData={false}
                    />
                    {lone.length > 0 ? <Scatter points={lone} color={palette[index]} radius={3} /> : null}
                  </Fragment>
                );
              })
            }
          </CartesianChart>
        </View>
        <View style={{ flexDirection: 'row', flexWrap: 'wrap', gap: spacing.md }}>
          {stats.slice(0, keys.length).map((s, index) =>
            s ? (
              <View key={series[index].id} style={{ flexDirection: 'row', alignItems: 'center', gap: spacing.xs }}>
                <View style={{ width: 12, height: 3, backgroundColor: palette[index] }} />
                <AppText variant="caption" tone="secondary">
                  {t('chart.legend', { name: s.name, value: formatValue(s.last, unit) })}
                </AppText>
              </View>
            ) : null,
          )}
        </View>
        <Button
          variant="plain"
          label={showData ? t('chart.hideData') : t('chart.showData')}
          onPress={() => setShowData((v) => !v)}
        />
        {showData
          ? lines.map((line) => (
              <AppText key={line.id} variant="footnote">
                {line.text}
              </AppText>
            ))
          : null}
      </>
    );
  }

  return (
    <Card testID={testID}>
      <View style={{ gap: spacing.sm }}>
        <AppText variant="headline" accessibilityRole="header">
          {title}
        </AppText>
        {body}
      </View>
    </Card>
  );
}
