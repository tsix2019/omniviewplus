import { fireEvent, screen, waitFor } from '@testing-library/react-native';

import { ApiError } from '@/api/errors';
import { renderWithProviders } from '@/test/render';

import PairScreen from '../PairScreen';

jest.mock('expo-router', () => ({
  router: { push: jest.fn(), replace: jest.fn(), dismissTo: jest.fn(), back: jest.fn() },
  useLocalSearchParams: jest.fn(() => ({})),
}));
jest.mock('@/connect/actions', () => ({
  connectWithCode: jest.fn(),
  connectWithScan: jest.fn(),
  connectWithPassword: jest.fn(),
}));

const expoRouter = jest.requireMock('expo-router') as {
  router: Record<'replace' | 'dismissTo', jest.Mock>;
  useLocalSearchParams: jest.Mock;
};
const actions = jest.requireMock('@/connect/actions') as { connectWithCode: jest.Mock; connectWithScan: jest.Mock };

const KEY = 'AbCdEfGhIjKlMnOpQrSt_-';
const DONE = { hub: { id: 'h1' }, revoke: { outcome: 'revoked', error: null } };

describe('PairScreen', () => {
  it('shows the hub and pairs with the scanned key after the user confirms', async () => {
    expoRouter.useLocalSearchParams.mockReturnValue({ u: 'https://hub.example.com', c: '12345678', k: KEY });
    actions.connectWithScan.mockResolvedValueOnce(DONE);
    await renderWithProviders(<PairScreen />);
    expect(screen.getByText('https://hub.example.com')).toBeOnTheScreen();
    expect(screen.getByText('12345678')).toBeOnTheScreen();
    expect(actions.connectWithScan).not.toHaveBeenCalled();

    await fireEvent.press(screen.getByRole('button', { name: 'Pair' }));
    await waitFor(() => expect(expoRouter.router.dismissTo).toHaveBeenCalledWith('/overview'));
    expect(actions.connectWithScan).toHaveBeenCalledWith({
      baseUrl: 'https://hub.example.com',
      code: '12345678',
      key: KEY,
      insecure: false,
    });
    expect(actions.connectWithCode).not.toHaveBeenCalled();
  });

  it('never shows the key', async () => {
    expoRouter.useLocalSearchParams.mockReturnValue({ u: 'https://hub.example.com', c: '12345678', k: KEY });
    await renderWithProviders(<PairScreen />);
    expect(JSON.stringify(screen.toJSON())).not.toContain(KEY);
  });

  it('needs confirmation for http', async () => {
    expoRouter.useLocalSearchParams.mockReturnValue({ u: 'http://10.0.2.2:4399', c: '12345678', k: KEY });
    await renderWithProviders(<PairScreen />);
    expect(screen.getByRole('button', { name: 'Pair' })).toBeDisabled();
    await fireEvent.press(screen.getByRole('checkbox'));
    expect(screen.getByRole('button', { name: 'Pair' })).toBeEnabled();
  });

  it('explains a failed pairing', async () => {
    expoRouter.useLocalSearchParams.mockReturnValue({ u: 'https://hub.example.com', c: '12345678', k: KEY });
    actions.connectWithScan.mockRejectedValueOnce(
      new ApiError({ kind: 'http', status: 401, code: 'invalid_pair_code' }),
    );
    await renderWithProviders(<PairScreen />);
    await fireEvent.press(screen.getByRole('button', { name: 'Pair' }));
    expect(
      await screen.findByText('The pairing code is wrong or has expired. Create a new one in the web panel.'),
    ).toBeOnTheScreen();
    expect(expoRouter.router.dismissTo).not.toHaveBeenCalled();
  });

  it('tells the user to revoke the old pairing when the hub could not be told', async () => {
    expoRouter.useLocalSearchParams.mockReturnValue({ u: 'https://hub.example.com', c: '12345678', k: KEY });
    actions.connectWithScan.mockResolvedValueOnce({
      hub: { id: 'h1' },
      revoke: { outcome: 'failed', error: new ApiError({ kind: 'network' }) },
    });
    await renderWithProviders(<PairScreen />);
    await fireEvent.press(screen.getByRole('button', { name: 'Pair' }));
    expect(await screen.findByText('The previous pairing is still active')).toBeOnTheScreen();
    expect(expoRouter.router.dismissTo).not.toHaveBeenCalled();
    await fireEvent.press(screen.getByRole('button', { name: 'Continue' }));
    expect(expoRouter.router.dismissTo).toHaveBeenCalledWith('/overview');
  });

  it('is translated, including the revoke notice', async () => {
    expoRouter.useLocalSearchParams.mockReturnValue({ u: 'https://hub.example.com', c: '12345678', k: KEY });
    actions.connectWithScan.mockResolvedValueOnce({ hub: { id: 'h1' }, revoke: { outcome: 'failed', error: null } });
    await renderWithProviders(<PairScreen />, { language: 'zh-CN' });
    await fireEvent.press(screen.getByRole('button', { name: '配对' }));
    expect(await screen.findByText(/在网页面板「账户 → 手机设备」中吊销/)).toBeOnTheScreen();
  });

  it.each([
    ['without a key', { u: 'https://hub.example.com', c: '12345678' }],
    ['without a code', { u: 'https://hub.example.com', k: KEY }],
    ['with a malformed key', { u: 'https://hub.example.com', c: '12345678', k: 'short' }],
  ])('rejects an incomplete link (%s)', async (_name, params) => {
    expoRouter.useLocalSearchParams.mockReturnValue(params);
    await renderWithProviders(<PairScreen />);
    expect(screen.getByText('Invalid pairing link')).toBeOnTheScreen();
    expect(screen.queryByRole('button', { name: 'Pair' })).toBeNull();
    await fireEvent.press(screen.getByRole('button', { name: 'Enter the address manually' }));
    expect(expoRouter.router.replace).toHaveBeenCalledWith('/connect/manual');
  });
});
