import { render, screen } from '@testing-library/react-native';

import PairLink from '../../../app/pair';

jest.mock('expo-router', () => {
  const React = require('react');
  const { Text } = require('react-native');
  return {
    Redirect: ({ href }: { href: unknown }) => React.createElement(Text, { testID: 'redirect' }, JSON.stringify(href)),
    useLocalSearchParams: jest.fn(() => ({})),
  };
});

const { useLocalSearchParams } = jest.requireMock('expo-router') as { useLocalSearchParams: jest.Mock };

const KEY = 'AbCdEfGhIjKlMnOpQrSt_-';

describe('ovp://pair link', () => {
  it('forwards u, c and k to the pairing screen, which validates them', async () => {
    useLocalSearchParams.mockReturnValue({ u: 'https://hub.example.com', c: ['12345678', '0'], k: KEY, x: 'y' });
    await render(<PairLink />);
    expect(JSON.parse(screen.getByTestId('redirect').props.children as string)).toEqual({
      pathname: '/connect/pair',
      params: { u: 'https://hub.example.com', c: '12345678', k: KEY, n: expect.stringMatching(/^\d+$/) },
    });
  });

  it('marks every arriving link as new, even with the same values or an n of its own', async () => {
    useLocalSearchParams.mockReturnValue({ u: 'https://hub.example.com', c: '12345678', k: KEY, n: '1' });
    const first = await render(<PairLink />);
    const a = JSON.parse(screen.getByTestId('redirect').props.children as string).params.n;
    await first.unmount();
    await render(<PairLink />);
    const b = JSON.parse(screen.getByTestId('redirect').props.children as string).params.n;
    expect(a).not.toBe('1');
    expect(b).not.toBe(a);
  });

  it('drops missing values', async () => {
    useLocalSearchParams.mockReturnValue({ u: 'https://hub.example.com' });
    await render(<PairLink />);
    expect(JSON.parse(screen.getByTestId('redirect').props.children as string)).toEqual({
      pathname: '/connect/pair',
      params: { u: 'https://hub.example.com', n: expect.stringMatching(/^\d+$/) },
    });
  });
});
