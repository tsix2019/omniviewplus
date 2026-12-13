import { act, fireEvent, screen, waitFor } from '@testing-library/react-native';
import { useEffect, useState } from 'react';

import { ApiError } from '@/api/errors';
import type { ConnectDeps } from '@/connect/actions';
import { PairingDeclinedError } from '@/connect/errors';
import { renderWithProviders } from '@/test/render';

import PairScreen from '../PairScreen';

jest.mock('expo-router', () => {
  const setParams = jest.fn();
  return {
    router: { push: jest.fn(), replace: jest.fn(), dismissTo: jest.fn(), back: jest.fn() },
    useLocalSearchParams: jest.fn(() => ({})),
    useNavigation: jest.fn(() => ({ setParams })),
    __setParams: setParams,
  };
});
jest.mock('@/connect/actions', () => ({
  connectWithCode: jest.fn(),
  connectWithScan: jest.fn(),
  connectWithPassword: jest.fn(),
}));

const expoRouter = jest.requireMock('expo-router') as {
  router: Record<'replace' | 'dismissTo', jest.Mock>;
  useLocalSearchParams: jest.Mock;
  __setParams: jest.Mock;
};
const actions = jest.requireMock('@/connect/actions') as { connectWithCode: jest.Mock; connectWithScan: jest.Mock };

const KEY = 'AbCdEfGhIjKlMnOpQrSt_-';
const KEY2 = 'ZyXwVuTsRqPoNmLkJiHg-_';
const DONE = { hub: { id: 'h1' }, revoke: { outcome: 'revoked', error: null } };

function link(u: string, extra: Record<string, string> = {}) {
  return { u, c: '12345678', k: KEY, n: '1', ...extra };
}

// Re-renders PairScreen in place (same instance), as when new params reach a mounted route.
const harness = { rerender: () => {} };
function Harness() {
  const [, setTick] = useState(0);
  useEffect(() => {
    harness.rerender = () => setTick((n) => n + 1);
  }, []);
  return <PairScreen />;
}

async function arrive(params: Record<string, string>) {
  expoRouter.useLocalSearchParams.mockReturnValue(params);
  await act(async () => harness.rerender());
}

