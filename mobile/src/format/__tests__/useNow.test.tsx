import { screen } from '@testing-library/react-native';
import { Text } from 'react-native';

import { renderWithProviders } from '@/test/render';

import { useAgo, useDurationText } from '../useNow';

function Probe({ ts, seconds }: { ts: number | null; seconds: number | null }) {
  const ago = useAgo(ts);
  const duration = useDurationText(seconds);
  return <Text testID="out">{`${ago} | ${duration}`}</Text>;
}

describe('useAgo and useDurationText', () => {
  it('speak English', async () => {
    await renderWithProviders(<Probe ts={Date.now() - 5 * 60_000} seconds={3_720} />);
    expect(screen.getByTestId('out')).toHaveTextContent('5 min ago | 1 h 2 min');
  });

  it('speak Chinese', async () => {
    await renderWithProviders(<Probe ts={Date.now() - 2 * 86_400_000} seconds={90_000} />, { language: 'zh-CN' });
    expect(screen.getByTestId('out')).toHaveTextContent('2 天前 | 1 天 1 小时');
  });

  it('handle missing values', async () => {
    await renderWithProviders(<Probe ts={0} seconds={null} />);
    expect(screen.getByTestId('out')).toHaveTextContent('never | —');
  });

  it('show never or a dash for non-finite values', async () => {
    await renderWithProviders(<Probe ts={Number.NaN} seconds={Infinity} />);
    expect(screen.getByTestId('out')).toHaveTextContent('never | —');
  });
});
