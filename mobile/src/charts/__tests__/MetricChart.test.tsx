import { fireEvent, screen } from '@testing-library/react-native';
import { Dimensions } from 'react-native';
import { matchFont } from 'react-native-skia';

import { ApiError } from '@/api/errors';
import { renderWithProviders } from '@/test/render';
import { palettes } from '@/theme/tokens';

import { axisFontSize, MetricChart } from '../MetricChart';
import { MAX_CHART_POINTS, type ChartSeries } from '../series';

// Eight points each: a trend needs at least eight (fewer always read as steady).
const RX = [1024, 1024, 1024, 1024, 3072, 3072, 3072, 3072];
const SERIES: ChartSeries[] = [
  { id: 'rx', name: 'Download', points: RX.map((value, i) => ({ ts: i + 1, value })) },
  { id: 'tx', name: 'Upload', points: RX.map((_, i) => ({ ts: i + 1, value: 500 })) },
];

const DOWNLOAD = 'Download: lowest 1.0 KiB/s, average 2.0 KiB/s, highest 3.0 KiB/s, latest 3.0 KiB/s, rising.';
const UPLOAD = 'Upload: lowest 500 B/s, average 500 B/s, highest 500 B/s, latest 500 B/s, steady.';

describe('MetricChart', () => {
  it('draws one line per series in theme colours', async () => {
    await renderWithProviders(<MetricChart title="Network" series={SERIES} range="24h" unit="rate" />);
    const chart = screen.getByTestId('cartesian-chart');
    expect(chart.props.xKey).toBe('ts');
    expect(chart.props.yKeys).toEqual(['s0', 's1']);
    expect(chart.props.data).toHaveLength(8);

    // The test double calls the render prop, so a broken line render fails here.
    const lines = screen.getAllByTestId('chart-line');
    expect(lines.map((line) => line.props.color)).toEqual([palettes.light.tint, palettes.light.warning]);
    expect(lines.map((line) => line.props.points.map((p: { yValue: number | null }) => p.yValue))).toEqual([
      RX,
      RX.map(() => 500),
    ]);
    expect(lines.every((line) => line.props.connectMissingData === false)).toBe(true);
    // Connected lines need no dots.
    expect(screen.queryByTestId('chart-dot')).toBeNull();
  });

  it('draws a point that has no neighbour as a dot', async () => {
    const series: ChartSeries[] = [
      { id: 'one', name: 'One', points: [{ ts: 3, value: 42 }] },
      { id: 'gap', name: 'Gap', points: [{ ts: 1, value: 1 }, { ts: 2, value: 2 }, { ts: 10, value: 4 }] },
    ];
    await renderWithProviders(<MetricChart title="CPU" series={series} range="1h" unit="percent" />);
    const dots = screen.getAllByTestId('chart-dot');
    expect(dots.map((dot) => dot.props.color)).toEqual([palettes.light.tint, palettes.light.warning]);
    // Rows are ts 1, 2, 3 and 10: One has a value only at ts 3; Gap's jump from 2 to 10
    // is far longer than its cadence (a real gap), so its ts 10 stands alone.
    expect(
      dots.map((dot) => dot.props.points.map((p: { xValue: number; yValue: number }) => [p.xValue, p.yValue])),
    ).toEqual([[[3, 42]], [[10, 4]]]);
    expect(dots.every((dot) => dot.props.radius > 0)).toBe(true);
  });

  // p4-03 amendment (Task 10): a slower series must not fall apart into dots between a faster one's rows.
  it('draws a series sampled at another rate as a line', async () => {
    const series: ChartSeries[] = [
      { id: 'fast', name: 'Fast', points: Array.from({ length: 10 }, (_, i) => ({ ts: i + 1, value: 10 })) },
      { id: 'slow', name: 'Slow', points: [1.5, 5.5, 9.5].map((ts) => ({ ts, value: 50 })) },
    ];
    await renderWithProviders(<MetricChart title="CPU" series={series} range="1h" unit="percent" />);
    expect(screen.queryByTestId('chart-dot')).toBeNull();
  });

  it('keeps series with the same id apart', async () => {
    const series: ChartSeries[] = [
      { id: 'cpu.usage|', name: 'nas', points: [{ ts: 1, value: 10 }, { ts: 2, value: 11 }] },
      { id: 'cpu.usage|', name: 'pi', points: [{ ts: 1, value: 20 }, { ts: 2, value: 21 }] },
    ];
    const errors = jest.spyOn(console, 'error').mockImplementation(() => undefined);
    try {
      await renderWithProviders(<MetricChart title="CPU" series={series} range="1h" unit="percent" />);
      expect(screen.getByText('nas 11%')).toBeOnTheScreen();
      expect(screen.getByText('pi 21%')).toBeOnTheScreen();
      // React warns about two children with the same key.
      expect(errors.mock.calls.filter((call) => String(call[0]).includes('same key'))).toEqual([]);
    } finally {
      errors.mockRestore();
    }
  });

  it('scales the axis text with the system font size, up to 1.3 times', async () => {
    expect(axisFontSize(1)).toBe(11);
    expect(axisFontSize(1.15)).toBe(13);
    expect(axisFontSize(2)).toBe(14);
    expect(axisFontSize(0.8)).toBe(11);
    jest.mocked(matchFont).mockClear();
    await renderWithProviders(<MetricChart title="CPU" series={SERIES} range="1h" unit="percent" />);
    const sizes = jest.mocked(matchFont).mock.calls.map(([style]) => style?.fontSize);
    expect(sizes.length).toBeGreaterThan(0);
    // React Native's jest window reports a font scale of 2, so the capped size is drawn.
    expect(Dimensions.get('window').fontScale).toBe(2);
    expect(new Set(sizes)).toEqual(new Set([14]));
  });

  it('describes the chart in text for screen readers', async () => {
    await renderWithProviders(<MetricChart title="Network" series={SERIES} range="24h" unit="rate" />);
    expect(screen.getByRole('header', { name: 'Network' })).toBeOnTheScreen();
    expect(screen.getByRole('image', { name: `Network, last 24 hours. ${DOWNLOAD} ${UPLOAD}` })).toBeOnTheScreen();
    // The legend names every series with its latest value, so colour is not the only key.
    expect(screen.getByText('Download 3.0 KiB/s')).toBeOnTheScreen();
    expect(screen.getByText('Upload 500 B/s')).toBeOnTheScreen();
  });

  it('describes the chart in Chinese', async () => {
    await renderWithProviders(<MetricChart title="网络" series={SERIES} range="1h" unit="rate" />, { language: 'zh-CN' });
    expect(
      screen.getByRole('image', {
        name:
          '网络，最近 1 小时。' +
          'Download：最低 1.0 KiB/s，平均 2.0 KiB/s，最高 3.0 KiB/s，最新 3.0 KiB/s，呈上升趋势。 ' +
          'Upload：最低 500 B/s，平均 500 B/s，最高 500 B/s，最新 500 B/s，基本平稳。',
      }),
    ).toBeOnTheScreen();
  });

  it('shows the numbers as text on request', async () => {
    await renderWithProviders(<MetricChart title="Network" series={SERIES} range="1h" unit="rate" />);
    expect(screen.queryByText(UPLOAD)).toBeNull();
    await fireEvent.press(screen.getByRole('button', { name: 'Show data' }));
    expect(screen.getByText(DOWNLOAD)).toBeOnTheScreen();
    expect(screen.getByText(UPLOAD)).toBeOnTheScreen();
    await fireEvent.press(screen.getByRole('button', { name: 'Hide data' }));
    expect(screen.queryByText(UPLOAD)).toBeNull();
  });

  it('names the data toggle in Chinese without promising a table', async () => {
    await renderWithProviders(<MetricChart title="网络" series={SERIES} range="1h" unit="rate" />, { language: 'zh-CN' });
    await fireEvent.press(screen.getByRole('button', { name: '显示数据' }));
    expect(screen.getByRole('button', { name: '隐藏数据' })).toBeOnTheScreen();
  });

  it('labels the axes for the range and unit with theme colours', async () => {
    const series: ChartSeries[] = [{ id: 'cpu', name: 'CPU', points: [{ ts: 1, value: 10 }] }];
    await renderWithProviders(<MetricChart title="CPU" series={series} range="7d" unit="percent" />, { scheme: 'dark' });
    const chart = screen.getByTestId('cartesian-chart');
    expect(chart.props.domain).toEqual({ y: [0, 100] });
    expect(chart.props.xAxis.formatXLabel(new Date(2026, 11, 10, 9, 5).getTime())).toBe('12-10');
    expect(chart.props.xAxis.labelColor).toBe(palettes.dark.textSecondary);
    expect(chart.props.yAxis[0].formatYLabel(42)).toBe('42%');
    expect(chart.props.yAxis[0].lineColor).toBe(palettes.dark.border);
    expect(screen.getByTestId('chart-line').props.color).toBe(palettes.dark.tint);
  });

  it('starts other units at zero', async () => {
    await renderWithProviders(<MetricChart title="Latency" series={SERIES} range="1h" unit="ms" />);
    expect(screen.getByTestId('cartesian-chart').props.domain).toEqual({ y: [0] });
  });

  it('draws a thinned line but summarizes every point (preflight C7)', async () => {
    const points = Array.from({ length: 3600 }, (_, i) => ({ ts: i * 1000, value: i === 1801 ? 99 : 10 }));
    await renderWithProviders(<MetricChart title="CPU" series={[{ id: 'cpu', name: 'CPU', points }]} range="1h" unit="percent" />);
    const data = screen.getByTestId('cartesian-chart').props.data as { s0: number | null }[];
    expect(data.length).toBeLessThanOrEqual(MAX_CHART_POINTS);
    // The spike is still drawn.
    expect(Math.max(...data.map((r) => r.s0 ?? 0))).toBe(99);
    expect(
      screen.getByRole('image', { name: 'CPU, last hour. CPU: lowest 10%, average 10%, highest 99%, latest 10%, steady.' }),
    ).toBeOnTheScreen();
  });

  it('has loading, empty and error states', async () => {
    await renderWithProviders(<MetricChart title="CPU" series={[]} range="1h" unit="percent" loading />);
    expect(screen.getByTestId('metric-chart-loading')).toHaveAccessibleName('Loading…');
    expect(screen.queryByTestId('cartesian-chart')).toBeNull();
    await screen.unmount();

    await renderWithProviders(<MetricChart title="CPU" series={[]} range="1h" unit="percent" />);
    expect(screen.getByText('No data in this range.')).toBeOnTheScreen();
    expect(screen.queryByTestId('cartesian-chart')).toBeNull();
    await screen.unmount();

    const onRetry = jest.fn();
    await renderWithProviders(
      <MetricChart title="CPU" series={[]} range="1h" unit="percent" error={new ApiError({ kind: 'network' })} onRetry={onRetry} />,
    );
    await fireEvent.press(screen.getByRole('button', { name: 'Try again' }));
    expect(onRetry).toHaveBeenCalled();
  });
});