describe('PairScreen', () => {
  it('shows the hub and pairs with the scanned key after the user confirms', async () => {
    expoRouter.useLocalSearchParams.mockReturnValue(link('https://hub.example.com'));
    actions.connectWithScan.mockResolvedValueOnce(DONE);
    await renderWithProviders(<PairScreen />);
    expect(screen.getByText('https://hub.example.com')).toBeOnTheScreen();
    expect(screen.getByText('12345678')).toBeOnTheScreen();
    expect(screen.getByLabelText('Pairing code, 1 2 3 4 5 6 7 8')).toBeOnTheScreen();
    expect(actions.connectWithScan).not.toHaveBeenCalled();

    await fireEvent.press(screen.getByRole('button', { name: 'Pair' }));
    await waitFor(() => expect(expoRouter.router.dismissTo).toHaveBeenCalledWith('/overview'));
    expect(actions.connectWithScan).toHaveBeenCalledWith(
      {
        baseUrl: 'https://hub.example.com',
        code: '12345678',
        key: KEY,
        insecure: false,
      },
      expect.objectContaining({ confirmReplace: expect.any(Function) }),
    );
    expect(actions.connectWithCode).not.toHaveBeenCalled();
  });

  it('drops the spent code and key from its route after pairing', async () => {
    expoRouter.useLocalSearchParams.mockReturnValue(link('https://hub.example.com'));
    actions.connectWithScan.mockResolvedValueOnce(DONE);
    await renderWithProviders(<PairScreen />);
    await fireEvent.press(screen.getByRole('button', { name: 'Pair' }));
    await waitFor(() => expect(expoRouter.router.dismissTo).toHaveBeenCalled());
    expect(expoRouter.__setParams).toHaveBeenCalledWith({ u: undefined, c: undefined, k: undefined, n: undefined });
    expect(screen.queryByRole('button', { name: 'Pair' })).toBeNull();
    expect(screen.queryByText('Invalid pairing link')).toBeNull();
  });

  it('never shows the key', async () => {
    expoRouter.useLocalSearchParams.mockReturnValue(link('https://hub.example.com'));
    await renderWithProviders(<PairScreen />);
    expect(JSON.stringify(screen.toJSON())).not.toContain(KEY);
  });

  it('needs confirmation for http', async () => {
    expoRouter.useLocalSearchParams.mockReturnValue(link('http://10.0.2.2:4399'));
    await renderWithProviders(<PairScreen />);
    expect(screen.getByRole('button', { name: 'Pair' })).toBeDisabled();
    await fireEvent.press(screen.getByRole('checkbox'));
    expect(screen.getByRole('button', { name: 'Pair' })).toBeEnabled();
  });

  it('asks again for http when another link arrives on the open screen', async () => {
    expoRouter.useLocalSearchParams.mockReturnValue(link('http://192.168.1.10:4399'));
    await renderWithProviders(<Harness />);
    await fireEvent.press(screen.getByRole('checkbox'));
    expect(screen.getByRole('button', { name: 'Pair' })).toBeEnabled();

    await arrive(link('http://10.0.0.66:4399', { k: KEY2, n: '2' }));
    expect(screen.getByText('http://10.0.0.66:4399')).toBeOnTheScreen();
    expect(screen.getByRole('checkbox')).not.toBeChecked();
    expect(screen.getByRole('button', { name: 'Pair' })).toBeDisabled();
  });

  it('asks again even when the same link arrives a second time', async () => {
    expoRouter.useLocalSearchParams.mockReturnValue(link('http://192.168.1.10:4399'));
    await renderWithProviders(<Harness />);
    await fireEvent.press(screen.getByRole('checkbox'));
    await arrive(link('http://192.168.1.10:4399', { n: '2' }));
    expect(screen.getByRole('checkbox')).not.toBeChecked();
    expect(screen.getByRole('button', { name: 'Pair' })).toBeDisabled();
  });

  it('forgets the previous error and revoke notice when another link arrives', async () => {
    expoRouter.useLocalSearchParams.mockReturnValue(link('https://a.example.com'));
    actions.connectWithScan.mockRejectedValueOnce(new ApiError({ kind: 'http', status: 401, code: 'invalid_pair_code' }));
    await renderWithProviders(<Harness />);
    await fireEvent.press(screen.getByRole('button', { name: 'Pair' }));
    expect(await screen.findByText(/The pairing code is wrong/)).toBeOnTheScreen();

    await arrive(link('https://b.example.com', { k: KEY2, n: '2' }));
    expect(screen.queryByText(/The pairing code is wrong/)).toBeNull();

    actions.connectWithScan.mockResolvedValueOnce({ hub: { id: 'h1' }, revoke: { outcome: 'failed', error: null } });
    await fireEvent.press(screen.getByRole('button', { name: 'Pair' }));
    expect(await screen.findByText('The previous pairing is still active')).toBeOnTheScreen();

    await arrive(link('https://c.example.com', { n: '3' }));
    expect(screen.queryByText('The previous pairing is still active')).toBeNull();
    expect(screen.getByText('https://c.example.com')).toBeOnTheScreen();
  });

  it('explains a failed pairing', async () => {
    expoRouter.useLocalSearchParams.mockReturnValue(link('https://hub.example.com'));
    actions.connectWithScan.mockRejectedValueOnce(
      new ApiError({ kind: 'http', status: 401, code: 'invalid_pair_code' }),
    );
    await renderWithProviders(<PairScreen />);
    await fireEvent.press(screen.getByRole('button', { name: 'Pair' }));
    expect(
      await screen.findByText('The pairing code is wrong or has expired. Create a new one in the web panel.'),
    ).toBeOnTheScreen();
    expect(expoRouter.router.dismissTo).not.toHaveBeenCalled();
    expect(expoRouter.__setParams).not.toHaveBeenCalled();
  });

  it('tells the user to revoke the old pairing when the hub could not be told', async () => {
    expoRouter.useLocalSearchParams.mockReturnValue(link('https://hub.example.com'));
    actions.connectWithScan.mockResolvedValueOnce({
      hub: { id: 'h1' },
      revoke: { outcome: 'failed', error: new ApiError({ kind: 'network' }) },
    });
    await renderWithProviders(<Harness />);
    await fireEvent.press(screen.getByRole('button', { name: 'Pair' }));
    expect(await screen.findByText('The previous pairing is still active')).toBeOnTheScreen();
    expect(expoRouter.__setParams).toHaveBeenCalledWith({ u: undefined, c: undefined, k: undefined, n: undefined });
    // The route has lost its values now; the notice stays.
    await arrive({});
    expect(screen.getByText('The previous pairing is still active')).toBeOnTheScreen();
    expect(expoRouter.router.dismissTo).not.toHaveBeenCalled();
    await fireEvent.press(screen.getByRole('button', { name: 'Continue' }));
    expect(expoRouter.router.dismissTo).toHaveBeenCalledWith('/overview');
  });

  describe('a link that would sign this phone in as another user (review Minor 1)', () => {
    /** connectWithScan as the real one behaves: it asks, then stores or declines. */
    function asksToReplace() {
      actions.connectWithScan.mockImplementationOnce(async (_target: unknown, deps: ConnectDeps) => {
        const yes = await deps.confirmReplace!({ current: 'admin', next: 'viewer' });
        if (!yes) throw new PairingDeclinedError();
        return DONE;
      });
    }

    it('asks before replacing the signed-in user, and replaces on confirm', async () => {
      expoRouter.useLocalSearchParams.mockReturnValue(link('https://hub.example.com'));
      asksToReplace();
      await renderWithProviders(<PairScreen />);
      await fireEvent.press(screen.getByRole('button', { name: 'Pair' }));
      expect(await screen.findByText('Replace the account on this server?')).toBeOnTheScreen();
      expect(screen.getByText(/signed in to this server as admin/)).toBeOnTheScreen();
      expect(expoRouter.router.dismissTo).not.toHaveBeenCalled();
      await fireEvent.press(screen.getByRole('button', { name: 'Sign in as viewer' }));
      await waitFor(() => expect(expoRouter.router.dismissTo).toHaveBeenCalledWith('/overview'));
    });

    it('keeps the signed-in user when told to', async () => {
      expoRouter.useLocalSearchParams.mockReturnValue(link('https://hub.example.com'));
      asksToReplace();
      await renderWithProviders(<PairScreen />);
      await fireEvent.press(screen.getByRole('button', { name: 'Pair' }));
      await fireEvent.press(await screen.findByRole('button', { name: 'Stay signed in as admin' }));
      expect(await screen.findByText(/Pairing cancelled/)).toBeOnTheScreen();
      expect(screen.queryByText('Replace the account on this server?')).toBeNull();
      expect(expoRouter.router.dismissTo).not.toHaveBeenCalled();
    });

    it('asks in Chinese', async () => {
      expoRouter.useLocalSearchParams.mockReturnValue(link('https://hub.example.com'));
      asksToReplace();
      await renderWithProviders(<PairScreen />, { language: 'zh-CN' });
      await fireEvent.press(screen.getByRole('button', { name: '配对' }));
      expect(await screen.findByRole('button', { name: '以 viewer 登录' })).toBeOnTheScreen();
      expect(screen.getByRole('button', { name: '保持以 admin 登录' })).toBeOnTheScreen();
    });
  });

  it('is translated, including the revoke notice', async () => {
    expoRouter.useLocalSearchParams.mockReturnValue(link('https://hub.example.com'));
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
